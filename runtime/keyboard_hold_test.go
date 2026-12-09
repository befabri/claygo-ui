package runtime

import (
	"testing"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
)

func TestKeyboardHoldWaitsForKeysPressedOnTheSurface(t *testing.T) {
	var hold keyboardHold
	hold.keyDown(sdl.SCANCODE_ESCAPE)
	if hold.held() {
		t.Fatal("a key pressed before focus arrived counts as held")
	}
	hold.focusGained(nil)
	hold.keyDown(sdl.SCANCODE_ESCAPE)
	if !hold.held() {
		t.Fatal("a key pressed on the focused surface is not held")
	}
	hold.keyDown(sdl.SCANCODE_ESCAPE)
	hold.keyUp(sdl.SCANCODE_ESCAPE)
	if hold.held() {
		t.Fatal("the release did not clear the hold")
	}
}

func TestKeyboardHoldIgnoresKeysInheritedWithFocus(t *testing.T) {
	var hold keyboardHold
	hold.focusGained([]sdl.Scancode{sdl.SCANCODE_LGUI})
	// SDL replays modifiers from the compositor's enter list as presses.
	hold.keyDown(sdl.SCANCODE_LGUI)
	if hold.held() {
		t.Fatal("a modifier held from the launch shortcut blocks the exit")
	}
	hold.keyDown(sdl.SCANCODE_RETURN)
	if !hold.held() {
		t.Fatal("a key pressed after focus beside an inherited one is not held")
	}
	hold.keyUp(sdl.SCANCODE_LGUI)
	if !hold.held() {
		t.Fatal("releasing the inherited key cleared the hold")
	}
	hold.keyUp(sdl.SCANCODE_RETURN)
	if hold.held() {
		t.Fatal("the hold outlived its key")
	}
	hold.keyDown(sdl.SCANCODE_LGUI)
	if !hold.held() {
		t.Fatal("an inherited key pressed again after its release is not the surface's own")
	}
}

func TestKeyboardHoldClearsOnFocusLoss(t *testing.T) {
	var hold keyboardHold
	hold.focusGained(nil)
	hold.keyDown(sdl.SCANCODE_ESCAPE)
	hold.focusLost()
	if hold.held() {
		t.Fatal("focus loss did not clear the hold")
	}
	hold.keyDown(sdl.SCANCODE_A)
	if hold.held() {
		t.Fatal("a key pressed without focus counts as held")
	}
	hold.focusGained([]sdl.Scancode{sdl.SCANCODE_A})
	hold.keyDown(sdl.SCANCODE_A)
	if hold.held() {
		t.Fatal("a key down since before focus returned counts as held")
	}
}

func TestReleaseGateOpensOnReleaseFocusLossOrDeadline(t *testing.T) {
	start := time.Unix(1000, 0)
	var hold keyboardHold
	var gate releaseGate
	hold.focusGained(nil)
	hold.keyDown(sdl.SCANCODE_ESCAPE)
	if !gate.open(&hold, start) {
		t.Fatal("an unarmed gate is closed")
	}
	gate.arm(start)
	if gate.open(&hold, start) || gate.wait(&hold, start) != keyboardHoldFailSafe {
		t.Fatalf("armed gate: open %v, wait %v", gate.open(&hold, start), gate.wait(&hold, start))
	}
	later := start.Add(time.Second)
	gate.arm(later)
	if got := gate.wait(&hold, later); got != keyboardHoldFailSafe-time.Second {
		t.Fatalf("arming again moved the deadline: wait = %v", got)
	}
	hold.keyUp(sdl.SCANCODE_ESCAPE)
	if !gate.open(&hold, later) || gate.wait(&hold, later) != 0 {
		t.Fatal("the release did not open the gate")
	}
	hold.keyDown(sdl.SCANCODE_ESCAPE)
	hold.focusLost()
	if !gate.open(&hold, later) {
		t.Fatal("focus loss did not open the gate")
	}
	hold.focusGained(nil)
	hold.keyDown(sdl.SCANCODE_ESCAPE)
	if gate.open(&hold, start.Add(keyboardHoldFailSafe-time.Millisecond)) {
		t.Fatal("the gate opened before the deadline")
	}
	if !gate.open(&hold, start.Add(keyboardHoldFailSafe)) {
		t.Fatal("the fail-safe deadline did not open the gate")
	}
	gate.disarm()
	if gate.armed || !gate.open(&hold, start) {
		t.Fatal("disarm left the gate armed")
	}
}

func TestReleaseGateArmedWithNothingHeldOpensAtOnce(t *testing.T) {
	var hold keyboardHold
	var gate releaseGate
	hold.focusGained([]sdl.Scancode{sdl.SCANCODE_LGUI})
	gate.arm(time.Unix(0, 0))
	if !gate.open(&hold, time.Unix(0, 0)) {
		t.Fatal("a dismissal without keys of its own waited")
	}
}

func TestPressedScancodesListsTheKeysDown(t *testing.T) {
	state := make([]bool, int(sdl.SCANCODE_COUNT))
	state[sdl.SCANCODE_LGUI] = true
	state[sdl.SCANCODE_SPACE] = true
	if got := pressedScancodes(state); len(got) != 2 || got[0] != sdl.SCANCODE_SPACE || got[1] != sdl.SCANCODE_LGUI {
		t.Errorf("pressed = %v", got)
	}
	if got := pressedScancodes(nil); got != nil {
		t.Errorf("pressed without a snapshot = %v", got)
	}
}

func TestEventWaitArithmetic(t *testing.T) {
	for _, c := range []struct {
		d    time.Duration
		want int32
	}{
		{-time.Second, 0}, {0, 0}, {time.Microsecond, 1}, {time.Millisecond, 1}, {1500 * time.Microsecond, 2},
	} {
		if got := ceilMilliseconds(c.d); got != c.want {
			t.Errorf("ceilMilliseconds(%v) = %d, want %d", c.d, got, c.want)
		}
	}
}
