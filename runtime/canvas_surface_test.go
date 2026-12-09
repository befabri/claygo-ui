package runtime

import (
	"errors"
	"slices"
)

// stubCanvas keeps a canvas surface's focus grab as a layer-shell surface
// does: releasing the grab after the input region contracts waits until the
// compositor applies that region (applyInput), and a grab the compositor
// clears (cancelGrab) is not taken again until the session has seen it.
type stubCanvas struct {
	err      error
	closed   bool
	grab     bool
	canceled bool
	// awaiting is a contracted input region the release waits on, token
	// numbers its callback, and applied says the compositor applied it.
	awaiting, applied bool
	token             int
	boundary          *Region
	current           CanvasFrame
	staged            bool
	acquired, forced  int
	requestClose      func()
}

func (c *stubCanvas) Err() error { return c.err }

func (c *stubCanvas) Close() {
	c.closed = true
	c.release()
}

func (c *stubCanvas) StageCanvas(frame CanvasFrame) error {
	if c.err != nil {
		return c.err
	}
	if c.closed {
		return errors.New("stage canvas on an unavailable canvas surface")
	}
	if !c.staged || !sameRegion(frame.Input, c.current.Input) {
		if frame.Input.Full {
			c.cancelInput()
		} else if c.grab && (c.boundary == nil || !frame.Input.Within(*c.boundary)) {
			c.cancelInput()
			c.awaiting = true
			c.token++
			boundary := frame.Input.Clone()
			c.boundary = &boundary
		}
	}
	c.current, c.staged = frame.Clone(), true
	return nil
}

func (c *stubCanvas) SetGrab(active bool) error {
	if !active {
		if c.grab && c.awaiting {
			return nil
		}
		c.release()
		return nil
	}
	c.cancelInput()
	if c.closed {
		return errors.New("acquire focus on an unavailable canvas")
	}
	if c.canceled || c.grab {
		return nil
	}
	c.grab = true
	c.acquired++
	return nil
}

func (c *stubCanvas) ForceReleaseGrab() {
	c.forced++
	c.release()
}

func (c *stubCanvas) GrabActive() bool { return c.grab }

func (c *stubCanvas) TakeGrabCanceled() bool {
	canceled := c.canceled
	c.canceled = false
	return canceled
}

func (c *stubCanvas) TakeInputApplied() bool {
	if !c.applied {
		return false
	}
	c.applied, c.awaiting = false, false
	return true
}

// waiting says the release still waits on the compositor's callback.
func (c *stubCanvas) waiting() bool { return c.awaiting && !c.applied }

// applyInput is the compositor's callback for the input region numbered
// token; a stale one changes nothing.
func (c *stubCanvas) applyInput(token int) {
	if c.closed || token != c.token || !c.waiting() {
		return
	}
	c.applied = true
}

// cancelGrab is the compositor clearing the focus grab.
func (c *stubCanvas) cancelGrab() {
	if c.closed || !c.grab {
		return
	}
	c.grab, c.canceled = false, true
	c.cancelInput()
}

// closeOutput is the compositor closing the surface with its output.
func (c *stubCanvas) closeOutput() {
	if c.closed {
		return
	}
	c.closed = true
	c.release()
	if c.requestClose != nil {
		c.requestClose()
	}
}

func (c *stubCanvas) release() {
	c.cancelInput()
	c.grab = false
}

func (c *stubCanvas) cancelInput() {
	c.awaiting, c.applied, c.boundary = false, false, nil
}

func sameRegion(a, b Region) bool {
	return a.Full == b.Full && (a.Full || slices.Equal(a.Rects, b.Rects))
}
