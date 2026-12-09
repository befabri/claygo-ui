package widgets

import (
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/theme"
)

// ModalConfig controls the shared full-window scrim and centered card.
type ModalConfig struct {
	LayerID    string
	CardID     string
	Viewport   claygo.Dimensions
	CardSizing claygo.Sizing
	Padding    claygo.Padding
	ChildGap   uint16
	Clip       claygo.ClipElementConfig
}

// Modal gives a named card and its children precedence over scrim input capture.
func Modal(clay *claygo.Context, state *input.State, visual theme.Theme, config ModalConfig, content func()) {
	state.Register(config.LayerID)
	scrim := visual.Background
	scrim.A = 96
	claygo.BoxID(clay, config.LayerID, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing: claygo.Sizing{
				Width:  claygo.SizingFixed(config.Viewport.Width),
				Height: claygo.SizingFixed(config.Viewport.Height),
			},
			ChildAlignment: claygo.ChildAlignment{X: claygo.AlignXCenter, Y: claygo.AlignYCenter},
		},
		BackgroundColor: scrim,
		CornerRadius:    claygo.UniformCornerRadius(visual.Radius),
		Floating: claygo.FloatingElementConfig{
			ZIndex:             100,
			AttachTo:           claygo.AttachToRoot,
			PointerCaptureMode: claygo.PointerCaptureModeCapture,
			AttachPoints: claygo.FloatingAttachPoints{
				Element: claygo.AttachPointCenterCenter,
				Parent:  claygo.AttachPointCenterCenter,
			},
		},
	}, func() {
		card := claygo.Decl{
			Layout: claygo.LayoutConfig{
				Sizing:          config.CardSizing,
				Padding:         config.Padding,
				ChildGap:        config.ChildGap,
				LayoutDirection: claygo.TopToBottom,
			},
			BackgroundColor: visual.Panel,
			CornerRadius:    claygo.UniformCornerRadius(visual.Radius),
			Border: claygo.BorderElementConfig{
				Color: visual.IconSurface,
				Width: claygo.BorderOutside(1),
			},
			Clip: config.Clip,
		}
		if config.CardID == "" {
			claygo.Box(clay, card, content)
			return
		}
		state.Register(config.CardID)
		claygo.BoxID(clay, config.CardID, card, content)
	})
}
