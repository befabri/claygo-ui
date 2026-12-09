package widgets

import (
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/theme"
)

// PointerTooltip follows the pointer and flips inward near the viewport's right or bottom edge.
func PointerTooltip(clay *claygo.Context, state *input.State, visual theme.Theme, viewport claygo.Dimensions, background, border claygo.Color, content func()) {
	state.FollowPointer()
	pointer := state.Pointer()
	offset := claygo.Vector2{X: pointer.X + 14, Y: pointer.Y + 18}
	flipX := pointer.X > viewport.Width*0.65
	flipY := pointer.Y > viewport.Height*0.75
	if flipX {
		offset.X = pointer.X - 10
	}
	if flipY {
		offset.Y = pointer.Y - 12
	}
	attach := claygo.AttachPointLeftTop
	switch {
	case flipX && flipY:
		attach = claygo.AttachPointRightBottom
	case flipX:
		attach = claygo.AttachPointRightTop
	case flipY:
		attach = claygo.AttachPointLeftBottom
	}
	border.A = 150
	claygo.Box(clay, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:          claygo.Sizing{Width: claygo.SizingFit(), Height: claygo.SizingFit()},
			Padding:         claygo.Padding{Left: visual.Space.S4, Right: visual.Space.S4, Top: visual.Space.S3, Bottom: visual.Space.S3},
			LayoutDirection: claygo.TopToBottom, ChildGap: visual.Space.S1,
		},
		BackgroundColor: background, CornerRadius: claygo.UniformCornerRadius(visual.Radii.SM),
		Border: claygo.BorderElementConfig{Color: border, Width: claygo.BorderOutside(1)},
		// Pointer feedback must remain above modal chrome.
		Floating: claygo.FloatingElementConfig{
			Offset: offset, ZIndex: 120, AttachTo: claygo.AttachToRoot,
			PointerCaptureMode: claygo.PointerCaptureModePassthrough,
			AttachPoints:       claygo.FloatingAttachPoints{Parent: claygo.AttachPointLeftTop, Element: attach},
		},
	}, content)
}
