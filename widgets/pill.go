package widgets

import (
	"cmp"

	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/theme"
)

const choicePillHeight = 20

// ChoicePillConfig configures a choice with compact zero-value dimensions.
type ChoicePillConfig struct {
	ID                string
	Label             string
	Selected          bool
	Height            float32
	HorizontalPadding uint16
	Radius            float32
	FontSize          uint16
}

// ChoicePill registers an option while leaving state transitions to the caller.
func ChoicePill(clay *claygo.Context, state *input.State, visual theme.Theme, config ChoicePillConfig) {
	height := config.Height
	if height <= 0 {
		height = choicePillHeight
	}
	padding := cmp.Or(config.HorizontalPadding, visual.Space.S4)
	radius := config.Radius
	if radius <= 0 {
		radius = visual.Radii.SM
	}
	fontSize := cmp.Or(config.FontSize, visual.Type.Caption)

	state.Register(config.ID)
	background := claygo.Color{}
	textColor := visual.TextMuted
	font := visual.FontMono
	if config.Selected {
		background = visual.SurfaceSelected
		textColor = visual.Text
		font = visual.FontMonoBold
	} else if state.Hovered(config.ID) {
		background = visual.SurfaceHover
	}
	claygo.BoxID(clay, config.ID, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingFit(), Height: claygo.SizingFixed(height)},
			Padding:        claygo.Padding{Left: padding, Right: padding},
			ChildAlignment: claygo.ChildAlignment{X: claygo.AlignXCenter, Y: claygo.AlignYCenter},
		},
		BackgroundColor: background,
		CornerRadius:    claygo.UniformCornerRadius(radius),
	}, func() {
		claygo.Text(clay, config.Label, claygo.TextElementConfig{
			TextColor: textColor, FontID: font, FontSize: fontSize, WrapMode: claygo.TextWrapNone,
		})
	})
}

// BadgeConfig describes non-interactive status text with an optional layout ID.
type BadgeConfig struct {
	ID                string
	Label             string
	BackgroundColor   claygo.Color
	TextColor         claygo.Color
	Height            float32
	HorizontalPadding uint16
	Radius            float32
	FontID            uint16
	FontSize          uint16
	LetterSpacing     uint16
}

// Badge renders compact, non-interactive status text.
func Badge(clay *claygo.Context, visual theme.Theme, config BadgeConfig) {
	height := config.Height
	if height <= 0 {
		height = choicePillHeight
	}
	padding := cmp.Or(config.HorizontalPadding, visual.Space.S4)
	radius := config.Radius
	if radius <= 0 {
		radius = visual.Radii.SM
	}
	fontSize := cmp.Or(config.FontSize, visual.Type.Caption)
	decl := claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingFit(), Height: claygo.SizingFixed(height)},
			Padding:        claygo.Padding{Left: padding, Right: padding},
			ChildAlignment: claygo.ChildAlignment{X: claygo.AlignXCenter, Y: claygo.AlignYCenter},
		},
		BackgroundColor: config.BackgroundColor,
		CornerRadius:    claygo.UniformCornerRadius(radius),
	}
	content := func() {
		claygo.Text(clay, config.Label, claygo.TextElementConfig{
			TextColor: config.TextColor, FontID: config.FontID, FontSize: fontSize,
			LetterSpacing: config.LetterSpacing, WrapMode: claygo.TextWrapNone,
		})
	}
	if config.ID == "" {
		claygo.Box(clay, decl, content)
		return
	}
	claygo.BoxID(clay, config.ID, decl, content)
}
