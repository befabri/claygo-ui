package runtime

import (
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
)

// keyboardHoldFailSafe bounds a wait whose key release never arrives, for
// example after a keyboard is unplugged mid-press. Without it a concealed
// surface would keep exclusive keyboard focus indefinitely.
const keyboardHoldFailSafe = 2 * time.Second

// keyboardHold tracks the keys pressed on a surface so it can keep keyboard
// focus until they come up. A Wayland compositor hands the keys still down to
// the next focused surface, and Xwayland and SDL turn that list into key
// presses, so a surface that goes away on a key press would replay the key
// into the window beneath it.
type keyboardHold struct {
	focused bool
	// pressed holds keys that went down while the surface had focus.
	pressed map[sdl.Scancode]struct{}
	// inherited holds keys already down when focus arrived. They were pressed
	// on another surface, so their release is not waited for.
	inherited map[sdl.Scancode]struct{}
}

// focusGained records the keys SDL reports pressed as focus arrives.
func (h *keyboardHold) focusGained(down []sdl.Scancode) {
	h.focused = true
	h.inherited = make(map[sdl.Scancode]struct{}, len(down))
	for _, code := range down {
		if _, pressed := h.pressed[code]; !pressed {
			h.inherited[code] = struct{}{}
		}
	}
}

// focusLost forgets every key: the compositor has handed them to the next surface.
func (h *keyboardHold) focusLost() {
	h.focused = false
	h.pressed = nil
	h.inherited = nil
}

func (h *keyboardHold) keyDown(code sdl.Scancode) {
	if !h.focused {
		return
	}
	if _, inherited := h.inherited[code]; inherited {
		return
	}
	if h.pressed == nil {
		h.pressed = make(map[sdl.Scancode]struct{})
	}
	h.pressed[code] = struct{}{}
}

func (h *keyboardHold) keyUp(code sdl.Scancode) {
	delete(h.pressed, code)
	delete(h.inherited, code)
}

// held reports whether a key pressed on the focused surface is still down.
func (h *keyboardHold) held() bool { return h.focused && len(h.pressed) > 0 }

// releaseGate delays an action that gives up keyboard focus until the hold
// clears. The fail-safe deadline is the only other way through.
type releaseGate struct {
	armed    bool
	deadline time.Time
}

// arm starts the wait; arming again keeps the running deadline.
func (g *releaseGate) arm(now time.Time) {
	if g.armed {
		return
	}
	g.armed = true
	g.deadline = now.Add(keyboardHoldFailSafe)
}

func (g *releaseGate) disarm() { *g = releaseGate{} }

// open reports whether the guarded action may proceed.
func (g *releaseGate) open(hold *keyboardHold, now time.Time) bool {
	return !g.armed || !hold.held() || !now.Before(g.deadline)
}

// expired reports that the gate opened on its deadline with keys still down,
// which means a release was lost and the keys will reach the next surface.
func (g *releaseGate) expired(hold *keyboardHold, now time.Time) bool {
	return g.armed && hold.held() && !now.Before(g.deadline)
}

// wait returns how long the caller may block before the deadline passes; it
// is zero once the gate is open.
func (g *releaseGate) wait(hold *keyboardHold, now time.Time) time.Duration {
	if g.open(hold, now) {
		return 0
	}
	return g.deadline.Sub(now)
}

// pressedScancodes lists the keys SDL reports down in a keyboard-state snapshot.
func pressedScancodes(state []bool) []sdl.Scancode {
	var pressed []sdl.Scancode
	for code, down := range state {
		if down {
			pressed = append(pressed, sdl.Scancode(code))
		}
	}
	return pressed
}

// ceilMilliseconds rounds a positive duration up so a wait cannot end early.
func ceilMilliseconds(d time.Duration) int32 {
	if d <= 0 {
		return 0
	}
	return int32((d + time.Millisecond - 1) / time.Millisecond)
}
