package runtime

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/signal"
	goruntime "runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/Zyko0/go-sdl3/ttf"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/diagnostics"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/renderconfig"
	clayrenderer "github.com/befabri/claygo-ui/renderer"
)

// Options configures a UI application window.
type Options struct {
	Title string
	// Width and Height are layout units, before Scale is applied.
	Width   int
	Height  int
	Surface SurfaceMode
	// ShellSurface attaches the native surface for every mode but
	// SurfaceWindow on Wayland, such as a layer-shell surface.
	ShellSurface func(*sdl.Window, Options) (PlatformSurface, error)
	Namespace    string
	// Canvas configures the persistent shell surface.
	Canvas CanvasOptions
	// Output optionally selects a canvas by its Wayland connector name. Empty lets
	// the compositor select the output when the layer is created.
	Output string
	// Scale magnifies the layout unless CLAYGO_UI_UI_SCALE overrides it.
	Scale              float32
	DismissOnFocusLoss bool
	// MaxLayoutElements is Clay's element capacity; zero uses its default.
	MaxLayoutElements int32
	// MaxMeasuredWords is Clay's text-measurement capacity; zero uses its default.
	MaxMeasuredWords int32
	// SubpixelText lays text out at its glyphs' true advances, as a browser
	// does; see renderer.Options.SubpixelText.
	SubpixelText bool
}

const (
	minimumUIScale = 0.5
	maximumUIScale = 4
)

// resolveScale clamps the requested scale unless CLAYGO_UI_UI_SCALE overrides it.
func resolveScale(requested float32) float32 {
	scale := requested
	if raw := strings.TrimSpace(os.Getenv("CLAYGO_UI_UI_SCALE")); raw != "" {
		// ParseFloat accepts non-finite values, which would corrupt layout division.
		parsed, err := strconv.ParseFloat(raw, 32)
		switch {
		case err != nil:
			fmt.Fprintf(os.Stderr, "claygo-ui: ignoring CLAYGO_UI_UI_SCALE=%q: %v\n", raw, err)
		case math.IsNaN(parsed) || math.IsInf(parsed, 0):
			fmt.Fprintf(os.Stderr, "claygo-ui: ignoring non-finite CLAYGO_UI_UI_SCALE=%q\n", raw)
		default:
			scale = float32(parsed)
		}
	}
	return clampScale(scale)
}

// clampScale keeps a scale within the supported range; a non-positive value means 1.
func clampScale(scale float32) float32 {
	if !(scale > 0) {
		return 1
	}
	return min(max(scale, minimumUIScale), maximumUIScale)
}

// windowSize rounds up so conversion back to layout units cannot lose a unit.
func windowSize(layout int, scale float32) int {
	return renderconfig.WindowSize(layout, scale)
}

// canvasPlaceholderWidth seeds a canvas before the compositor reports its output width.
const canvasPlaceholderWidth = 1280

// windowMargin preserves zero so a flush strip does not acquire a scaled gap.
func windowMargin(layout int, scale float32) int {
	if layout <= 0 {
		return 0
	}
	return windowSize(layout, scale)
}

// Frame is the state available to one immediate-mode layout pass.
type Frame struct {
	Clay   *claygo.Context
	Input  *input.State
	Width  float32
	Height float32
	// Now is shared by every animated value in the frame.
	Now time.Time

	quit        bool
	canvas      CanvasRequest
	afterLayout []func()
	window      *WindowRequest
	scale       *float32
	animate     bool
	// due is how long the runtime may idle before the next frame, or zero
	// when no frame was asked for at a deadline.
	due time.Duration

	title       *string
	folderPicks []folderPick
}

// WindowRequest changes an ordinary application's layout size and scale. It is
// applied by the runtime on the SDL thread after the current frame.
type WindowRequest struct {
	Width  int
	Height int
	Scale  float32
}

// EndLayout completes Clay layout and resolves this frame's render metadata.
// Run and Virtual call it; a caller rendering a hand-built frame must do so too.
func (f *Frame) EndLayout() claygo.RenderCommandArray {
	commands := f.Clay.EndLayout(0)
	for _, read := range f.afterLayout {
		read()
	}
	f.afterLayout = nil
	return commands
}

// AfterLayout reads this frame's completed geometry before it is presented.
// The callback may retain measurements and RequestFrame when they change;
// it must not declare or alter the layout that has just completed.
func (f *Frame) AfterLayout(read func()) { f.afterLayout = append(f.afterLayout, read) }

// SetWindow changes an ordinary window. Canvas geometry belongs to its output.
func (f *Frame) SetWindow(request WindowRequest) { f.window = new(request) }

// Window reports the geometry this frame requested, if any.
func (f *Frame) Window() (WindowRequest, bool) {
	if f.window == nil {
		return WindowRequest{}, false
	}
	return *f.window, true
}

// SetScale changes a canvas layout scale without resizing its native surface.
func (f *Frame) SetScale(scale float32) { f.scale = new(scale) }

// SetCanvas requests interaction and coverage for the picture drawn in this frame.
func (f *Frame) SetCanvas(request CanvasRequest) { f.canvas = cloneCanvas(request) }

// Canvas returns the request for this frame, initially the preceding frame's request.
func (f *Frame) Canvas() CanvasRequest { return cloneCanvas(f.canvas) }

type clayErrorRecorder struct {
	first error
}

func (r *clayErrorRecorder) record(data claygo.ErrorData) {
	if r.first == nil {
		r.first = fmt.Errorf("claygo layout error (type %d): %s", data.Type, data.Text)
	}
}

func (r *clayErrorRecorder) take() error {
	err := r.first
	r.first = nil
	return err
}

// Quit ends the application after this frame. The runtime conceals the
// surface at once but keeps it mapped and focused until every key pressed on
// it has come up, so the key that dismissed it cannot reach the window beneath.
func (f *Frame) Quit() { f.quit = true }

// RequestFrame schedules one frame as soon as the display can take it.
func (f *Frame) RequestFrame() { f.animate = true }

// RequestFrameAfter schedules one frame delay from now and none before it,
// which is how something that changes at intervals, a blinking caret for one,
// is drawn at each change while the runtime idles between them. The earliest
// request of a frame wins, and a request lasts until the next frame is drawn.
func (f *Frame) RequestFrameAfter(delay time.Duration) {
	delay = max(delay, time.Nanosecond)
	if f.due == 0 || delay < f.due {
		f.due = delay
	}
}

// Animating reports whether this frame asked for another one.
func (f *Frame) Animating() bool { return f.animate }

// Application declares immediate-mode frames after applying input mutations.
type Application interface {
	Layout(*Frame)
}

// Wakeable applications receive a thread-safe callback for requesting a frame.
type Wakeable interface {
	SetWake(func())
}

// Closable applications release backend resources after the SDL loop stops.
type Closable interface {
	Close() error
}

// Run owns the SDL main thread and blocks between visual changes.
func Run(options Options, application Application) (result error) {
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	applicationClosed := false
	closeApplication := func() {
		if applicationClosed {
			return
		}
		applicationClosed = true
		if closable, ok := application.(Closable); ok {
			_ = closable.Close()
		}
	}
	// This defer covers initialization failures; startup registers another
	// close below so application workers stop before SDL teardown.
	defer closeApplication()
	profile, err := diagnostics.StartFromEnvironment()
	if err != nil {
		return err
	}
	profileClosed := false
	// The explicit close after the loop precedes resource cleanup; this defer covers initialization failures.
	defer func() {
		if !profileClosed {
			result = errors.Join(result, profile.Close())
		}
	}()

	initialReserved := options.Canvas.Reserved
	options, layoutOptionWidth, layoutOptionHeight, scale := prepareOptions(options, resolveScale)

	// Finding the fonts runs other programs; it proceeds while SDL starts
	// and the window and its renderer are created.
	fonts := clayrenderer.StartFontDiscovery()
	if err := loadSDL(); err != nil {
		return err
	}
	defer sdl.CloseLibrary()
	// SDL drops a button press that arrives within ten milliseconds of a
	// window's focus event, treating it as the click that activated the
	// window. A layer surface is given focus by the compositor, on map or
	// when it turns exclusive, never by a click, so a click that follows
	// focus that closely is a real click: on a panel that just opened under
	// the pointer, for one.
	if err := sdl.SetHint(sdl.HINT_MOUSE_FOCUS_CLICKTHROUGH, "1"); err != nil {
		return fmt.Errorf("let clicks through to freshly focused surfaces: %w", err)
	}
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		return fmt.Errorf("initialize SDL3: %w", err)
	}
	defer sdl.Quit()
	shutdownContext, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	stopShutdownWatch := watchForShutdown(shutdownContext, func() {
		_ = sdl.PushEvent(&sdl.Event{Type: sdl.EVENT_QUIT})
	})
	// Join before SDL teardown because cancellation may still choose the wakeup case.
	defer stopShutdownWatch()
	if err := ttf.LoadLibrary(ttf.Path()); err != nil {
		return fmt.Errorf("load SDL3_ttf shared library: %w", err)
	}
	defer ttf.CloseLibrary()
	if err := ttf.Init(); err != nil {
		return fmt.Errorf("initialize SDL3_ttf: %w", err)
	}
	defer ttf.Quit()

	resources, err := createWindowResources(options)
	if err != nil {
		return err
	}
	defer resources.close()
	window := resources.window
	sdlRenderer := resources.renderer

	rendererOptions := clayrenderer.Options{
		Transparent: options.Surface != SurfaceWindow, Fonts: fonts, SubpixelText: options.SubpixelText,
	}
	if environmentEnabled("CLAYGO_UI_RENDER_DIAGNOSTICS") {
		rendererOptions.Diagnostics = os.Stderr
	}
	renderer, err := clayrenderer.New(sdlRenderer, rendererOptions)
	if err != nil {
		return err
	}
	defer renderer.Close()
	wake := func() {
		_ = sdl.PushEvent(&sdl.Event{Type: sdl.EVENT_USER})
	}
	renderer.SetWake(wake)
	defer renderer.SetWake(nil)

	if options.MaxLayoutElements > 0 || options.MaxMeasuredWords > 0 {
		if claygo.GetCurrentContext() != nil {
			return fmt.Errorf("configure Clay layout capacities before creating a context")
		}
		if options.MaxLayoutElements > 0 {
			claygo.SetMaxElementCount(options.MaxLayoutElements)
		}
		if options.MaxMeasuredWords > 0 {
			claygo.SetMaxMeasureTextCacheWordCount(options.MaxMeasuredWords)
		}
	}
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	layoutErrors := clayErrorRecorder{}
	clay := claygo.Initialize(arena, claygo.Dimensions{
		Width: float32(layoutOptionWidth), Height: float32(layoutOptionHeight),
	}, claygo.ErrorHandler{
		Func: layoutErrors.record,
	})
	clay.SetMeasureTextFunction(renderer.MeasureText, nil)
	inputState := input.NewWithModifierSource(clay, sdl.GetModState)
	inputState.SetTextMeasure(renderer.TextSize)
	inputState.SetTextFit(renderer.TextFit)
	readPrimary, writePrimary, withdrawPrimary := primarySelectionClipboard()
	inputState.SetClipboard(input.Clipboard{
		Read: sdl.GetClipboardText, Write: sdl.SetClipboardText,
		ReadPrimary: readPrimary, WritePrimary: writePrimary, WithdrawPrimary: withdrawPrimary,
	})
	inputState.SetScale(scale)
	if err := layoutErrors.take(); err != nil {
		return err
	}
	if err := window.StartTextInput(); err != nil {
		return fmt.Errorf("start SDL text input: %w", err)
	}
	defer window.StopTextInput()
	// Stop application workers before window and SDL resources are released.
	defer closeApplication()
	if wakeable, ok := application.(Wakeable); ok {
		wakeable.SetWake(wake)
		defer wakeable.SetWake(nil)
	}

	record, err := recorderFromEnvironment(time.Now())
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, record.close()) }()
	host := sdlHost{window: window, renderer: sdlRenderer, cursors: make(map[sdl.SystemCursor]*sdl.Cursor)}
	defer host.destroyCursors()
	s := newSession(sessionConfig{
		options: options, app: application, host: host,
		platform: resources.platform, clay: clay, renderer: renderer, input: inputState, errors: &layoutErrors,
		warnings: os.Stderr, record: record, scale: resolveScale, initial: scale, initialReserved: initialReserved,
		keysDown: func() []sdl.Scancode { return pressedScancodes(sdl.GetKeyboardState()) }, wake: wake,
	})
	defer s.system.close()
	pacer := newFramePacer(window)
	// nextEvent blocks for an event, for at most wait when it is positive.
	nextEvent := func(event *sdl.Event, wait time.Duration) (received bool, err error) {
		if wait > 0 {
			return sdl.WaitEventTimeout(event, ceilMilliseconds(wait)), nil
		}
		if err := sdl.WaitEvent(event); err != nil {
			return false, fmt.Errorf("wait for SDL3 event: %w", err)
		}
		return true, nil
	}
	// drain hands the session the events that have arrived, stopping at
	// one that ends it.
	drain := func() {
		var event sdl.Event
		now := time.Now()
		for sdl.PollEvent(&event) {
			if s.handle(&event, now) {
				return
			}
		}
	}
	// SDL paces a vsynced present by waiting for the surface's frame callback,
	// and a layer surface gets none until it has a buffer: the first present
	// would wait out SDL's 50 ms timeout before showing anything. The first
	// frame is presented unpaced and vsync starts with the second.
	paced := false
	loopErr := func() error {
		for {
			// A frame vsync paced past the interval is followed by another
			// due at once; the events that arrived meanwhile go first, so a
			// steady animation never starves input.
			drain()
			now := time.Now()
			s.interval = pacer.interval(now)
			action, wait, err := s.step(now, false)
			if err != nil {
				return err
			}
			switch action {
			case loopStop:
				return nil
			case loopDraw:
				if err := s.draw(time.Now()); err != nil {
					return err
				}
				if !paced {
					paced = true
					_ = sdlRenderer.SetVSync(1)
				}
				continue
			}
			var event sdl.Event
			received, err := nextEvent(&event, wait)
			if err != nil {
				return err
			}
			if received {
				s.handle(&event, time.Now())
			}
		}
	}()
	// Stop profiling before cleanup so the heap capture includes live application resources.
	profileErr := profile.Close()
	profileClosed = true
	return errors.Join(loopErr, profileErr)
}

// sdlHost presents a session through an SDL window.
type sdlHost struct {
	window   *sdl.Window
	renderer *sdl.Renderer
	// cursors holds the system cursors SetCursor made, by shape.
	cursors map[sdl.SystemCursor]*sdl.Cursor
}

func (h sdlHost) Size() (int32, int32, error)             { return h.window.Size() }
func (h sdlHost) RenderOutputSize() (int32, int32, error) { return h.renderer.RenderOutputSize() }
func (h sdlHost) SetSize(width, height int32) error       { return h.window.SetSize(width, height) }
func (h sdlHost) SetTitle(title string) error             { return h.window.SetTitle(title) }

// framePacer delays animation frames when presentation does not provide pacing.
type framePacer struct {
	window  *sdl.Window
	current time.Duration
	readAt  time.Time
}

// frameIntervalReadInterval balances monitor-change detection against
// per-frame display queries.
const frameIntervalReadInterval = 2 * time.Second

func newFramePacer(window *sdl.Window) *framePacer {
	return &framePacer{window: window, current: DefaultFrameInterval}
}

// interval is the display's frame interval, reread now and then.
func (p *framePacer) interval(now time.Time) time.Duration {
	if p.window != nil && now.Sub(p.readAt) >= frameIntervalReadInterval {
		p.readAt = now
		p.current = displayFrameInterval(p.window)
	}
	return p.current
}

func displayFrameInterval(window *sdl.Window) time.Duration {
	mode, err := sdl.GetDisplayForWindow(window).CurrentDisplayMode()
	if err != nil || mode == nil || !(mode.RefreshRate > 0) {
		return DefaultFrameInterval
	}
	return frameIntervalFor(mode.RefreshRate)
}

func frameIntervalFor(refreshRate float32) time.Duration {
	if !(refreshRate >= 20) || refreshRate > 1000 {
		return DefaultFrameInterval
	}
	return time.Duration(float64(time.Second) / float64(refreshRate))
}

// watchForShutdown makes its stop function wait until cancellation can no longer call wake.
func watchForShutdown(ctx context.Context, wake func()) func() {
	stop := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		select {
		case <-ctx.Done():
			wake()
		case <-stop:
		}
	}()
	return func() {
		close(stop)
		<-exited
	}
}

func environmentEnabled(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "", "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

// windowEventPolicy is the window lifecycle state that outlives one event.
type windowEventPolicy struct {
	dismissOnFocusLoss bool
	hadFocus           bool
	hold               keyboardHold
}

// observe feeds the keyboard hold from focus and key events. keys lists the
// keys already down as focus arrives and is ignored for other events.
func (policy *windowEventPolicy) observe(event *sdl.Event, keys []sdl.Scancode) {
	switch event.Type {
	case sdl.EVENT_WINDOW_FOCUS_GAINED:
		policy.hold.focusGained(keys)
	case sdl.EVENT_WINDOW_FOCUS_LOST:
		policy.hold.focusLost()
	case sdl.EVENT_KEY_DOWN:
		if keyboard := event.KeyboardEvent(); !keyboard.Repeat {
			policy.hold.keyDown(keyboard.Scancode)
		}
	case sdl.EVENT_KEY_UP:
		policy.hold.keyUp(event.KeyboardEvent().Scancode)
	}
}

// handleDismissingEvent serves a concealed surface: keys and focus feed the
// hold, and only the compositor or a signal ends the wait early.
func handleDismissingEvent(event *sdl.Event, policy *windowEventPolicy, keys []sdl.Scancode) (quit bool) {
	policy.observe(event, keys)
	return event.Type == sdl.EVENT_QUIT || event.Type == sdl.EVENT_WINDOW_CLOSE_REQUESTED
}

func handleEvent(inputState *input.State, event *sdl.Event, policy *windowEventPolicy, keys []sdl.Scancode) (quit, dirty bool) {
	policy.observe(event, keys)
	quit, dirty = inputState.Handle(event)
	switch event.Type {
	case sdl.EVENT_USER:
		dirty = true
	case sdl.EVENT_WINDOW_CLOSE_REQUESTED:
		quit = true
	case sdl.EVENT_WINDOW_FOCUS_GAINED:
		policy.hadFocus = true
		dirty = true
	case sdl.EVENT_WINDOW_FOCUS_LOST:
		if policy.dismissOnFocusLoss && policy.hadFocus {
			quit = true
		}
	case sdl.EVENT_WINDOW_EXPOSED,
		sdl.EVENT_WINDOW_SHOWN,
		sdl.EVENT_WINDOW_RESTORED,
		sdl.EVENT_WINDOW_RESIZED,
		sdl.EVENT_WINDOW_PIXEL_SIZE_CHANGED,
		sdl.EVENT_WINDOW_DISPLAY_SCALE_CHANGED:
		dirty = true
	}
	return quit, dirty
}

func loadSDL() error {
	candidates := []string{os.Getenv("SDL3_LIBRARY"), "libSDL3.so.0", "libSDL3.so"}
	var lastErr error
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if err := sdl.LoadLibrary(candidate); err == nil {
			if err := bindSDLSystem(candidate); err != nil {
				_ = sdl.CloseLibrary()
				return err
			}
			return nil
		} else {
			lastErr = err
		}
	}
	return fmt.Errorf("load SDL3 shared library: %w", lastErr)
}
