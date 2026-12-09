package runtime

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
)

func TestClayErrorRecorderReturnsTheFirstErrorOnce(t *testing.T) {
	recorder := clayErrorRecorder{}
	recorder.record(claygo.ErrorData{Type: claygo.ErrorTypeElementsCapacityExceeded, Text: "elements full"})
	recorder.record(claygo.ErrorData{Type: claygo.ErrorTypeTextMeasurementCapacityExceeded, Text: "words full"})
	err := recorder.take()
	if err == nil || !strings.Contains(err.Error(), "elements full") || strings.Contains(err.Error(), "words full") {
		t.Fatalf("recorded error = %v", err)
	}
	if err := recorder.take(); err != nil {
		t.Fatalf("error was returned more than once: %v", err)
	}
}

func TestShutdownWatcherStopWaitsForInFlightWake(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	started := make(chan struct{})
	release := make(chan struct{})
	stop := watchForShutdown(ctx, func() {
		close(started)
		<-release
	})
	cancel()
	<-started
	stopped := make(chan struct{})
	go func() {
		stop()
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Fatal("watcher stop returned while wake callback was still running")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("watcher stop did not join the wake callback")
	}
}

func TestFocusLossDismissesOnlyAfterOverlayReceivedFocus(t *testing.T) {
	state := input.New(nil)
	policy := windowEventPolicy{dismissOnFocusLoss: true}
	lost := sdl.Event{Type: sdl.EVENT_WINDOW_FOCUS_LOST}
	if quit, _ := handleEvent(state, &lost, &policy, nil); quit {
		t.Fatal("pre-focus loss dismissed the window")
	}
	gained := sdl.Event{Type: sdl.EVENT_WINDOW_FOCUS_GAINED}
	if quit, dirty := handleEvent(state, &gained, &policy, nil); quit || !dirty || !policy.hadFocus {
		t.Fatalf("focus gain = quit %v dirty %v policy %#v", quit, dirty, policy)
	}
	if quit, _ := handleEvent(state, &lost, &policy, nil); !quit {
		t.Fatal("post-focus loss did not dismiss the window")
	}
}

// keyEvent builds a key event through Record so its storage is aligned.
func keyEvent(eventType sdl.EventType, code sdl.Scancode, repeat bool) *sdl.Event {
	event, _ := Record{Kind: RecordKey, Down: eventType == sdl.EVENT_KEY_DOWN, Scancode: code, Repeat: repeat}.event()
	return event
}

func TestEventsFeedTheKeyboardHold(t *testing.T) {
	state := input.New(nil)
	policy := windowEventPolicy{}
	gained := sdl.Event{Type: sdl.EVENT_WINDOW_FOCUS_GAINED}
	handleEvent(state, &gained, &policy, []sdl.Scancode{sdl.SCANCODE_LGUI})
	replayed := keyEvent(sdl.EVENT_KEY_DOWN, sdl.SCANCODE_LGUI, false)
	handleEvent(state, replayed, &policy, nil)
	if policy.hold.held() {
		t.Fatal("the modifier SDL replays on focus counts as held")
	}
	repeat := keyEvent(sdl.EVENT_KEY_DOWN, sdl.SCANCODE_ESCAPE, true)
	handleEvent(state, repeat, &policy, nil)
	if policy.hold.held() {
		t.Fatal("a repeat without a press counts as held")
	}
	press := keyEvent(sdl.EVENT_KEY_DOWN, sdl.SCANCODE_ESCAPE, false)
	if quit, _ := handleEvent(state, press, &policy, nil); quit || !policy.hold.held() {
		t.Fatalf("press: quit %v, held %v", quit, policy.hold.held())
	}
	release := keyEvent(sdl.EVENT_KEY_UP, sdl.SCANCODE_ESCAPE, false)
	handleEvent(state, release, &policy, nil)
	if policy.hold.held() {
		t.Fatal("the release did not clear the hold")
	}
	handleEvent(state, press, &policy, nil)
	lost := sdl.Event{Type: sdl.EVENT_WINDOW_FOCUS_LOST}
	handleEvent(state, &lost, &policy, nil)
	if policy.hold.held() {
		t.Fatal("focus loss did not clear the hold")
	}
}

func TestDismissingEventsQuitOnlyForTheCompositorOrASignal(t *testing.T) {
	policy := windowEventPolicy{}
	gained := sdl.Event{Type: sdl.EVENT_WINDOW_FOCUS_GAINED}
	handleDismissingEvent(&gained, &policy, nil)
	press := keyEvent(sdl.EVENT_KEY_DOWN, sdl.SCANCODE_RETURN, false)
	if handleDismissingEvent(press, &policy, nil) || !policy.hold.held() {
		t.Fatal("a key press while concealed was not tracked, or quit")
	}
	release := keyEvent(sdl.EVENT_KEY_UP, sdl.SCANCODE_RETURN, false)
	if handleDismissingEvent(release, &policy, nil) || policy.hold.held() {
		t.Fatal("a key release while concealed did not clear the hold, or quit")
	}
	lost := sdl.Event{Type: sdl.EVENT_WINDOW_FOCUS_LOST}
	if handleDismissingEvent(&lost, &policy, nil) || policy.hold.focused {
		t.Fatal("focus loss must clear the hold and leave the decision to the gate")
	}
	for _, quitType := range []sdl.EventType{sdl.EVENT_QUIT, sdl.EVENT_WINDOW_CLOSE_REQUESTED} {
		event := sdl.Event{Type: quitType}
		if !handleDismissingEvent(&event, &policy, nil) {
			t.Errorf("event %d did not end the wait", quitType)
		}
	}
}

func TestRegularWindowDoesNotDismissOnFocusLoss(t *testing.T) {
	state := input.New(nil)
	policy := windowEventPolicy{hadFocus: true}
	lost := sdl.Event{Type: sdl.EVENT_WINDOW_FOCUS_LOST}
	if quit, _ := handleEvent(state, &lost, &policy, nil); quit {
		t.Fatal("ordinary window dismissed on focus loss")
	}
}

func TestOverlayWindowRequestsTransparentFramebufferForEveryRole(t *testing.T) {
	for _, customWaylandRole := range []bool{false, true} {
		properties := windowCreationProperties(Options{Title: "overlay", Width: 720, Height: 720, Surface: SurfaceOverlay}, customWaylandRole)
		if transparent, ok := properties["SDL.window.create.transparent"].(bool); !ok || !transparent {
			t.Fatalf("custom role %v transparent property = %#v, want true", customWaylandRole, properties["SDL.window.create.transparent"])
		}
		if got := properties["SDL.window.create.wayland.surface_role_custom"]; customWaylandRole && got != true {
			t.Fatalf("custom role property = %#v, want true", got)
		} else if !customWaylandRole && got != nil {
			t.Fatalf("fallback custom role property = %#v, want absent", got)
		}
	}
}

func TestRegularWindowKeepsOpaqueResizableFramebuffer(t *testing.T) {
	properties := windowCreationProperties(Options{Title: "window", Width: 720, Height: 720, Surface: SurfaceWindow}, false)
	if _, ok := properties["SDL.window.create.transparent"]; ok {
		t.Fatal("regular window unexpectedly requested transparency")
	}
	if resizable, ok := properties["SDL.window.create.resizable"].(bool); !ok || !resizable {
		t.Fatalf("resizable property = %#v, want true", properties["SDL.window.create.resizable"])
	}
}

func TestResolveScaleClampsAndPrefersTheEnvironment(t *testing.T) {
	t.Setenv("CLAYGO_UI_UI_SCALE", "")
	if got := resolveScale(1.4); got != 1.4 {
		t.Fatalf("resolveScale(1.4) = %v, want the application default", got)
	}
	if got := resolveScale(0); got != 1 {
		t.Fatalf("resolveScale(0) = %v, want 1", got)
	}

	t.Setenv("CLAYGO_UI_UI_SCALE", " 2.5 ")
	if got := resolveScale(1.4); got != 2.5 {
		t.Fatalf("resolveScale with an override = %v, want 2.5", got)
	}

	t.Setenv("CLAYGO_UI_UI_SCALE", "0.01")
	if got := resolveScale(1.4); got != minimumUIScale {
		t.Fatalf("resolveScale clamped low = %v, want %v", got, minimumUIScale)
	}
	t.Setenv("CLAYGO_UI_UI_SCALE", "99")
	if got := resolveScale(1.4); got != maximumUIScale {
		t.Fatalf("resolveScale clamped high = %v, want %v", got, maximumUIScale)
	}
	t.Setenv("CLAYGO_UI_UI_SCALE", "not-a-number")
	if got := resolveScale(1.4); got != 1.4 {
		t.Fatalf("resolveScale with junk = %v, want the application default", got)
	}

	for _, raw := range []string{"NaN", "nan", "Inf", "+Inf", "-Inf"} {
		t.Setenv("CLAYGO_UI_UI_SCALE", raw)
		got := resolveScale(1.4)
		if got != 1.4 {
			t.Errorf("resolveScale with %q = %v, want the application default", raw, got)
		}
		if math.IsNaN(float64(got)) || math.IsInf(float64(got), 0) {
			t.Errorf("resolveScale with %q returned a non-finite scale", raw)
		}
	}
}

func TestWindowSizeScalesTheWindowNotTheLayout(t *testing.T) {
	const layout = 491
	for _, scale := range []float32{1, 1.2, 1.4, 2, 4} {
		window := windowSize(layout, scale)
		if roundTrip := int(float32(window) / scale); roundTrip < layout {
			t.Errorf("scale %v: window %d floors back to %d layout units, want at least %d",
				scale, window, roundTrip, layout)
		}
		if float32(window) < float32(layout)*scale {
			t.Errorf("scale %v: window %d is smaller than the scaled layout", scale, window)
		}
	}
	if got := windowSize(0, 1.2); got < 1 {
		t.Fatalf("windowSize(0) = %d, want a usable window", got)
	}
}

func TestEnvironmentEnabled(t *testing.T) {
	for _, value := range []string{"", "0", "false", "NO", " off "} {
		t.Setenv("CLAYGO_UI_TEST_SWITCH", value)
		if environmentEnabled("CLAYGO_UI_TEST_SWITCH") {
			t.Fatalf("environmentEnabled(%q) = true", value)
		}
	}
	for _, value := range []string{"1", "true", "yes", "debug"} {
		t.Setenv("CLAYGO_UI_TEST_SWITCH", value)
		if !environmentEnabled("CLAYGO_UI_TEST_SWITCH") {
			t.Fatalf("environmentEnabled(%q) = false", value)
		}
	}
}

func TestWindowMarginKeepsFlushStripsFlush(t *testing.T) {
	if got := windowMargin(0, 1.5); got != 0 {
		t.Errorf("windowMargin(0) = %d, want 0", got)
	}
	if got := windowMargin(10, 1.5); got != 15 {
		t.Errorf("windowMargin(10, 1.5) = %d, want 15", got)
	}
	if got := windowMargin(-3, 2); got != 0 {
		t.Errorf("windowMargin(-3) = %d, want 0", got)
	}
}

func TestFramePacerReadsTheDisplayInterval(t *testing.T) {
	if frameIntervalFor(0) != DefaultFrameInterval || frameIntervalFor(5000) != DefaultFrameInterval {
		t.Fatal("implausible refresh rates must fall back")
	}
	if got := frameIntervalFor(144); got < 6900*time.Microsecond || got > 6950*time.Microsecond {
		t.Fatalf("144 Hz interval = %v", got)
	}
	pacer := newFramePacer(nil)
	if got := pacer.interval(time.Now()); got != DefaultFrameInterval {
		t.Fatalf("interval without a window = %v, want the default", got)
	}
}

// step paces animation to the frame interval, draws a dirty frame at once,
// and waits without bound when nothing is due.
func TestSessionStepPacesAnimationAndDrawsDirtyFrames(t *testing.T) {
	start := time.Date(2026, time.September, 1, 9, 41, 0, 0, time.UTC)
	s := &session{interval: time.Second / 60, previousFrame: start, animate: true, errors: &clayErrorRecorder{}}
	action, wait, err := s.step(start.Add(2*time.Millisecond), false)
	if err != nil || action != loopWait || wait < 14*time.Millisecond || wait > 15*time.Millisecond {
		t.Fatalf("2 ms into an animated frame: action %d wait %v err %v, want a wait for the rest of the frame", action, wait, err)
	}
	if action, _, _ := s.step(start.Add(20*time.Millisecond), false); action != loopDraw {
		t.Fatalf("after the frame interval: action %d, want a draw", action)
	}
	if action, _, _ := s.step(start.Add(2*time.Millisecond), true); action != loopDraw {
		t.Fatalf("a forced pass inside the interval: action %d, want a draw", action)
	}
	s.animate, s.dirty = false, true
	if action, _, _ := s.step(start.Add(2*time.Millisecond), false); action != loopDraw {
		t.Fatalf("a dirty frame without animation: action %d, want a draw at once", action)
	}
	s.dirty = false
	if action, wait, _ := s.step(start.Add(2*time.Millisecond), false); action != loopWait || wait != 0 {
		t.Fatalf("nothing due: action %d wait %v, want an unbounded wait", action, wait)
	}
	// A dismissal waits for the held key and stops on its release.
	s.policy.hold.focusGained(nil)
	s.policy.hold.keyDown(sdl.SCANCODE_ESCAPE)
	s.dismissGate.arm(start)
	s.dismissing = true
	if action, wait, _ := s.step(start.Add(2*time.Millisecond), false); action != loopWait || wait <= 0 {
		t.Fatalf("dismissing with a key held: action %d wait %v, want a bounded wait", action, wait)
	}
	s.policy.hold.keyUp(sdl.SCANCODE_ESCAPE)
	if action, _, _ := s.step(start.Add(3*time.Millisecond), false); action != loopStop {
		t.Fatalf("dismissing after the release: action %d, want a stop", action)
	}
	s.dismissing = false
	s.ended = true
	if action, _, _ := s.step(start, false); action != loopStop {
		t.Fatalf("an ended session: action %d, want a stop", action)
	}
}

func TestFrameRequestsOneMoreFrameOnly(t *testing.T) {
	frame := Frame{}
	if frame.Animating() {
		t.Fatal("fresh frame is animating")
	}
	frame.RequestFrame()
	if !frame.Animating() {
		t.Fatal("request ignored")
	}
}
