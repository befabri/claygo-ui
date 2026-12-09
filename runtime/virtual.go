package runtime

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	goruntime "runtime"
	"slices"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/Zyko0/go-sdl3/ttf"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/clock"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/progress"
	clayrenderer "github.com/befabri/claygo-ui/renderer"
)

// StartHeadless loads SDL and SDL3_ttf without a display so virtual screens
// can render. Loading SDL3_ttf locks the calling goroutine to its thread and
// stop unlocks it, so call both from the same goroutine.
func StartHeadless() (stop func(), err error) {
	if err := loadSDL(); err != nil {
		return nil, err
	}
	if err := sdl.Init(0); err != nil {
		_ = sdl.CloseLibrary()
		return nil, fmt.Errorf("initialize SDL3: %w", err)
	}
	if err := ttf.LoadLibrary(ttf.Path()); err != nil {
		goruntime.UnlockOSThread()
		sdl.Quit()
		_ = sdl.CloseLibrary()
		return nil, fmt.Errorf("load SDL3_ttf shared library: %w", err)
	}
	if err := ttf.Init(); err != nil {
		_ = ttf.CloseLibrary()
		goruntime.UnlockOSThread()
		sdl.Quit()
		_ = sdl.CloseLibrary()
		return nil, fmt.Errorf("initialize SDL3_ttf: %w", err)
	}
	return func() {
		ttf.Quit()
		_ = ttf.CloseLibrary()
		sdl.Quit()
		_ = sdl.CloseLibrary()
		goruntime.UnlockOSThread()
	}, nil
}

// VirtualOptions tunes a virtual screen beyond the application's Options.
type VirtualOptions struct {
	// Start is the clock's first reading; only Advance moves it.
	Start time.Time
	// Interval is the frame interval Advance steps by; zero means one 60 Hz frame.
	Interval time.Duration
	// OutputWidth and OutputHeight are the compositor output size in layout
	// units that a canvas fills; zero keeps the surface width
	// and uses 1440 rows.
	OutputWidth  int
	OutputHeight int
	// Warnings receives fail-safe notices; nil discards them.
	Warnings io.Writer
	// Clock, when set, follows the screen's time so the application's timers
	// fire as the walk advances. Start defaults to its reading.
	Clock *clock.Manual
}

const (
	defaultVirtualOutputHeight = 1440
	// settleFrameLimit bounds Settle so a permanent animation fails a test.
	settleFrameLimit = 400
)

// Virtual is an application session on an offscreen screen. It runs the
// same frame, canvas, dismissal, and keyboard-hold logic as Run, driven by
// scripted input in layout units and a clock that moves only when asked,
// and rendered by SDL's software renderer. A small compositor model stands
// in for the layer shell: it tracks keyboard focus, the keys pressed on the
// surface, and canvas coverage, and records a violation whenever the surface
// gives up keyboard focus with one of its keys still down.
type Virtual struct {
	options    Options
	virtual    VirtualOptions
	scale      float32
	session    *session
	compositor *virtualCompositor
	errors     clayErrorRecorder

	surface     *sdl.Surface
	sdlRenderer *sdl.Renderer
	renderer    *clayrenderer.Renderer
	width       int32
	height      int32

	now time.Time
	// wakes counts the application's wake requests, made from any
	// goroutine; wakesSeen is how many a frame has served.
	wakes     progress.Counter
	wakesSeen uint64
	frames    int
	done      bool
	closed    bool

	pending     []Record
	replayStart time.Time
	// failed is the error a pass at delivery raised, for the next pass a
	// caller can take an error from.
	failed error
	// actions is every scripted or replayed input, for Replay of a walk.
	actions []Record
	// texts is what the latest frame drew as text, in draw order.
	texts []DrawnText
	// cursor and title are what the application last showed; picks are
	// the folder pickers it opened that no answer has closed yet.
	cursor input.Cursor
	title  string
	picks  []virtualPick
	// clicks counts presses in quick succession, as the desktop does.
	clicks clickCounter
}

// DrawnText is a text a frame drew and its box in layout units.
type DrawnText struct {
	Text string
	Box  claygo.BoundingBox
}

// virtualPick is a folder picker waiting for AnswerFolderPick.
type virtualPick struct {
	start  string
	answer func(path string, err error)
}

// NewVirtual creates a virtual screen for application. StartHeadless must be
// running. Clay's global capacities are applied from options as Run does; the
// caller keeps ownership of application and closes it after Close.
func NewVirtual(options Options, application Application, virtual VirtualOptions) (*Virtual, error) {
	initialReserved := options.Canvas.Reserved
	options, layoutWidth, layoutHeight, scale := prepareOptions(options, clampScale)
	if options.MaxLayoutElements > 0 || options.MaxMeasuredWords > 0 {
		if claygo.GetCurrentContext() != nil {
			return nil, errors.New("configure Clay layout capacities before creating a context")
		}
		if options.MaxLayoutElements > 0 {
			claygo.SetMaxElementCount(options.MaxLayoutElements)
		}
		if options.MaxMeasuredWords > 0 {
			claygo.SetMaxMeasureTextCacheWordCount(options.MaxMeasuredWords)
		}
	}
	if virtual.Interval <= 0 {
		virtual.Interval = DefaultFrameInterval
	}
	if virtual.OutputHeight <= 0 {
		virtual.OutputHeight = defaultVirtualOutputHeight
	}
	if virtual.Start.IsZero() && virtual.Clock != nil {
		virtual.Start = virtual.Clock.Now()
	}
	if virtual.Start.IsZero() {
		virtual.Start = time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	}
	v := &Virtual{options: options, virtual: virtual, scale: scale, now: virtual.Start, title: options.Title}
	v.compositor = &virtualCompositor{screen: v, exclusive: surfaceTakesKeyboard(options.Surface)}
	if virtual.Clock != nil {
		virtual.Clock.Set(virtual.Start)
	}
	if options.Surface == SurfaceCanvas {
		if virtual.OutputWidth > 0 {
			layoutWidth = virtual.OutputWidth
		}
		layoutHeight = virtual.OutputHeight
		options.Width, options.Height = windowSize(layoutWidth, scale), windowSize(layoutHeight, scale)
	}
	if err := v.createTarget(int32(options.Width), int32(options.Height)); err != nil {
		return nil, err
	}
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{
		Width: float32(layoutWidth), Height: float32(layoutHeight),
	}, claygo.ErrorHandler{Func: v.errors.record})
	clay.SetMeasureTextFunction(v.renderer.MeasureText, nil)
	inputState := input.New(clay)
	inputState.SetTextMeasure(v.renderer.TextSize)
	inputState.SetTextFit(v.renderer.TextFit)
	// A virtual window has a clipboard and primary selection of its own, so
	// a script can cut and paste without reaching the desktop's.
	clipboard, primary := "", ""
	inputState.SetClipboard(input.Clipboard{
		Read:         func() (string, error) { return clipboard, nil },
		Write:        func(value string) error { clipboard = value; return nil },
		ReadPrimary:  func() (string, error) { return primary, nil },
		WritePrimary: func(value string) error { primary = value; return nil },
		WithdrawPrimary: func(value string) error {
			if primary == value {
				primary = ""
			}
			return nil
		},
	})
	inputState.SetScale(scale)
	if err := v.errors.take(); err != nil {
		v.Close()
		return nil, err
	}
	v.session = newSession(sessionConfig{
		options: options, app: application, host: virtualHost{screen: v}, platform: v.compositor,
		clay: clay, renderer: v.renderer, input: inputState, errors: &v.errors,
		warnings: virtual.Warnings, scale: clampScale, initial: scale, initialReserved: initialReserved,
		keysDown: v.compositor.enterKeys, inspect: v.recordTexts, wake: v.wake,
	})
	v.session.interval = virtual.Interval
	if wakeable, ok := application.(Wakeable); ok {
		wakeable.SetWake(v.wake)
	}
	v.renderer.SetWake(v.wake)
	// A window or overlay is focused as soon as it appears; a canvas waits for
	// an explicit focus grab.
	if v.compositor.exclusive {
		v.compositor.setFocus(true)
	}
	return v, nil
}

// wake asks for a frame from any goroutine, as Run's SDL user event does.
func (v *Virtual) wake() { v.wakes.Add() }

// takeWakes reports whether the application asked for a frame since the
// last one, and counts those requests as served.
func (v *Virtual) takeWakes() bool {
	count := v.wakes.Count()
	if count == v.wakesSeen {
		return false
	}
	v.wakesSeen = count
	return true
}

// WaitWake blocks until the application asks for a frame it has not been
// given, so a test waits for a worker's result on the request it makes
// rather than on time.
func (v *Virtual) WaitWake(ctx context.Context) error {
	_, err := v.wakes.Wait(ctx, v.wakesSeen)
	return err
}

// setNow moves the screen's clock and the application's with it, firing the
// timers that come due.
func (v *Virtual) setNow(now time.Time) {
	v.now = now
	if v.virtual.Clock != nil {
		v.virtual.Clock.Set(now)
	}
}

// followClock catches the screen's time up with an external clock a test
// advanced on its own.
func (v *Virtual) followClock() {
	if v.virtual.Clock != nil && v.virtual.Clock.Now().After(v.now) {
		v.now = v.virtual.Clock.Now()
	}
}

// prepareOptions fills defaults and converts sizes to window units, returning
// the layout sizes that stay in layout units.
func prepareOptions(options Options, resolve func(float32) float32) (prepared Options, layoutWidth, layoutHeight int, scale float32) {
	if options.Title == "" {
		options.Title = "claygo-ui"
	}
	if options.Width <= 0 {
		options.Width = 720
		if options.Surface == SurfaceCanvas {
			// The compositor replaces this seed width on the first layer-surface configure.
			options.Width = canvasPlaceholderWidth
		}
	}
	if options.Height <= 0 {
		options.Height = 720
	}
	scale = resolve(options.Scale)
	layoutWidth, layoutHeight = options.Width, options.Height
	options.Width = windowSize(layoutWidth, scale)
	options.Height = windowSize(layoutHeight, scale)
	options.Scale = scale
	options.Canvas.Reserved = windowMargin(options.Canvas.Reserved, scale)
	return options, layoutWidth, layoutHeight, scale
}

// createTarget builds the offscreen surface and renderers at a window size.
func (v *Virtual) createTarget(width, height int32) error {
	surface, err := sdl.CreateSurface(int(width), int(height), sdl.PIXELFORMAT_RGBA32)
	if err != nil {
		return fmt.Errorf("create virtual surface: %w", err)
	}
	sdlRenderer, err := surface.CreateSoftwareRenderer()
	if err != nil {
		surface.Destroy()
		return fmt.Errorf("create virtual renderer: %w", err)
	}
	renderer, err := clayrenderer.New(sdlRenderer, clayrenderer.Options{
		Transparent: v.options.Surface != SurfaceWindow, SubpixelText: v.options.SubpixelText,
	})
	if err != nil {
		sdlRenderer.Destroy()
		surface.Destroy()
		return err
	}
	v.surface, v.sdlRenderer, v.renderer = surface, sdlRenderer, renderer
	v.width, v.height = width, height
	return nil
}

func (v *Virtual) destroyTarget() {
	if v.renderer != nil {
		v.renderer.Close()
	}
	if v.sdlRenderer != nil {
		v.sdlRenderer.Destroy()
	}
	if v.surface != nil {
		v.surface.Destroy()
	}
	v.renderer, v.sdlRenderer, v.surface = nil, nil, nil
}

// resize replaces the target, as a compositor configure or window request would.
func (v *Virtual) resize(width, height int32) error {
	width, height = max(width, 1), max(height, 1)
	if width == v.width && height == v.height {
		return nil
	}
	v.destroyTarget()
	if err := v.createTarget(width, height); err != nil {
		return err
	}
	v.session.renderer = v.renderer
	v.renderer.SetWake(v.wake)
	v.session.clay.SetMeasureTextFunction(v.renderer.MeasureText, nil)
	claygo.ResetMeasureTextCache()
	v.session.dirty = true
	return nil
}

// Close releases the screen. The application stays open for its owner.
func (v *Virtual) Close() {
	if v.closed {
		return
	}
	v.closed = true
	if v.session != nil {
		v.session.system.close()
		if wakeable, ok := v.session.app.(Wakeable); ok {
			wakeable.SetWake(nil)
		}
	}
	v.destroyTarget()
	claygo.SetCurrentContext(nil)
}

// virtualHost reports and applies the offscreen surface size.
type virtualHost struct{ screen *Virtual }

func (h virtualHost) Size() (int32, int32, error) { return h.screen.width, h.screen.height, nil }
func (h virtualHost) RenderOutputSize() (int32, int32, error) {
	return h.screen.width, h.screen.height, nil
}
func (h virtualHost) SetSize(width, height int32) error { return h.screen.resize(width, height) }
func (h virtualHost) SetTitle(title string) error       { h.screen.title = title; return nil }
func (h virtualHost) SetCursor(cursor input.Cursor) error {
	h.screen.cursor = cursor
	return nil
}
func (h virtualHost) PickFolder(start string, answer func(string, error)) {
	h.screen.picks = append(h.screen.picks, virtualPick{start: start, answer: answer})
}

// virtualCompositor models the compositor's view of the surface: keyboard
// focus, the keys down on the seat, canvas coverage, and pointer routing. The
// pointer reaches the surface inside its input region; outside it, another
// window is under the cursor, so the surface sees a leave and a click there
// takes keyboard focus away. A surface with exclusive keyboard interactivity
// receives the pointer wherever it is, as Hyprland routes it. The model
// tracks the keys down on its own rather than sharing keyboardHold: a model
// that shared code with the thing it checks could not catch that thing's
// bug.
type virtualCompositor struct {
	screen *Virtual
	// focused and exclusive mirror keyboard focus and exclusive interactivity.
	focused   bool
	exclusive bool
	// inside reports that the surface has the pointer: it is within the
	// input region, or a button pressed there is still held.
	inside bool
	// held lists the buttons pressed on the surface and not yet released.
	// While one is, the surface keeps the pointer wherever it goes, as a
	// Wayland or X11 compositor's implicit grab gives it motion and the
	// release outside the window.
	held map[uint8]struct{}
	// down holds every key down on the seat, whether or not the surface is
	// focused; pressed holds the ones that went down while it was, and
	// inherited the ones already down when focus arrived, which the
	// compositor does not count as pressed on the surface.
	down      map[sdl.Scancode]struct{}
	pressed   map[sdl.Scancode]struct{}
	inherited map[sdl.Scancode]struct{}
	// enter is the key list handed to the session with the focus event
	// being delivered: a replayed recording's own list, or the modifiers the
	// seat model holds down.
	enter []sdl.Scancode

	frame      CanvasFrame
	requests   int
	grab       bool
	canceled   bool
	concealed  bool
	violations []string
}

func (c *virtualCompositor) Close() {}

func (c *virtualCompositor) Err() error { return nil }

// StageCanvas changes metadata without resizing the target.
func (c *virtualCompositor) StageCanvas(frame CanvasFrame) error {
	c.frame = frame.Clone()
	c.requests++
	return nil
}

// SetGrab moves keyboard focus with the grab, recording a violation when the
// surface lets go with one of its keys still down.
func (c *virtualCompositor) SetGrab(active bool) error {
	if active == c.grab {
		return nil
	}
	if !active {
		c.check("the canvas released its focus grab")
	}
	c.grab = active
	c.setFocus(active)
	return nil
}

func (c *virtualCompositor) GrabActive() bool { return c.grab }

func (c *virtualCompositor) ForceReleaseGrab() { _ = c.SetGrab(false) }

// Virtual input metadata applies synchronously when the frame is staged.
func (c *virtualCompositor) TakeInputApplied() bool { return false }

// TakeGrabCanceled reports, once, that a blur took the grab away.
func (c *virtualCompositor) TakeGrabCanceled() bool {
	canceled := c.canceled
	c.canceled = false
	return canceled
}

func (c *virtualCompositor) Conceal() { c.concealed = true }

// outputWidth is the modelled output's width in window units: the configured
// one, or the surface's own width when none was configured.
func (c *virtualCompositor) outputWidth() int {
	if c.screen.virtual.OutputWidth > 0 {
		return windowSize(c.screen.virtual.OutputWidth, c.screen.options.Scale)
	}
	return int(c.screen.width)
}

// outputHeight is the modelled output's height in window units.
func (c *virtualCompositor) outputHeight() int {
	return windowSize(c.screen.virtual.OutputHeight, c.screen.options.Scale)
}

// setFocus delivers the focus change. On gain it replays the modifiers held
// on the seat as presses, as SDL does from the compositor's enter list; the
// hold treats them as inherited. On loss the compositor hands every pressed
// key on.
func (c *virtualCompositor) setFocus(focused bool) {
	c.screen.deliverRecord(Record{Kind: RecordFocus, Down: focused})
}

// focusArrived notes focus gained with the keys the surface is told are
// already down: the record's own list when it carries one, else the
// modifiers the seat model holds. Those keys are inherited, not pressed.
func (c *virtualCompositor) focusArrived(record Record) {
	c.focused = true
	keys := record.Keys
	if keys == nil {
		keys = c.modifiersDown()
	}
	c.enter = slices.Clone(keys)
	c.inherited = make(map[sdl.Scancode]struct{}, len(keys))
	for _, code := range keys {
		c.inherited[code] = struct{}{}
		if c.down == nil {
			c.down = make(map[sdl.Scancode]struct{})
		}
		c.down[code] = struct{}{}
	}
}

// enterKeys is the session's focus-entry snapshot: the list the compositor
// model chose for the focus event being delivered.
func (c *virtualCompositor) enterKeys() []sdl.Scancode { return slices.Clone(c.enter) }

// modifiersDown lists the modifier keys down on the seat, which is all SDL
// reports pressed when focus arrives.
func (c *virtualCompositor) modifiersDown() []sdl.Scancode {
	var modifiers []sdl.Scancode
	for _, code := range []sdl.Scancode{
		sdl.SCANCODE_LSHIFT, sdl.SCANCODE_RSHIFT, sdl.SCANCODE_LCTRL, sdl.SCANCODE_RCTRL,
		sdl.SCANCODE_LALT, sdl.SCANCODE_RALT, sdl.SCANCODE_LGUI, sdl.SCANCODE_RGUI,
	} {
		if _, down := c.down[code]; down {
			modifiers = append(modifiers, code)
		}
	}
	return modifiers
}

// check records a violation when the surface is about to lose keyboard focus
// with one of its keys still down: the compositor would replay that key into
// the next surface.
func (c *virtualCompositor) check(action string) {
	if !c.focused || (!c.exclusive && !c.grab) || len(c.pressed) == 0 {
		return
	}
	keys := slices.Sorted(func(yield func(sdl.Scancode) bool) {
		for code := range c.pressed {
			if !yield(code) {
				return
			}
		}
	})
	c.violations = append(c.violations, fmt.Sprintf("%s with keys still down: %v", action, keys))
}

// pointerInside reports whether window coordinates fall in the input region:
// the canvas's submitted region, or an ordinary surface's whole rectangle.
func (c *virtualCompositor) pointerInside(x, y float32) bool {
	if c.concealed {
		return false
	}
	onSurface := x >= 0 && y >= 0 && x < float32(c.screen.width) && y < float32(c.screen.height)
	if c.screen.options.Surface == SurfaceCanvas {
		return onSurface && c.frame.Input.Contains(x, y)
	}
	return onSurface
}

// reachesSurface reports whether a pointer record goes to the surface: it
// is in the input region, a button pressed there is held, or the surface
// takes the pointer everywhere.
func (c *virtualCompositor) reachesSurface(record Record) bool {
	return c.pointerInside(record.X, record.Y) || len(c.held) > 0 || c.routesPointerEverywhere()
}

// routesPointerEverywhere reports the layer-shell rule that an exclusive
// surface receives the pointer wherever it is.
func (c *virtualCompositor) routesPointerEverywhere() bool {
	return c.exclusive && c.screen.options.Surface != SurfaceWindow
}

// Now is the virtual clock.
func (v *Virtual) Now() time.Time { return v.now }

// Clock is the application clock the screen drives, or nil without one.
func (v *Virtual) Clock() *clock.Manual { return v.virtual.Clock }

// Interactive lists the ids the last frame registered as interactive.
func (v *Virtual) Interactive() []string { return v.session.input.Interactive() }

// Actions returns every scripted or replayed input so far, timed on the
// virtual clock, ready for Replay on a fresh screen.
func (v *Virtual) Actions() []Record { return slices.Clone(v.actions) }

// Frames counts the frames drawn so far.
func (v *Virtual) Frames() int { return v.frames }

// Animating reports whether the last frame asked for another.
func (v *Virtual) Animating() bool { return v.session.animate }

// Dismissing reports that a quit is waiting for held keys to come up.
func (v *Virtual) Dismissing() bool { return v.session.dismissing && !v.done }

// Done reports that the session has torn down.
func (v *Virtual) Done() bool { return v.done }

// Concealed reports that the surface stopped taking pointer input for its dismissal.
func (v *Virtual) Concealed() bool { return v.compositor.concealed }

// Canvas returns the application's last request in layout units.
func (v *Virtual) Canvas() CanvasRequest { return cloneCanvas(v.session.canvas) }

// CanvasFrame returns the metadata submitted with the latest buffer.
func (v *Virtual) CanvasFrame() CanvasFrame { return v.compositor.frame.Clone() }

// CanvasRequests counts the frames staged on the compositor model.
func (v *Virtual) CanvasRequests() int { return v.compositor.requests }

// Texts returns the text drawn in the latest frame, in draw order.
func (v *Virtual) Texts() []string {
	texts := make([]string, len(v.texts))
	for index, drawn := range v.texts {
		texts[index] = drawn.Text
	}
	return texts
}

// DrawnTexts returns the text drawn in the latest frame with where it was
// drawn, in draw order: each line of a wrapped text is its own.
func (v *Virtual) DrawnTexts() []DrawnText { return slices.Clone(v.texts) }

// recordTexts keeps the frame's text for Texts.
func (v *Virtual) recordTexts(commands claygo.RenderCommandArray) {
	v.texts = v.texts[:0]
	for _, command := range commands.Commands {
		if command.CommandType == claygo.RenderCommandTypeText {
			v.texts = append(v.texts, DrawnText{Text: command.RenderData.Text.StringContents.Text, Box: command.BoundingBox})
		}
	}
}

// Cursor is the cursor the application shows over the window.
func (v *Virtual) Cursor() input.Cursor { return v.cursor }

// Title is the window's title.
func (v *Virtual) Title() string { return v.title }

// FolderPicks lists the start folders of the folder pickers the
// application opened and AnswerFolderPick has not closed, oldest first.
func (v *Virtual) FolderPicks() []string {
	starts := make([]string, len(v.picks))
	for index, pick := range v.picks {
		starts[index] = pick.start
	}
	return starts
}

// AnswerFolderPick closes the oldest open folder picker as the person
// would: with the folder chosen, "" for a cancel, or the error the system
// gave. The application hears of it before the next frame's layout. It
// reports false when no picker is open.
func (v *Virtual) AnswerFolderPick(path string, err error) bool {
	if len(v.picks) == 0 {
		return false
	}
	pick := v.picks[0]
	v.picks = v.picks[1:]
	pick.answer(path, err)
	return true
}

// OutputSize is the compositor output in layout units.
func (v *Virtual) OutputSize() (width, height float32) {
	return float32(v.compositor.outputWidth()) / v.scale, float32(v.compositor.outputHeight()) / v.scale
}

// Focused reports whether the compositor model gives the surface keyboard focus.
func (v *Virtual) Focused() bool { return v.compositor.focused }

// Violations lists the times the surface gave up keyboard focus with its
// keys still down.
func (v *Virtual) Violations() []string { return slices.Clone(v.compositor.violations) }

// Input exposes the session's input state for assertions.
func (v *Virtual) Input() *input.State { return v.session.input }

// Clay exposes the layout context for element queries.
func (v *Virtual) Clay() *claygo.Context { return v.session.clay }

// Hovered reports whether the pointer rests on the interactive element id.
func (v *Virtual) Hovered(id string) bool { return v.session.input.Hovered(id) }

// Size is the surface size in pixels.
func (v *Virtual) Size() (width, height int) { return int(v.width), int(v.height) }

// LayoutSize is the surface size in layout units, the space MoveTo, Click,
// and Bounds work in.
func (v *Virtual) LayoutSize() (width, height float32) {
	return max(float32(int32(float32(v.width)/v.scale)), 1), max(float32(int32(float32(v.height)/v.scale)), 1)
}

// Bounds returns the layout box of id from the last frame.
func (v *Virtual) Bounds(id string) (claygo.BoundingBox, error) {
	data := v.session.clay.GetElementData(claygo.GetElementID(id))
	if !data.Found || data.BoundingBox.Width <= 0 || data.BoundingBox.Height <= 0 {
		return claygo.BoundingBox{}, fmt.Errorf("element %q has no bounds", id)
	}
	return data.BoundingBox, nil
}

// Pixels copies the surface as tightly packed RGBA rows.
func (v *Virtual) Pixels() []byte {
	width, height := int(v.width), int(v.height)
	source := v.surface.Pixels()
	pitch := int(v.surface.Pitch)
	pixels := make([]byte, width*height*4)
	for row := range height {
		copy(pixels[row*width*4:(row+1)*width*4], source[row*pitch:row*pitch+width*4])
	}
	return pixels
}

// WritePNG saves the surface for inspection.
func (v *Virtual) WritePNG(path string) error {
	width, height := v.Size()
	encoded := image.NewNRGBA(image.Rect(0, 0, width, height))
	copy(encoded.Pix, v.Pixels())
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	err = png.Encode(file, encoded)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err
}

// script logs an input for Actions and delivers it. A button that reaches
// the surface is given SDL's click count first, so Actions replays it as
// counted.
func (v *Virtual) script(record Record) {
	record.At = v.now.Sub(v.virtual.Start)
	if record.Kind == RecordButton && v.compositor.reachesSurface(record) {
		record.Clicks = v.clicks.count(record, v.now)
	}
	v.actions = append(v.actions, record)
	v.deliverRecord(record)
}

// Focus gives the surface keyboard focus, as the compositor does on map.
func (v *Virtual) Focus() { v.script(Record{Kind: RecordFocus, Down: true}) }

// Blur takes keyboard focus away; the compositor hands any pressed keys on.
func (v *Virtual) Blur() { v.script(Record{Kind: RecordFocus}) }

func (v *Virtual) pointerScaleX() float32 { return v.session.coordinateScaleX }
func (v *Virtual) pointerScaleY() float32 { return v.session.coordinateScaleY }

// MoveTo moves the pointer to layout coordinates.
func (v *Virtual) MoveTo(x, y float32) {
	v.script(Record{Kind: RecordMotion, X: x * v.pointerScaleX(), Y: y * v.pointerScaleY()})
}

// MoveToElement moves the pointer to fractional coordinates within id.
func (v *Virtual) MoveToElement(id string, xRatio, yRatio float32) error {
	box, err := v.Bounds(id)
	if err != nil {
		return err
	}
	v.MoveTo(box.X+box.Width*xRatio, box.Y+box.Height*yRatio)
	return nil
}

// Leave moves the pointer out of the window.
func (v *Virtual) Leave() { v.script(Record{Kind: RecordLeave}) }

// ButtonDown presses a mouse button at layout coordinates. Presses in quick
// succession on the same spot count as a double or triple click, as SDL
// counts them: within doubleClickTime of the last press on the virtual
// clock and doubleClickRadius of where it was.
func (v *Virtual) ButtonDown(button uint8, x, y float32) {
	v.script(Record{Kind: RecordButton, Down: true, Button: button, X: x * v.pointerScaleX(), Y: y * v.pointerScaleY()})
}

// ButtonUp releases a mouse button at layout coordinates.
func (v *Virtual) ButtonUp(button uint8, x, y float32) {
	v.script(Record{Kind: RecordButton, Button: button, X: x * v.pointerScaleX(), Y: y * v.pointerScaleY()})
}

// Click presses and releases the left button at layout coordinates.
func (v *Virtual) Click(x, y float32) {
	v.ButtonDown(uint8(sdl.BUTTON_LEFT), x, y)
	v.ButtonUp(uint8(sdl.BUTTON_LEFT), x, y)
}

// ClickElement presses and releases button at fractional coordinates within id.
func (v *Virtual) ClickElement(id string, button uint8, xRatio, yRatio float32) error {
	box, err := v.Bounds(id)
	if err != nil {
		return err
	}
	x, y := box.X+box.Width*xRatio, box.Y+box.Height*yRatio
	v.ButtonDown(button, x, y)
	v.ButtonUp(button, x, y)
	return nil
}

// Wheel scrolls by dx and dy with the pointer at layout coordinates.
func (v *Virtual) Wheel(dx, dy, x, y float32) {
	v.script(Record{Kind: RecordWheel, WheelX: dx, WheelY: dy, X: x * v.pointerScaleX(), Y: y * v.pointerScaleY()})
}

// KeyDown presses key with the modifiers held.
func (v *Virtual) KeyDown(key sdl.Keycode, mod sdl.Keymod) {
	v.script(Record{Kind: RecordKey, Down: true, Scancode: scancodeFor(key), Key: key, Mod: mod})
}

// KeyUp releases key.
func (v *Virtual) KeyUp(key sdl.Keycode, mod sdl.Keymod) {
	v.script(Record{Kind: RecordKey, Scancode: scancodeFor(key), Key: key, Mod: mod})
}

// Tap presses and releases key.
func (v *Virtual) Tap(key sdl.Keycode, mod sdl.Keymod) {
	v.KeyDown(key, mod)
	v.KeyUp(key, mod)
}

// Type commits text as the input method would.
func (v *Virtual) Type(text string) { v.script(Record{Kind: RecordText, Text: text}) }

// scancodeFor maps a keycode to SDL's physical code the way SDL's default US
// keymap does: letters, digits, and printable punctuation by their unshifted
// key, named keys by their scancode bit.
func scancodeFor(key sdl.Keycode) sdl.Scancode {
	if key&sdl.K_SCANCODE_MASK != 0 {
		return sdl.Scancode(key &^ sdl.K_SCANCODE_MASK)
	}
	switch {
	case key >= 'a' && key <= 'z':
		return sdl.SCANCODE_A + sdl.Scancode(key-'a')
	case key >= 'A' && key <= 'Z':
		return sdl.SCANCODE_A + sdl.Scancode(key-'A')
	case key >= '1' && key <= '9':
		return sdl.SCANCODE_1 + sdl.Scancode(key-'1')
	}
	if code, ok := punctuationScancodes[key]; ok {
		return code
	}
	return sdl.SCANCODE_UNKNOWN
}

// punctuationScancodes covers the rest of a US keyboard's printable keys,
// shifted symbols included, plus the unmasked control keycodes.
var punctuationScancodes = map[sdl.Keycode]sdl.Scancode{
	'0': sdl.SCANCODE_0, ')': sdl.SCANCODE_0,
	'!': sdl.SCANCODE_1, '@': sdl.SCANCODE_2, '#': sdl.SCANCODE_3, '$': sdl.SCANCODE_4, '%': sdl.SCANCODE_5,
	'^': sdl.SCANCODE_6, '&': sdl.SCANCODE_7, '*': sdl.SCANCODE_8, '(': sdl.SCANCODE_9,
	'-': sdl.SCANCODE_MINUS, '_': sdl.SCANCODE_MINUS,
	'=': sdl.SCANCODE_EQUALS, '+': sdl.SCANCODE_EQUALS,
	'[': sdl.SCANCODE_LEFTBRACKET, '{': sdl.SCANCODE_LEFTBRACKET,
	']': sdl.SCANCODE_RIGHTBRACKET, '}': sdl.SCANCODE_RIGHTBRACKET,
	'\\': sdl.SCANCODE_BACKSLASH, '|': sdl.SCANCODE_BACKSLASH,
	';': sdl.SCANCODE_SEMICOLON, ':': sdl.SCANCODE_SEMICOLON,
	'\'': sdl.SCANCODE_APOSTROPHE, '"': sdl.SCANCODE_APOSTROPHE,
	'`': sdl.SCANCODE_GRAVE, '~': sdl.SCANCODE_GRAVE,
	',': sdl.SCANCODE_COMMA, '<': sdl.SCANCODE_COMMA,
	'.': sdl.SCANCODE_PERIOD, '>': sdl.SCANCODE_PERIOD,
	'/': sdl.SCANCODE_SLASH, '?': sdl.SCANCODE_SLASH,
	sdl.K_SPACE: sdl.SCANCODE_SPACE, sdl.K_RETURN: sdl.SCANCODE_RETURN, sdl.K_ESCAPE: sdl.SCANCODE_ESCAPE,
	sdl.K_BACKSPACE: sdl.SCANCODE_BACKSPACE, sdl.K_TAB: sdl.SCANCODE_TAB, sdl.K_DELETE: sdl.SCANCODE_DELETE,
}

// Replay schedules a recording relative to now; Advance delivers it.
func (v *Virtual) Replay(records []Record) {
	v.pending = slices.SortedStableFunc(slices.Values(records), func(a, b Record) int {
		return cmp.Compare(a.At, b.At)
	})
	v.replayStart = v.now
}

// deliverDue delivers the replayed records whose time has come.
func (v *Virtual) deliverDue() {
	elapsed := v.now.Sub(v.replayStart)
	for len(v.pending) > 0 && v.pending[0].At <= elapsed {
		record := v.pending[0]
		v.pending = v.pending[1:]
		v.script(record)
	}
}

// deliverRecord updates the compositor model and hands the event to the
// session. Coordinates are window units.
func (v *Virtual) deliverRecord(record Record) {
	c := v.compositor
	switch record.Kind {
	case RecordMotion, RecordButton, RecordWheel:
		if !c.reachesSurface(record) {
			// Another window is under the pointer: the surface sees the
			// pointer leave, and a click there takes keyboard focus away.
			if c.inside {
				c.inside = false
				event, _ := Record{Kind: RecordLeave}.event()
				v.deliver(event)
			}
			if record.Kind == RecordButton && record.Down {
				c.setFocus(false)
			}
			return
		}
		c.inside = true
		if record.Kind == RecordButton {
			if record.Down {
				if c.held == nil {
					c.held = make(map[uint8]struct{})
				}
				c.held[record.Button] = struct{}{}
			} else {
				delete(c.held, record.Button)
			}
		}
		if !c.reachesSurface(record) {
			// The grab ends with the release outside: the release goes to
			// the surface, then the pointer leaves it.
			event, keep := record.event()
			v.deliver(event)
			goruntime.KeepAlive(keep)
			c.inside = false
			leave, _ := Record{Kind: RecordLeave}.event()
			v.deliver(leave)
			return
		}
	case RecordLeave:
		c.inside = false
		clear(c.held)
	case RecordFocus:
		switch {
		case record.Down && (!c.focused || record.Keys != nil):
			// A keyed record while focused is a recording's own entry,
			// arriving after the screen focused the surface on creation.
			c.focusArrived(record)
		case !record.Down && c.focused:
			if c.grab {
				c.grab = false
				c.canceled = true
			}
			c.focused = false
			c.pressed, c.inherited, c.enter = nil, nil, nil
		default:
			return
		}
	case RecordKey:
		if record.Down && !record.Repeat {
			if c.down == nil {
				c.down = make(map[sdl.Scancode]struct{})
			}
			c.down[record.Scancode] = struct{}{}
		} else if !record.Down {
			delete(c.down, record.Scancode)
			delete(c.pressed, record.Scancode)
			delete(c.inherited, record.Scancode)
		}
		if !c.focused {
			// The compositor sends keys to the focused surface only.
			return
		}
		if _, inherited := c.inherited[record.Scancode]; record.Down && !record.Repeat && !inherited {
			if c.pressed == nil {
				c.pressed = make(map[sdl.Scancode]struct{})
			}
			c.pressed[record.Scancode] = struct{}{}
		}
	}
	event, keep := record.event()
	v.deliver(event)
	goruntime.KeepAlive(keep)
	if record.Kind == RecordFocus && record.Down && record.Keys == nil {
		// SDL turns the compositor's enter list into presses. A recording
		// already holds those presses; a scripted focus gets them here.
		for _, code := range c.enter {
			v.deliverRecord(Record{Kind: RecordKey, Down: true, Scancode: code, Key: sdl.Keycode(code) | sdl.K_SCANCODE_MASK})
		}
	}
}

// deliver hands an event to the session and asks it what follows, as Run
// does after each batch of events; only a stop is acted on here, since a
// frame is the next pass's business, and an error is kept for that pass.
func (v *Virtual) deliver(event *sdl.Event) {
	if v.done {
		return
	}
	if v.session.handle(event, v.now) {
		v.teardown()
		return
	}
	action, _, err := v.session.step(v.now, false)
	if err != nil {
		v.failed = errors.Join(v.failed, err)
		return
	}
	if action == loopStop {
		v.teardown()
	}
}

func (v *Virtual) teardown() {
	if v.done {
		return
	}
	v.compositor.check("the surface went away")
	v.done = true
}

// Frame is one pass of the event loop at the current time that draws
// whatever the pacing says: timers due now fire first and the frame serves
// the wakes they raise. A concealed surface draws nothing more: the pass
// only lets its hold end the session, as Run's wait would.
func (v *Virtual) Frame() error {
	if v.done {
		return errors.New("the session has ended")
	}
	v.followClock()
	v.setNow(v.now)
	return v.pass(true)
}

// pass serves one pass of the event loop at the current time: a wake makes
// the session dirty, and the session says whether to draw, wait, or stop.
func (v *Virtual) pass(force bool) error {
	if v.failed != nil {
		err := v.failed
		v.failed = nil
		return err
	}
	if v.done {
		return nil
	}
	if v.takeWakes() {
		v.session.dirty = true
	}
	action, _, err := v.session.step(v.now, force)
	if err != nil {
		return err
	}
	switch action {
	case loopStop:
		v.teardown()
	case loopDraw:
		if err := v.session.draw(v.now); err != nil {
			return err
		}
		v.scale = v.session.currentScale
		v.frames++
		if v.session.ended {
			v.teardown()
		}
	}
	return nil
}

// Advance moves the clock forward by d in frame intervals. Each step
// delivers due replay records, drives a pending grab release or dismissal,
// and draws when input changed visible state or the application asked for a
// frame, as Run would.
func (v *Virtual) Advance(d time.Duration) error {
	v.followClock()
	end := v.now.Add(d)
	for v.now.Before(end) {
		v.setNow(v.now.Add(min(v.session.interval, end.Sub(v.now))))
		v.deliverDue()
		if err := v.pass(false); err != nil {
			return err
		}
	}
	return nil
}

// Settle draws a frame, then keeps advancing one interval and drawing while
// the application asks for more frames or a frame left the screen dirty,
// failing after settleFrameLimit frames so a permanent animation cannot
// pass. State changed directly on the application, without input, is picked
// up by the first frame.
func (v *Virtual) Settle() error {
	for count := 0; count < settleFrameLimit; count++ {
		if err := v.Frame(); err != nil {
			return err
		}
		if v.takeWakes() {
			v.session.dirty = true
		}
		if v.done || (!v.session.animate && !v.session.dirty) {
			return nil
		}
		v.setNow(v.now.Add(v.session.interval))
		v.deliverDue()
	}
	return fmt.Errorf("the application never stopped animating within %d frames", settleFrameLimit)
}

// WaitImages presents decoded file-backed images before a capture. Settle only
// advances the virtual clock; image decoders are workers on real time. Waiting
// on their wake notifications avoids sleeps and placeholder-dependent PNGs.
func (v *Virtual) WaitImages(ctx context.Context) error {
	if err := v.Frame(); err != nil {
		return err
	}
	for v.renderer.ImagesPending() {
		if err := v.WaitWake(ctx); err != nil {
			return err
		}
		if err := v.Frame(); err != nil {
			return err
		}
	}
	return v.Settle()
}

// SDL's defaults for telling a double click from two clicks, where the
// system does not say: the most time between the presses, and the farthest
// apart they may be in window units.
const (
	doubleClickTime   = 500 * time.Millisecond
	doubleClickRadius = 32
)

// clickCounter counts presses in quick succession on one spot, per button,
// as SDL does for the clicks it reports with a button event.
type clickCounter map[uint8]*buttonClicks

// buttonClicks is one button's last press and its count.
type buttonClicks struct {
	at     time.Time
	x, y   float32
	clicks uint8
}

// count returns the click count for a button record at now. A press
// continues its button's count when it comes soon enough and close enough
// to the last, and a release reports its press's count. A record that
// carries a count, from a recording, keeps it and sets the button's.
func (c *clickCounter) count(record Record, now time.Time) uint8 {
	if *c == nil {
		*c = make(clickCounter)
	}
	last := (*c)[record.Button]
	if last == nil {
		last = &buttonClicks{}
		(*c)[record.Button] = last
	}
	if !record.Down {
		if record.Clicks != 0 {
			return record.Clicks
		}
		return max(last.clicks, 1)
	}
	switch {
	case record.Clicks != 0:
		last.clicks = record.Clicks
	case last.clicks > 0 && last.clicks < 255 && now.Sub(last.at) <= doubleClickTime &&
		abs32(record.X-last.x) <= doubleClickRadius && abs32(record.Y-last.y) <= doubleClickRadius:
		last.clicks++
	default:
		last.clicks = 1
	}
	last.at, last.x, last.y = now, record.X, record.Y
	return last.clicks
}

func abs32(value float32) float32 {
	if value < 0 {
		return -value
	}
	return value
}
