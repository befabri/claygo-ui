package widgets

import (
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/theme"
)

// scrollbarGutterWidth keeps the narrow track easy to grab.
const (
	scrollbarGutterWidth        = 10
	scrollbarTrackWidth         = 3
	scrollbarActiveTrackWidth   = 5
	scrollbarMinimumThumbHeight = float32(0.12)
)

// ListScrollbar hides when all rows fit; use the same ID with ScrollbarGrab.
func ListScrollbar(clay *claygo.Context, state *input.State, visual theme.Theme, id string, total, visible, start int) {
	thumbFraction, topFraction, ok := scrollbarMetrics(total, visible, start)
	if !ok {
		return
	}
	state.Register(id)
	trackWidth := float32(scrollbarTrackWidth)
	thumbColor := visual.Shortcut
	if state.Hovered(id) || state.Dragging(id) {
		trackWidth = scrollbarActiveTrackWidth
		thumbColor = visual.Accent
	}
	// Follow the pointer continuously even though list starts are row-quantized.
	if point, held := state.DragPoint(id); held {
		if top, ok := scrollbarPointerTop(clay, id, point, thumbFraction); ok {
			topFraction = top
		}
	}
	claygo.BoxID(clay, id, claygo.Decl{Layout: claygo.LayoutConfig{
		Sizing:         claygo.Sizing{Width: claygo.SizingFixed(scrollbarGutterWidth), Height: claygo.SizingGrow()},
		ChildAlignment: claygo.ChildAlignment{X: claygo.AlignXCenter},
	}}, func() {
		claygo.Box(clay, claygo.Decl{
			Layout: claygo.LayoutConfig{
				Sizing:          claygo.Sizing{Width: claygo.SizingFixed(trackWidth), Height: claygo.SizingGrow()},
				LayoutDirection: claygo.TopToBottom,
			},
			BackgroundColor: visual.Panel,
			CornerRadius:    claygo.UniformCornerRadius(2),
		}, func() {
			if topFraction > 0 {
				claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
					Width: claygo.SizingGrow(), Height: claygo.SizingPercent(topFraction),
				}}}, nil)
			}
			claygo.Box(clay, claygo.Decl{
				Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
					Width: claygo.SizingGrow(), Height: claygo.SizingPercent(thumbFraction),
				}},
				BackgroundColor: thumbColor,
				CornerRadius:    claygo.UniformCornerRadius(2),
			}, nil)
		})
	})
}

// ScrollbarGrab reports the row under an active grab, up to where it was let
// go; call it before row layout.
func ScrollbarGrab(clay *claygo.Context, state *input.State, id string, total, visible int) (int, bool) {
	thumbFraction, _, ok := scrollbarMetrics(total, visible, 0)
	point, held := state.DragPoint(id)
	if !ok || !held {
		return 0, false
	}
	top, ok := scrollbarPointerTop(clay, id, point, thumbFraction)
	if !ok {
		return 0, false
	}
	start := int(top/(1-thumbFraction)*float32(total-visible) + 0.5)
	return min(max(start, 0), total-visible), true
}

func scrollbarPointerTop(clay *claygo.Context, id string, point claygo.Vector2, thumbFraction float32) (float32, bool) {
	track := clay.GetElementData(claygo.GetElementID(id)).BoundingBox
	if track.Height <= 0 {
		return 0, false
	}
	top := (point.Y-track.Y)/track.Height - thumbFraction/2
	return min(max(top, 0), 1-thumbFraction), true
}

func scrollbarMetrics(total, visible, start int) (thumbFraction, topFraction float32, ok bool) {
	if total <= visible || visible <= 0 {
		return 0, 0, false
	}
	maximumStart := total - visible
	start = max(0, min(start, maximumStart))
	thumbFraction = max(scrollbarMinimumThumbHeight, float32(visible)/float32(total))
	progress := float32(start) / float32(maximumStart)
	topFraction = progress * (1 - thumbFraction)
	return thumbFraction, topFraction, true
}
