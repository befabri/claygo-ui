package widgets

import (
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
)

const wheelRowsPerTick = 3

// ListScroll tracks a zero-ready row viewport and fractional wheel movement.
type ListScroll struct {
	start     int
	remainder float32
}

// Start returns the first visible row.
func (s *ListScroll) Start() int { return s.start }

// Remainder returns the accumulated sub-row wheel delta.
func (s *ListScroll) Remainder() float32 { return s.remainder }

// Reset returns the viewport to the top and drops the wheel remainder.
func (s *ListScroll) Reset() { *s = ListScroll{} }

// SetStart preserves wheel remainder and defers list bounds to a later operation.
func (s *ListScroll) SetStart(start int) { s.start = max(start, 0) }

// JumpTo moves the viewport and drops the wheel remainder.
func (s *ListScroll) JumpTo(start int) {
	s.SetStart(start)
	s.remainder = 0
}

// Clamp bounds the viewport against the list, resetting when every row fits.
func (s *ListScroll) Clamp(total, visible int) {
	if total <= 0 || visible <= 0 || total <= visible {
		s.Reset()
		return
	}
	s.start = min(max(s.start, 0), total-visible)
}

// Follow minimally reveals selected; a negative index only clamps the viewport.
func (s *ListScroll) Follow(selected, total, visible int) {
	s.Clamp(total, visible)
	if selected < 0 || visible <= 0 || total <= visible {
		return
	}
	selected = min(selected, total-1)
	if selected < s.start {
		s.start = selected
	} else if selected >= s.start+visible {
		s.start = selected - visible + 1
	}
}

// Wheel accumulates sub-row deltas and reports whether the viewport stepped.
func (s *ListScroll) Wheel(wheelY float32, total, visible int) bool {
	if total <= 0 || visible <= 0 || total <= visible {
		s.Reset()
		return false
	}
	if wheelY == 0 {
		return false
	}
	s.remainder += -wheelY * wheelRowsPerTick
	delta := int(s.remainder)
	if delta == 0 {
		return false
	}
	s.remainder -= float32(delta)
	s.start = min(max(s.start+delta, 0), total-visible)
	return true
}

// Grab consumes an active scrollbar grab and must run before row layout.
func (s *ListScroll) Grab(clay *claygo.Context, state *input.State, id string, total, visible int) bool {
	start, ok := ScrollbarGrab(clay, state, id, total, visible)
	if !ok {
		return false
	}
	s.start = start
	s.remainder = 0
	return true
}

// ClampSelection pulls a selection into the visible window.
func (s *ListScroll) ClampSelection(selected, total, visible int) int {
	if total <= 0 {
		return 0
	}
	if visible <= 0 || total <= visible {
		return min(max(selected, 0), total-1)
	}
	return min(max(selected, s.start), min(total-1, s.start+visible-1))
}

// Window bounds the viewport and returns the half-open row range to draw.
func (s *ListScroll) Window(total, visible int) (start, end int) {
	s.Clamp(total, visible)
	if total <= 0 || visible <= 0 {
		return 0, 0
	}
	return s.start, min(total, s.start+visible)
}
