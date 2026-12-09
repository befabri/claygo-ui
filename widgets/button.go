package widgets

import (
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/theme"
)

// ButtonConfig configures an interactive button.
type ButtonConfig struct {
	ID        string
	Label     string
	Width     float32
	Height    float32
	Radius    float32
	Secondary bool
	Danger    bool
}

// Button draws a button and reports whether it was clicked.
func Button(clay *claygo.Context, state *input.State, visual theme.Theme, config ButtonConfig) bool {
	state.Register(config.ID)
	background := visual.Accent
	if config.Secondary {
		background = visual.Surface
	}
	if config.Danger {
		background = visual.Danger
	}
	foreground := visual.Text
	if config.Danger {
		foreground = visual.Panel
	}
	if state.Hovered(config.ID) {
		if config.Danger {
			background = visual.Accent
		} else {
			background = visual.SurfaceHover
		}
	}
	if state.Pressed(config.ID) {
		background = visual.Shortcut
		foreground = visual.Text
	}
	height := config.Height
	if height <= 0 {
		height = 40
	}
	radius := config.Radius
	if radius <= 0 {
		radius = visual.Radii.MD
	}
	claygo.BoxID(clay, config.ID, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingFixed(config.Width), Height: claygo.SizingFixed(height)},
			ChildAlignment: claygo.ChildAlignment{X: claygo.AlignXCenter, Y: claygo.AlignYCenter},
		},
		BackgroundColor: background,
		CornerRadius:    claygo.UniformCornerRadius(radius),
	}, func() {
		claygo.Text(clay, config.Label, claygo.TextElementConfig{TextColor: foreground, FontID: visual.FontBold, FontSize: visual.Type.Label})
	})
	return state.Clicked(config.ID)
}
