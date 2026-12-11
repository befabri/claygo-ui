package runtime

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
	clayrenderer "github.com/befabri/claygo-ui/renderer"
)

// host is what a session needs from the window presenting it: sizes in window
// units and pixels, and resizing for window requests.
type host interface {
	Size() (width, height int32, err error)
	RenderOutputSize() (width, height int32, err error)
	SetSize(width, height int32) error
	SetTitle(title string) error
	SetCursor(cursor input.Cursor) error
	// PickFolder shows a folder picker without waiting for it; answer
	// runs once it closes, on any thread.
	PickFolder(start string, answer func(path string, err error))
}

// session is one application's runtime state. The SDL loop in Run and the
// virtual screen share it, so frame, canvas, dismissal, and keyboard-hold
// behaviour is the same on a compositor and offscreen. The caller owns event
// delivery, waiting, and presentation resources.
type session struct {
	options  Options
	app      Application
	host     host
	platform PlatformSurface
	clay     *claygo.Context
	renderer *clayrenderer.Renderer
	input    *input.State
	errors   *clayErrorRecorder
	// warnings receives fail-safe notices; nil discards them.
	warnings io.Writer
	// record receives every input event with its time; nil records nothing.
	record *recorder

	// scale maps layout units to window units; resolveScale may replace the
	// requested value on each window or scale request.
	scale                              func(requested float32) float32
	currentScale                       float32
	drawDensity                        float32
	coordinateScaleX, coordinateScaleY float32
	// previousFrame paces animation frames.
	previousFrame time.Time

	policy windowEventPolicy
	// keysDown reports the keys the host considers pressed as focus arrives;
	// nil means none.
	keysDown      func() []sdl.Scancode
	canvas        CanvasRequest
	canvasFrame   CanvasFrame
	grabGate      releaseGate
	grabCanceled  bool
	grabReleasing bool
	// grabReleaseDeadline bounds a native input-commit acknowledgment wait,
	// independently of both visual animation and the pressed-key gate.
	grabReleaseDeadline time.Time
	dismissGate         releaseGate

	animate bool
	// frameDue is when the last frame asked to be followed by another, or
	// zero when it set no deadline.
	frameDue time.Time
	// dismissing is set once a quit is waiting for held keys to come up.
	dismissing bool
	// interval paces animation frames; the host sets it from its display.
	interval time.Duration
	// dirty is set by input that changed visible state since the last
	// frame, and by the host when the application asks for a frame.
	dirty bool
	// ended is set by an event that ends the session at once: a close
	// request, a signal, or focus loss while dismissing.
	ended bool
	// inspect, when set, sees each frame's render commands before they draw.
	inspect func(claygo.RenderCommandArray)
	// system is the cursor, title, and pickers the application asked for.
	system *systemRequests
}

// DefaultFrameInterval paces animation when the display's own interval is
// not known: one frame of a 60 Hz display.
const DefaultFrameInterval = time.Second / 60

// inputCommitFailSafe prevents an unrendered output from retaining keyboard
// ownership forever when its frame callback cannot complete.
const inputCommitFailSafe = 2 * time.Second

// loopAction is what the host does after a pass of the event loop.
type loopAction uint8

const (
	// loopWait waits for events, for at most the duration step returns
	// when it is positive.
	loopWait loopAction = iota
	// loopDraw draws a frame now.
	loopDraw
	// loopStop ends the session.
	loopStop
)

// sessionConfig carries the pieces Run and the virtual screen create differently.
type sessionConfig struct {
	options         Options
	app             Application
	host            host
	platform        PlatformSurface
	clay            *claygo.Context
	renderer        *clayrenderer.Renderer
	input           *input.State
	errors          *clayErrorRecorder
	warnings        io.Writer
	record          *recorder
	scale           func(float32) float32
	initial         float32
	initialReserved int
	keysDown        func() []sdl.Scancode
	inspect         func(claygo.RenderCommandArray)
	// wake asks the host for a pass of the event loop from any thread.
	wake func()
}

func newSession(config sessionConfig) *session {
	return &session{
		options: config.options, app: config.app, host: config.host, platform: config.platform,
		clay: config.clay, renderer: config.renderer, input: config.input, errors: config.errors,
		warnings: config.warnings, record: config.record,
		scale: config.scale, currentScale: config.initial, coordinateScaleX: config.initial, coordinateScaleY: config.initial,
		policy:   windowEventPolicy{dismissOnFocusLoss: config.options.DismissOnFocusLoss},
		keysDown: config.keysDown,
		inspect:  config.inspect,
		system:   &systemRequests{title: config.options.Title, wake: config.wake},
		canvas:   CanvasRequest{Edge: config.options.Canvas.Edge, Reserved: config.initialReserved},
		interval: DefaultFrameInterval,
		// The first pass draws.
		dirty: true,
	}
}

// step serves one pass of the event loop at now, after the host handled
// the events it had, and returns what the host does next: draw a frame,
// wait for events for at most wait when it is positive, or stop. A quit
// the application asked for conceals the surface until the keys pressed
// on it come up; a session an event ended stops at once. force draws even
// inside the frame interval, for a test that asks for a frame.
func (s *session) step(now time.Time, force bool) (action loopAction, wait time.Duration, err error) {
	if s.ended {
		return loopStop, 0, nil
	}
	if s.platform != nil {
		if err := s.platform.Err(); err != nil {
			return loopStop, 0, err
		}
	}
	if s.dismissing {
		if s.released(now) {
			return loopStop, 0, nil
		}
		return loopWait, s.dismissWait(now), nil
	}
	if surface, ok := s.canvasSurface(); ok {
		if surface.TakeInputApplied() {
			s.dirty = true
		}
		if surface.TakeGrabCanceled() {
			s.grabCanceled = true
			s.grabGate.disarm()
			s.clearGrabRelease()
			event, _ := Record{Kind: RecordFocus}.event()
			if s.handle(event, now) {
				return loopStop, 0, nil
			}
		}
		if !surface.GrabActive() {
			s.grabGate.disarm()
			s.clearGrabRelease()
		}
		// Nothing needs drawing on an idle, hidden output. Complete the
		// timeout here without making release depend on another Present.
		// Queued input must first reach Layout so it can reopen or hold focus.
		if s.grabReleaseExpired(now) && !s.dirty && !force {
			if err := s.finishGrab(surface, false, now); err != nil {
				return loopStop, 0, err
			}
		}
		if !s.grabReleasing && s.grabGate.armed && s.grabGate.open(&s.policy.hold, now) {
			s.dirty = true
		}
	}
	if !s.frameDue.IsZero() && !now.Before(s.frameDue) {
		s.dirty = true
	}
	if !s.dirty && !s.animate && !force {
		wait := s.grabWait(now)
		if !s.frameDue.IsZero() {
			if remaining := s.frameDue.Sub(now); wait == 0 || remaining < wait {
				wait = remaining
			}
		}
		// An idle window still frees the opacity layers a fade left.
		if s.renderer != nil {
			if trim := s.renderer.TrimLayers(); trim > 0 && (wait == 0 || trim < wait) {
				wait = trim
			}
		}
		return loopWait, wait, nil
	}
	if s.animate && !force && !s.grabReleaseExpired(now) {
		// Fold early events into the pending frame so input bursts cannot
		// outrun the display.
		if remaining := s.interval - now.Sub(s.previousFrame); remaining > 0 {
			return loopWait, remaining, nil
		}
	}
	return loopDraw, 0, nil
}

// canvasSurface returns the platform surface when this session composes a
// canvas on one.
func (s *session) canvasSurface() (canvasSurface, bool) {
	if s.options.Surface != SurfaceCanvas {
		return nil, false
	}
	surface, ok := s.platform.(canvasSurface)
	return surface, ok
}

// resolveGrab decides whether the canvas holds the focus grab after this
// frame. A request keeps it unless the compositor took it away; a release
// waits behind grabGate for the keys pressed on the surface to come up.
func (s *session) resolveGrab(canvas canvasSurface, now time.Time) bool {
	if !s.canvas.Keyboard {
		s.grabCanceled = false
	}
	if s.canvas.Keyboard && !s.grabCanceled {
		s.grabGate.disarm()
		s.clearGrabRelease()
		return true
	}
	if !canvas.GrabActive() {
		s.grabGate.disarm()
		s.clearGrabRelease()
		return false
	}
	if !s.policy.hold.held() {
		// An empty hold has no key deadline. A later press while the native
		// acknowledgment is pending must get its own held-key interval.
		s.grabGate.disarm()
		s.grabReleasing = true
		return false
	}
	// Preserve a fail-safe only while the same lost hold is still nonempty.
	// Every newly held interval cancels the native acknowledgment deadline;
	// an already expired hold must not restart or repeatedly warn.
	if s.grabReleasing && s.grabGate.expired(&s.policy.hold, now) {
		return false
	}
	s.clearGrabRelease()
	s.grabGate.arm(now)
	if !s.grabGate.open(&s.policy.hold, now) {
		return true
	}
	if s.grabGate.expired(&s.policy.hold, now) {
		s.warn("keys still down %v after the panel closed; giving up keyboard focus", keyboardHoldFailSafe)
	}
	s.grabReleasing = true
	return false
}

func (s *session) clearGrabRelease() {
	s.grabReleasing = false
	s.grabReleaseDeadline = time.Time{}
}

func (s *session) grabReleaseExpired(now time.Time) bool {
	return !s.grabReleaseDeadline.IsZero() && !now.Before(s.grabReleaseDeadline)
}

// grabWait uses the event loop's ordinary timed wait, with no polling or
// redraws while the compositor has not acknowledged the compact input.
func (s *session) grabWait(now time.Time) time.Duration {
	wait := s.grabGate.wait(&s.policy.hold, now)
	if !s.grabReleaseDeadline.IsZero() {
		remaining := s.grabReleaseDeadline.Sub(now)
		if wait == 0 || remaining < wait {
			wait = remaining
		}
	}
	return wait
}

// finishGrab preserves the native acknowledgment path, then bounds only a
// release that is still pending. Later visual frames and callback replacement
// do not renew the deadline for the same release request.
func (s *session) finishGrab(canvas canvasSurface, active bool, now time.Time) error {
	if err := canvas.SetGrab(active); err != nil {
		return err
	}
	if active || !canvas.GrabActive() {
		s.grabReleaseDeadline = time.Time{}
		if !active {
			s.grabGate.disarm()
			s.clearGrabRelease()
		}
		return nil
	}
	if s.grabReleaseDeadline.IsZero() {
		s.grabReleaseDeadline = now.Add(inputCommitFailSafe)
	} else if s.grabReleaseExpired(now) {
		canvas.ForceReleaseGrab()
		s.grabGate.disarm()
		s.clearGrabRelease()
		s.warn("compositor did not acknowledge compact input within %v; forcing keyboard focus release", inputCommitFailSafe)
	}
	return nil
}

// draw stages the regions from the completed layout, presents that picture,
// and only then changes keyboard ownership.
func (s *session) draw(now time.Time) error {
	// Input arriving during the frame, such as the focus events a grab
	// request sends back, sets dirty again for the next.
	s.dirty = false
	if err := s.errors.take(); err != nil {
		return err
	}
	// A picker's answer reaches the application before the layout that can
	// show it.
	s.system.deliver()
	width, height, err := s.host.Size()
	if err != nil {
		return fmt.Errorf("get window size: %w", err)
	}
	pixelWidth, pixelHeight, err := s.host.RenderOutputSize()
	if err != nil {
		return fmt.Errorf("get render output size: %w", err)
	}
	// Whole layout units prevent the rounded-corner mask from addressing past the pixel surface.
	layoutWidth := max(float32(int32(float32(width)/s.currentScale)), 1)
	layoutHeight := max(float32(int32(float32(height)/s.currentScale)), 1)
	// A density change invalidates Clay's measured-word widths.
	if density := float32(pixelWidth) / layoutWidth; density != s.drawDensity {
		if s.drawDensity != 0 {
			claygo.ResetMeasureTextCache()
		}
		s.drawDensity = density
	}
	s.renderer.Configure(int32(layoutWidth), int32(layoutHeight), pixelWidth, pixelHeight)
	s.clay.SetLayoutDimensions(claygo.Dimensions{Width: layoutWidth, Height: layoutHeight})
	s.coordinateScaleX, s.coordinateScaleY = float32(width)/layoutWidth, float32(height)/layoutHeight
	s.input.SetCoordinateScale(s.coordinateScaleX, s.coordinateScaleY)
	s.clay.SetPointerState(s.input.Pointer(), s.input.PointerDown())
	s.input.BeginFrame()
	s.clay.BeginLayout()
	s.previousFrame = now
	frame := Frame{Clay: s.clay, Input: s.input, Width: layoutWidth, Height: layoutHeight, Now: now, canvas: cloneCanvas(s.canvas)}
	s.app.Layout(&frame)
	commands := frame.EndLayout()
	if err := s.errors.take(); err != nil {
		return err
	}
	if s.inspect != nil {
		s.inspect(commands)
	}
	canvas, ok := s.canvasSurface()
	if s.options.Surface == SurfaceCanvas && !ok {
		return errors.New("canvas platform does not support shell composition")
	}
	grab := false
	if ok {
		s.canvas = cloneCanvas(frame.canvas)
		grab = s.resolveGrab(canvas, now)
		s.canvasFrame = CanvasFrame{
			Edge:     s.canvas.Edge,
			Reserved: windowMargin(s.canvas.Reserved, s.currentScale),
			Input:    resolveRegion(s.canvas.Input, s.canvas.InputElements, s.clay, layoutWidth, layoutHeight, s.coordinateScaleX, s.coordinateScaleY),
			Visible:  resolveRegion(s.canvas.Visible, s.canvas.VisibleElements, s.clay, layoutWidth, layoutHeight, float32(pixelWidth)/layoutWidth, float32(pixelHeight)/layoutHeight),
		}
		// Keep pointer input modal while waiting for keys, without holding
		// the animation or expanding the region the compositor draws.
		if grab {
			s.canvasFrame.Input = Region{Full: true}
		}
		if err := canvas.StageCanvas(s.canvasFrame); err != nil {
			return err
		}
		// A dirty timeout pass evaluates input first, but releases before
		// rendering so an unrendered output cannot block the fallback.
		if !grab && s.grabReleaseExpired(now) {
			if err := s.finishGrab(canvas, false, now); err != nil {
				return err
			}
		}
	}
	if err := s.renderer.Render(commands); err != nil {
		return err
	}
	if ok {
		if err := s.finishGrab(canvas, grab, now); err != nil {
			return err
		}
	}
	s.input.EndFrame()
	scaleChanged := false
	if frame.window != nil {
		if s.options.Surface == SurfaceCanvas {
			return errors.New("canvas surface cannot change window geometry")
		}
		if frame.window.Width <= 0 || frame.window.Height <= 0 {
			return fmt.Errorf("window geometry must be positive: %dx%d", frame.window.Width, frame.window.Height)
		}
		nextScale := s.scale(frame.window.Scale)
		if err := s.host.SetSize(
			int32(windowSize(frame.window.Width, nextScale)),
			int32(windowSize(frame.window.Height, nextScale)),
		); err != nil {
			return fmt.Errorf("resize window: %w", err)
		}
		scaleChanged = nextScale != s.currentScale
		s.currentScale = nextScale
	}
	if frame.scale != nil {
		if s.options.Surface != SurfaceCanvas {
			return errors.New("only a canvas surface can change scale without a window request")
		}
		nextScale := s.scale(*frame.scale)
		scaleChanged = scaleChanged || nextScale != s.currentScale
		s.currentScale = nextScale
	}
	if scaleChanged {
		s.dirty = true
	}
	if err := s.applySystem(&frame); err != nil {
		return err
	}
	s.animate = frame.animate
	s.frameDue = time.Time{}
	if frame.due > 0 {
		s.frameDue = now.Add(frame.due)
	}
	if frame.quit {
		// The application asked to quit: the surface goes away now, or
		// hides until the keys pressed on it come up, and draws no more.
		s.animate = false
		done, err := s.dismiss(now)
		if err != nil {
			return err
		}
		s.ended = s.ended || done
	}
	return nil
}

// handle applies one event: to the application while it runs, to the hold
// of a concealed surface while it dismisses. It reports whether the event
// ends the session at once.
func (s *session) handle(event *sdl.Event, now time.Time) bool {
	keys := s.enterKeys(event)
	s.record.write(event, now, keys)
	if event.Type == sdl.EVENT_WINDOW_DISPLAY_SCALE_CHANGED {
		s.system.rescaled = true
	}
	if event.Type == sdl.EVENT_RENDER_TARGETS_RESET && s.renderer != nil {
		s.renderer.TargetsReset()
		s.dirty = true
	}
	if s.dismissing {
		s.ended = s.ended || handleDismissingEvent(event, &s.policy, keys)
		return s.ended
	}
	quit, dirty := handleEvent(s.input, event, &s.policy, keys)
	if !s.policy.hold.held() {
		// Observe the empty interval between releases and presses even when
		// SDL delivers both in one batch before the next layout pass.
		dirty = dirty || s.grabGate.armed
		s.grabGate.disarm()
	}
	s.dirty = s.dirty || dirty
	s.ended = s.ended || quit
	return s.ended
}

// enterKeys snapshots the keys down as focus arrives, taken once so the
// recording and the keyboard hold see the same list; nil for other events.
func (s *session) enterKeys(event *sdl.Event) []sdl.Scancode {
	if event.Type != sdl.EVENT_WINDOW_FOCUS_GAINED || s.keysDown == nil {
		return nil
	}
	return s.keysDown()
}

// dismiss starts the quit the application requested. It reports done when
// nothing pressed on the surface is still down; otherwise the surface is
// concealed and the caller waits until released reports true.
func (s *session) dismiss(now time.Time) (done bool, err error) {
	s.dismissGate.arm(now)
	if s.dismissGate.open(&s.policy.hold, now) {
		return true, nil
	}
	s.dismissing = true
	return false, s.conceal()
}

// conceal clears overlays while held keys delay teardown. A normal window
// retains its last frame; canvases normally close their panel without quitting.
func (s *session) conceal() error {
	if s.options.Surface == SurfaceWindow {
		return nil
	}
	if err := s.renderer.Render(claygo.RenderCommandArray{}); err != nil {
		return err
	}
	if surface, ok := s.platform.(concealable); ok {
		surface.Conceal()
	}
	return nil
}

// released reports whether a concealed surface may finally go away.
func (s *session) released(now time.Time) bool {
	if !s.dismissGate.open(&s.policy.hold, now) {
		return false
	}
	if s.dismissGate.expired(&s.policy.hold, now) {
		s.warn("keys still down %v after dismissal; giving up keyboard focus", keyboardHoldFailSafe)
	}
	return true
}

// dismissWait returns how long a caller may block before the dismissal's fail-safe passes.
func (s *session) dismissWait(now time.Time) time.Duration {
	return s.dismissGate.wait(&s.policy.hold, now)
}

func (s *session) warn(format string, arguments ...any) {
	if s.warnings != nil {
		fmt.Fprintf(s.warnings, "claygo-ui: "+format+"\n", arguments...)
	}
}
