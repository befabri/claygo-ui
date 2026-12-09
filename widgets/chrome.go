package widgets

import (
	"github.com/befabri/claygo"
	clayrenderer "github.com/befabri/claygo-ui/renderer"
	"github.com/befabri/claygo-ui/theme"
)

const overlayChromeID = "overlay-chrome"

// OverlayChrome draws the panel, rounded mask, and inset border for undecorated overlays.
func OverlayChrome(clay *claygo.Context, visual theme.Theme, content func()) {
	claygo.BoxID(clay, overlayChromeID, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:          claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingGrow()},
			LayoutDirection: claygo.TopToBottom,
		},
		CornerRadius: claygo.UniformCornerRadius(visual.Radius),
		Custom:       claygo.CustomElementConfig{CustomData: clayrenderer.SurfaceMask{Radius: visual.Radius}},
		// Horizontal clipping here would let one long row widen every sibling past the window edge.
		Clip: claygo.ClipElementConfig{Vertical: true},
		Border: claygo.BorderElementConfig{
			Color: visual.PanelBorder,
			Width: claygo.BorderOutside(1),
		},
	}, func() {
		// Mask once after floating content to avoid double antialiasing.
		claygo.Box(clay, claygo.Decl{
			Layout: claygo.LayoutConfig{
				Sizing:          claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingGrow()},
				LayoutDirection: claygo.TopToBottom,
			},
			BackgroundColor: visual.Panel,
		}, content)
	})
}
