package input

// Cursor is the pointer's shape over a window, named as CSS names its
// cursor values.
type Cursor uint8

// Cursor shapes.
const (
	CursorDefault Cursor = iota
	CursorText
	CursorPointer
	CursorWait
	CursorProgress
	CursorCrosshair
	CursorMove
	CursorNotAllowed
	// CursorResizeEW and CursorResizeNS resize along one axis, as over a
	// sash; the diagonal ones resize from a corner.
	CursorResizeEW
	CursorResizeNS
	CursorResizeNWSE
	CursorResizeNESW
	// The edge shapes resize one way only, as a sash at its limit does.
	CursorResizeN
	CursorResizeE
	CursorResizeS
	CursorResizeW
	CursorResizeNE
	CursorResizeNW
	CursorResizeSE
	CursorResizeSW
	// CursorZoomIn and CursorZoomOut magnify and shrink, as over an image.
	// They come from the user's cursor theme where there is one, else
	// claygo-ui draws them.
	CursorZoomIn
	CursorZoomOut
	// CursorCount is the number of shapes.
	CursorCount
)

// SetCursor asks for cursor over the window from the frame being laid out:
// each frame states its cursor, and one that sets none shows the default.
// The last call of a frame wins, so a widget can set it as it is drawn, a
// text field its I-beam while the pointer is over it. A frame is laid out
// when the element under the pointer changes, so a shape tied to an
// interactive element follows it; one that depends on where the pointer
// is within an element needs FollowPointer.
func (s *State) SetCursor(cursor Cursor) {
	if cursor >= CursorCount {
		cursor = CursorDefault
	}
	s.cursor = cursor
}

// Cursor returns the cursor the frame asked for.
func (s *State) Cursor() Cursor { return s.cursor }
