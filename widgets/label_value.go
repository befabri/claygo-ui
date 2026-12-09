package widgets

import "github.com/befabri/claygo"

// LabelValueRowConfig configures a fixed-width label and flexible value.
type LabelValueRowConfig struct {
	Label      string
	Value      string
	Height     float32
	LabelWidth float32
	Gap        uint16
	LabelText  claygo.TextElementConfig
	ValueText  claygo.TextElementConfig
}

// LabelValueRow clips a fixed-width label and flexible value to preserve row geometry.
func LabelValueRow(clay *claygo.Context, config LabelValueRowConfig) {
	claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{
		Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(config.Height)},
		ChildGap:       config.Gap,
		ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
	}}, func() {
		claygo.Box(clay, claygo.Decl{
			Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
				Width: claygo.SizingFixed(config.LabelWidth), Height: claygo.SizingFit(),
			}},
			Clip: claygo.ClipElementConfig{Horizontal: true},
		}, func() {
			claygo.Text(clay, config.Label, config.LabelText)
		})
		claygo.Box(clay, claygo.Decl{
			Layout: claygo.LayoutConfig{
				Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFit()},
				ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
			},
			Clip: claygo.ClipElementConfig{Horizontal: true},
		}, func() {
			claygo.Text(clay, config.Value, config.ValueText)
		})
	})
}
