package widgets

import (
	"time"

	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/motion"
)

// ScrollAreaConfig separates viewport chrome from translated content layout.
type ScrollAreaConfig struct {
	ID        string
	ContentID string
	Offset    float32
	WheelStep float32
	Viewport  claygo.Decl
	Content   claygo.Decl
	// Motion, when set, eases the viewport toward the wheel's target instead
	// of jumping a step per notch; Now is the frame time it advances by.
	Motion *ScrollMotion
	Now    time.Time
}

// ScrollMotion is the eased position of a scroll area, kept by the caller
// across frames. Animating reports whether another frame is needed.
type ScrollMotion struct {
	position motion.Float
	last     time.Time
	moving   bool
}

// scrollSpring settles a wheel step without overshooting past the content.
var scrollSpring = motion.Spring{Response: 0.22, Damping: 1, Precision: 0.25}

// Animating reports whether the eased position is still short of its target.
func (m *ScrollMotion) Animating() bool { return m != nil && m.moving }

// Position is the eased offset the viewport draws at.
func (m *ScrollMotion) Position() float32 { return m.position.Value }

// Snap moves the eased position to offset at once, for a jump the caller
// made itself, such as keeping a keyboard selection visible.
func (m *ScrollMotion) Snap(offset float32) {
	m.position.Snap(offset)
	m.moving = false
}

func (m *ScrollMotion) advance(target float32, now time.Time) float32 {
	if m.last.IsZero() {
		m.position.Snap(target)
	}
	delta := time.Duration(0)
	if !m.last.IsZero() && now.After(m.last) {
		delta = now.Sub(m.last)
	}
	m.last = now
	m.position.Retarget(target)
	m.moving = m.position.Step(scrollSpring, delta)
	return m.position.Value
}

// ScrollArea returns a clamped pixel offset from the previous frame's measured bounds.
func ScrollArea(clay *claygo.Context, state *input.State, config ScrollAreaConfig, content func()) float32 {
	offset := scrollAreaOffset(clay, state, config)
	shown := offset
	if config.Motion != nil {
		shown = config.Motion.advance(offset, config.Now)
	}
	viewport := config.Viewport
	viewport.Clip.Vertical = true
	viewport.Clip.ChildOffset.Y = -shown

	state.Register(config.ID)
	claygo.BoxID(clay, config.ID, viewport, func() {
		// Rows the content registers are interactive only where the
		// viewport shows them.
		state.BeginClipAxes(claygo.GetElementID(config.ID), viewport.Clip.Horizontal, viewport.Clip.Vertical)
		defer state.EndClip()
		claygo.BoxID(clay, config.ContentID, config.Content, content)
	})
	return offset
}

func scrollAreaOffset(clay *claygo.Context, state *input.State, config ScrollAreaConfig) float32 {
	viewportData := clay.GetElementData(claygo.GetElementID(config.ID))
	contentData := clay.GetElementData(claygo.GetElementID(config.ContentID))
	if !viewportData.Found || !contentData.Found {
		return 0
	}
	viewport := viewportData.BoundingBox
	content := contentData.BoundingBox
	verticalPadding := float32(config.Viewport.Layout.Padding.Top) + float32(config.Viewport.Layout.Padding.Bottom)
	maximum := content.Height - (viewport.Height - verticalPadding)
	if maximum <= 0 {
		return 0
	}
	offset := min(max(config.Offset, 0), maximum)
	if pointer := state.Pointer(); state.ScrollDelta().Y != 0 && pointer.X >= viewport.X && pointer.X < viewport.X+viewport.Width &&
		pointer.Y >= viewport.Y && pointer.Y < viewport.Y+viewport.Height {
		offset -= state.ScrollDelta().Y * config.WheelStep
	}
	return min(max(offset, 0), maximum)
}

// VisibleRows returns the half-open range of fixed-pitch rows a viewport
// shows at offset, with one row of slack on each side so an eased scroll
// never uncovers an unbuilt row. Callers skip rows outside the range and
// stand a spacer in their place, which keeps a long list cheap to lay out.
func VisibleRows(offset, viewport, pitch float32, total int) (first, end int) {
	if total <= 0 || pitch <= 0 {
		return 0, 0
	}
	first = min(max(int(offset/pitch)-1, 0), total)
	end = min(int((offset+viewport)/pitch)+2, total)
	return first, max(end, first)
}
