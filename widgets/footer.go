package widgets

import (
	"cmp"

	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/theme"
)

// StatusFooterConfig configures a footer whose clipped Status leaves Hints visible.
type StatusFooterConfig struct {
	Height   float32
	Padding  claygo.Padding
	ChildGap uint16
	FontSize uint16
	Leading  string
	Status   string
	Hints    string
}

// StatusFooter renders optional leading context, clipped status, and persistent hints.
func StatusFooter(clay *claygo.Context, visual theme.Theme, config StatusFooterConfig) {
	height := config.Height
	if height <= 0 {
		height = 30
	}
	fontSize := cmp.Or(config.FontSize, visual.Type.Caption)
	claygo.Box(clay, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(height)},
			Padding:        config.Padding,
			ChildGap:       config.ChildGap,
			ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
		},
		BackgroundColor: visual.Surface,
	}, func() {
		if config.Leading != "" {
			claygo.Text(clay, config.Leading, claygo.TextElementConfig{
				TextColor: visual.Accent, FontID: visual.FontMonoBold, FontSize: fontSize,
				LetterSpacing: 1, WrapMode: claygo.TextWrapNone,
			})
		}
		claygo.Box(clay, claygo.Decl{
			Layout: claygo.LayoutConfig{
				Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingGrow()},
				ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
			},
			Clip: claygo.ClipElementConfig{Horizontal: true},
		}, func() {
			claygo.Text(clay, config.Status, claygo.TextElementConfig{
				TextColor: visual.TextMuted, FontID: visual.FontMono, FontSize: fontSize, WrapMode: claygo.TextWrapNone,
			})
		})
		if config.Hints != "" {
			claygo.Text(clay, config.Hints, claygo.TextElementConfig{
				TextColor: visual.TextMuted, FontID: visual.FontMono, FontSize: fontSize, WrapMode: claygo.TextWrapNone,
			})
		}
	})
}
