package runtime

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/clock"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/internal/sdltest"
	"github.com/befabri/claygo-ui/uibench"
)

// scriptedApp is a minimal application whose frame handler tests supply.
type scriptedApp struct {
	layout func(*Frame)
}

func (a *scriptedApp) Layout(frame *Frame) { a.layout(frame) }

// headlessErr is why SDL could not start for this test binary, if it could not.
var headlessErr error

// TestMain starts SDL once: loading and unloading it per test crashes SDL.
func TestMain(m *testing.M) {
	stop, err := StartHeadless()
	headlessErr = err
	code := m.Run()
	if stop != nil {
		stop()
	}
	os.Exit(code)
}

// requireHeadless skips, or fails as sdltest decides, when SDL or the pinned
// fonts are unavailable.
func requireHeadless(t *testing.T) {
	t.Helper()
	if headlessErr != nil {
		sdltest.Unavailable(t, "headless SDL", headlessErr)
	}
	uibench.RequirePinnedFonts(t)
	uibench.SetFontEnvironment(t.Setenv)
}

func newTestScreen(t *testing.T, options Options, app Application, virtual VirtualOptions) *Virtual {
	t.Helper()
	v, err := NewVirtual(options, app, virtual)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(v.Close)
	return v
}

// quitOnCancel quits when Escape is pressed and paints a box it registers as interactive.
func quitOnCancel(quitButton bool) *scriptedApp {
	return &scriptedApp{layout: func(frame *Frame) {
		for _, event := range frame.Input.Events() {
			if action, ok := input.TextEditingKeymap.Resolve(event); ok && action.Action == input.ActionCancel {
				frame.Quit()
			}
		}
		if quitButton && frame.Input.Clicked("box") {
			frame.Quit()
		}
		frame.Input.Register("box")
		frame.Clay.OpenElementWithID(claygo.GetElementID("box"))
		frame.Clay.ConfigureOpenElement(claygo.Decl{
			Layout:          claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(40), Height: claygo.SizingFixed(30)}},
			BackgroundColor: claygo.RGBA(200, 30, 30, 255),
		})
		frame.Clay.CloseElement()
	}}
}

func TestVirtualQuitOnAKeyWaitsForItsRelease(t *testing.T) {
	requireHeadless(t)
	var warnings bytes.Buffer
	v := newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay}, quitOnCancel(false), VirtualOptions{Warnings: &warnings})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if !v.Focused() {
		t.Fatal("an overlay must be focused as it appears")
	}
	v.KeyDown(sdl.K_ESCAPE, sdl.KMOD_NONE)
	if err := v.Advance(v.session.interval); err != nil {
		t.Fatal(err)
	}
	if !v.Dismissing() || v.Done() || !v.Concealed() {
		t.Fatalf("after Escape: dismissing %v done %v concealed %v", v.Dismissing(), v.Done(), v.Concealed())
	}
	if err := v.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if v.Done() {
		t.Fatal("the session went away while Escape was still down")
	}
	v.KeyUp(sdl.K_ESCAPE, sdl.KMOD_NONE)
	if err := v.Advance(v.session.interval); err != nil {
		t.Fatal(err)
	}
	if !v.Done() {
		t.Fatal("the release did not end the session")
	}
	if violations := v.Violations(); len(violations) != 0 || warnings.Len() != 0 {
		t.Fatalf("violations %v warnings %q", violations, warnings.String())
	}
	if err := v.Frame(); err == nil {
		t.Fatal("a frame after the session ended must fail")
	}
}

func TestVirtualQuitWithoutKeysEndsAtOnce(t *testing.T) {
	requireHeadless(t)
	v := newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay}, quitOnCancel(true), VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := v.ClickElement("box", uint8(sdl.BUTTON_LEFT), 0.5, 0.5); err != nil {
		t.Fatal(err)
	}
	if err := v.Advance(v.session.interval); err != nil {
		t.Fatal(err)
	}
	if !v.Done() || v.Concealed() {
		t.Fatalf("mouse dismissal: done %v concealed %v", v.Done(), v.Concealed())
	}
	if violations := v.Violations(); len(violations) != 0 {
		t.Fatal(violations)
	}
}

func TestVirtualFailSafeIsAViolation(t *testing.T) {
	requireHeadless(t)
	var warnings bytes.Buffer
	v := newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay}, quitOnCancel(false), VirtualOptions{Warnings: &warnings})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	v.KeyDown(sdl.K_ESCAPE, sdl.KMOD_NONE)
	if err := v.Advance(keyboardHoldFailSafe + v.session.interval); err != nil {
		t.Fatal(err)
	}
	if !v.Done() {
		t.Fatal("the fail-safe did not end the session")
	}
	if !strings.Contains(warnings.String(), "keys still down") {
		t.Fatalf("warnings = %q", warnings.String())
	}
	if violations := v.Violations(); len(violations) != 1 || !strings.Contains(violations[0], "went away with keys still down") {
		t.Fatalf("violations = %v", violations)
	}
}

func TestVirtualFocusLossEndsADismissal(t *testing.T) {
	requireHeadless(t)
	v := newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay, DismissOnFocusLoss: true}, quitOnCancel(false), VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	v.KeyDown(sdl.K_ESCAPE, sdl.KMOD_NONE)
	if err := v.Advance(v.session.interval); err != nil {
		t.Fatal(err)
	}
	v.Blur()
	if !v.Done() {
		t.Fatal("focus loss must end the wait: the compositor has handed the keys on")
	}
	if violations := v.Violations(); len(violations) != 0 {
		t.Fatal(violations)
	}
}

func TestVirtualInheritedModifierDoesNotBlockTheExit(t *testing.T) {
	requireHeadless(t)
	v := newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay}, quitOnCancel(true), VirtualOptions{})
	// A modifier down before the surface appeared is replayed as a press when
	// focus arrives, as SDL does, and the hold files it as inherited: the
	// runtime never waits for it, and the compositor model does not count it.
	v.Blur()
	v.KeyDown(sdl.K_LGUI, sdl.KMOD_GUI)
	v.Focus()
	if _, inherited := v.session.policy.hold.inherited[sdl.SCANCODE_LGUI]; !inherited || v.session.policy.hold.held() {
		t.Fatalf("hold after focus: inherited %v held %v", inherited, v.session.policy.hold.held())
	}
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := v.ClickElement("box", uint8(sdl.BUTTON_LEFT), 0.5, 0.5); err != nil {
		t.Fatal(err)
	}
	if err := v.Advance(v.session.interval); err != nil {
		t.Fatal(err)
	}
	if !v.Done() || len(v.Violations()) != 0 {
		t.Fatalf("done %v violations %v", v.Done(), v.Violations())
	}
}

func TestVirtualRendersHoverAndPixels(t *testing.T) {
	requireHeadless(t)
	v := newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay}, quitOnCancel(false), VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	pixels := v.Pixels()
	if r, g, b, a := pixels[0], pixels[1], pixels[2], pixels[3]; r != 200 || g != 30 || b != 30 || a != 255 {
		t.Fatalf("box pixel = %d %d %d %d", r, g, b, a)
	}
	width, _ := v.Size()
	if corner := pixels[(width-1)*4+3]; corner != 0 {
		t.Fatalf("outside the box alpha = %d, want transparent", corner)
	}
	if err := v.MoveToElement("box", 0.5, 0.5); err != nil {
		t.Fatal(err)
	}
	if err := v.Advance(v.session.interval); err != nil {
		t.Fatal(err)
	}
	if !v.Hovered("box") {
		t.Fatal("the pointer over the box did not hover it")
	}
	v.MoveTo(110, 70)
	if err := v.Advance(v.session.interval); err != nil {
		t.Fatal(err)
	}
	if v.Hovered("box") {
		t.Fatal("the pointer away from the box still hovers it")
	}
	path := filepath.Join(t.TempDir(), "screen.png")
	if err := v.WritePNG(path); err != nil {
		t.Fatal(err)
	}
	if err := v.Settle(); err != nil {
		t.Fatal(err)
	}
}

func TestVirtualReplayDeliversRecordsOnTime(t *testing.T) {
	requireHeadless(t)
	v := newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay}, quitOnCancel(false), VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	v.Replay([]Record{
		{At: 100 * time.Millisecond, Kind: RecordKey, Down: true, Scancode: sdl.SCANCODE_ESCAPE, Key: sdl.K_ESCAPE},
		{At: 50 * time.Millisecond, Kind: RecordMotion, X: 10, Y: 10},
		{At: 250 * time.Millisecond, Kind: RecordKey, Scancode: sdl.SCANCODE_ESCAPE, Key: sdl.K_ESCAPE},
	})
	if err := v.Advance(60 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !v.Hovered("box") || v.Dismissing() {
		t.Fatalf("at 60 ms: hovered %v dismissing %v", v.Hovered("box"), v.Dismissing())
	}
	if err := v.Advance(100 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !v.Dismissing() || v.Done() {
		t.Fatalf("at 160 ms: dismissing %v done %v", v.Dismissing(), v.Done())
	}
	if err := v.Advance(120 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !v.Done() || len(v.Violations()) != 0 {
		t.Fatalf("at 280 ms: done %v violations %v", v.Done(), v.Violations())
	}
}

func TestVirtualWindowRequestResizesTheScreen(t *testing.T) {
	requireHeadless(t)
	grow := false
	app := &scriptedApp{layout: func(frame *Frame) {
		if grow {
			frame.SetWindow(WindowRequest{Width: 200, Height: 100, Scale: 1})
		}
	}}
	v := newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay}, app, VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	grow = true
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if width, height := v.Size(); width != 200 || height != 100 {
		t.Fatalf("size after the request = %dx%d", width, height)
	}
	grow = false
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if len(v.Pixels()) != 200*100*4 {
		t.Fatal("pixels do not cover the resized screen")
	}
}

// wakingApp asks for a frame from another goroutine, like a worker would.
type wakingApp struct {
	wake   func()
	frames int
}

func (a *wakingApp) SetWake(wake func()) { a.wake = wake }
func (a *wakingApp) Layout(*Frame)       { a.frames++ }

func TestVirtualWakeRequestsAFrame(t *testing.T) {
	requireHeadless(t)
	app := &wakingApp{}
	v := newTestScreen(t, Options{Width: 60, Height: 40, Surface: SurfaceOverlay}, app, VirtualOptions{})
	if app.wake == nil {
		t.Fatal("the virtual screen did not hand the application a wake callback")
	}
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := v.Advance(50 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if app.frames != 1 {
		t.Fatalf("idle frames = %d, want the one drawn explicitly", app.frames)
	}
	done := make(chan struct{})
	go func() {
		app.wake()
		close(done)
	}()
	<-done
	if err := v.Advance(v.session.interval); err != nil {
		t.Fatal(err)
	}
	if app.frames != 2 {
		t.Fatalf("frames after a wake = %d, want 2", app.frames)
	}
	v.Close()
	if app.wake != nil {
		t.Fatal("Close left the wake callback installed")
	}
}

// A frame asked for at a deadline is drawn once when it falls due, with the
// runtime idle before it and after it, which is what lets a caret blink
// without an animation running.
func TestVirtualDrawsAFrameAskedForAtADeadline(t *testing.T) {
	requireHeadless(t)
	frames := 0
	app := &scriptedApp{layout: func(frame *Frame) {
		frames++
		claygo.Box(frame.Clay, claygo.Decl{BackgroundColor: claygo.RGBA(10, 20, 30, 255)}, nil)
		if frames == 1 {
			frame.RequestFrameAfter(time.Second)
			frame.RequestFrameAfter(500 * time.Millisecond)
		}
	}}
	v := newTestScreen(t, Options{Width: 60, Height: 40, Surface: SurfaceOverlay}, app, VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := v.Advance(400 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if frames != 1 {
		t.Fatalf("frames before the deadline = %d, want 1", frames)
	}
	if err := v.Advance(200 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if frames != 2 {
		t.Fatalf("frames once the earliest deadline passed = %d, want 2", frames)
	}
	if err := v.Advance(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	if frames != 2 {
		t.Fatalf("frames after a deadline nobody renewed = %d, want 2", frames)
	}
}

func TestScancodeForCoversTheKeysTestsUse(t *testing.T) {
	for key, want := range map[sdl.Keycode]sdl.Scancode{
		sdl.K_ESCAPE: sdl.SCANCODE_ESCAPE, sdl.K_RETURN: sdl.SCANCODE_RETURN, sdl.K_A: sdl.SCANCODE_A,
		sdl.K_Z: sdl.SCANCODE_Z, sdl.K_0: sdl.SCANCODE_0, sdl.K_5: sdl.SCANCODE_5, sdl.K_SPACE: sdl.SCANCODE_SPACE,
		sdl.K_LGUI: sdl.SCANCODE_LGUI, sdl.K_LEFT: sdl.SCANCODE_LEFT, sdl.K_F1: sdl.SCANCODE_F1,
		'Q': sdl.SCANCODE_Q, '!': sdl.SCANCODE_1, '_': sdl.SCANCODE_MINUS, '{': sdl.SCANCODE_LEFTBRACKET,
		'|': sdl.SCANCODE_BACKSLASH, '"': sdl.SCANCODE_APOSTROPHE, '~': sdl.SCANCODE_GRAVE, '?': sdl.SCANCODE_SLASH,
		sdl.K_DELETE: sdl.SCANCODE_DELETE, sdl.K_TAB: sdl.SCANCODE_TAB,
	} {
		if got := scancodeFor(key); got != want {
			t.Errorf("scancodeFor(%#x) = %d, want %d", key, got, want)
		}
	}
}

func TestVirtualReplaySeedsTheHoldFromTheRecordedEnterKeys(t *testing.T) {
	requireHeadless(t)
	// A recording made while Super was held: SDL reported Super down as
	// focus arrived, then replayed it as a press, and Escape followed. The
	// hold must file Super as inherited from the record's own list, not
	// from the key events that come after it.
	v := newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay}, quitOnCancel(false), VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	v.Replay([]Record{
		{At: 0, Kind: RecordFocus, Down: true, Keys: []sdl.Scancode{sdl.SCANCODE_LGUI}},
		{At: 0, Kind: RecordKey, Down: true, Scancode: sdl.SCANCODE_LGUI, Key: sdl.K_LGUI},
		{At: 100 * time.Millisecond, Kind: RecordKey, Down: true, Scancode: sdl.SCANCODE_ESCAPE, Key: sdl.K_ESCAPE},
		{At: 200 * time.Millisecond, Kind: RecordKey, Scancode: sdl.SCANCODE_ESCAPE, Key: sdl.K_ESCAPE},
	})
	if err := v.Advance(50 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if _, inherited := v.session.policy.hold.inherited[sdl.SCANCODE_LGUI]; !inherited || v.session.policy.hold.held() {
		t.Fatalf("after the recorded entry: inherited %v held %v", inherited, v.session.policy.hold.held())
	}
	if err := v.Advance(100 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !v.Dismissing() || v.Done() {
		t.Fatalf("after the recorded Escape press: dismissing %v done %v", v.Dismissing(), v.Done())
	}
	if err := v.Advance(100 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !v.Done() {
		t.Fatal("the recorded Escape release did not end the session: Super was counted as the surface's own key")
	}
	if violations := v.Violations(); len(violations) != 0 {
		t.Fatal(violations)
	}
}

func TestVirtualFocusReplaysTheSeatModifiersAsSDLDoes(t *testing.T) {
	requireHeadless(t)
	v := newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay}, quitOnCancel(false), VirtualOptions{})
	v.Blur()
	v.KeyDown(sdl.K_LGUI, sdl.KMOD_GUI)
	v.Focus()
	presses := 0
	for _, event := range v.Input().Events() {
		if event.Kind == input.FrameEventKey && event.Key == sdl.K_LGUI {
			presses++
		}
	}
	if presses != 1 {
		t.Fatalf("Super presses delivered on focus = %d, want the one SDL synthesizes", presses)
	}
	if v.session.policy.hold.held() || len(v.compositor.pressed) != 0 {
		t.Fatal("the synthesized press counted as pressed on the surface")
	}
}

func TestVirtualCloseIsSafeBeforeTheSessionExists(t *testing.T) {
	requireHeadless(t)
	v := &Virtual{}
	v.Close()
	v.Close()
}

func TestVirtualFrameOnAConcealedSurfaceDrawsNothing(t *testing.T) {
	requireHeadless(t)
	v := newTestScreen(t, Options{Width: 120, Height: 80, Surface: SurfaceOverlay}, quitOnCancel(false), VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	v.KeyDown(sdl.K_ESCAPE, sdl.KMOD_NONE)
	if err := v.Settle(); err != nil {
		t.Fatal(err)
	}
	frames := v.Frames()
	if !v.Dismissing() {
		t.Fatal("Escape did not start a dismissal")
	}
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := v.Settle(); err != nil {
		t.Fatal(err)
	}
	if v.Frames() != frames {
		t.Fatalf("frames drawn while concealed = %d", v.Frames()-frames)
	}
	if !v.Dismissing() || v.Done() {
		t.Fatalf("a frame ended the wait: dismissing %v done %v", v.Dismissing(), v.Done())
	}
	v.setNow(v.now.Add(keyboardHoldFailSafe))
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if !v.Done() {
		t.Fatal("the fail-safe did not end the session on a frame")
	}
}

// timedApp asks for a frame when its timer fires.
type timedApp struct {
	clock  clock.Clock
	wake   func()
	fired  int
	frames int
}

func (a *timedApp) SetWake(wake func()) { a.wake = wake }
func (a *timedApp) Layout(*Frame)       { a.frames++ }
func (a *timedApp) arm(d time.Duration) {
	a.clock.AfterFunc(d, func() {
		a.fired++
		a.wake()
	})
}

func TestVirtualDrivesTheApplicationClock(t *testing.T) {
	requireHeadless(t)
	manual := clock.NewManual(time.Date(2026, time.March, 1, 8, 0, 0, 0, time.UTC))
	app := &timedApp{clock: manual}
	v := newTestScreen(t, Options{Width: 60, Height: 40, Surface: SurfaceOverlay}, app, VirtualOptions{Clock: manual})
	if !v.Now().Equal(manual.Now()) {
		t.Fatalf("screen starts at %v, clock at %v", v.Now(), manual.Now())
	}
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	app.arm(500 * time.Millisecond)
	if err := v.Advance(400 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if app.fired != 0 || app.frames != 1 {
		t.Fatalf("before the deadline: fired %d frames %d", app.fired, app.frames)
	}
	if err := v.Advance(200 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if app.fired != 1 || app.frames != 2 || !manual.Now().Equal(v.Now()) {
		t.Fatalf("after the deadline: fired %d frames %d clock %v screen %v", app.fired, app.frames, manual.Now(), v.Now())
	}
	app.arm(0)
	if err := v.Settle(); err != nil {
		t.Fatal(err)
	}
	if app.fired != 2 || app.frames != 3 {
		t.Fatalf("after Settle: fired %d frames %d", app.fired, app.frames)
	}
}

// WaitWake returns for a wake no frame has served yet and only then: once
// a frame took the request, the next wait blocks until another arrives.
func TestWaitWakeReturnsForAnUnservedWakeOnly(t *testing.T) {
	requireHeadless(t)
	app := &wakingApp{}
	v := newTestScreen(t, Options{Width: 60, Height: 40, Surface: SurfaceOverlay}, app, VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	served, cancel := context.WithCancel(t.Context())
	cancel()
	if err := v.WaitWake(served); !errors.Is(err, context.Canceled) {
		t.Fatalf("a wait with no wake pending returned %v", err)
	}
	go app.wake()
	if err := v.WaitWake(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := v.WaitWake(t.Context()); err != nil {
		t.Fatal("a wake a frame has not served yet should still be waited on without blocking")
	}
	if err := v.Settle(); err != nil {
		t.Fatal(err)
	}
	if app.frames != 2 {
		t.Fatalf("frames after the wake = %d, want the woken one", app.frames)
	}
	if err := v.WaitWake(served); !errors.Is(err, context.Canceled) {
		t.Fatalf("a wait after the frame served the wake returned %v", err)
	}
}
