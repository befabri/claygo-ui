package widgets

import (
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/theme"
)

// BreadcrumbItem describes one rendered level in a breadcrumb trail.
type BreadcrumbItem struct {
	ID        string
	Label     string
	Clickable bool
}

// BreadcrumbsConfig controls the trail and its count-based elision.
type BreadcrumbsConfig struct {
	Items    []BreadcrumbItem
	MaxItems int
}

// Breadcrumbs keeps the root and newest items when MaxItems elides the middle.
func Breadcrumbs(clay *claygo.Context, state *input.State, visual theme.Theme, config BreadcrumbsConfig) {
	items := visibleBreadcrumbs(config.Items, config.MaxItems)
	claygo.Box(clay, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingFit(), Height: claygo.SizingGrow()},
			ChildGap:       visual.Space.S2,
			ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
		},
		Clip: claygo.ClipElementConfig{Horizontal: true},
	}, func() {
		for index, item := range items {
			if index != 0 {
				breadcrumbSeparator(clay, visual)
			}
			if item.ID == "" {
				claygo.Text(clay, item.Label, claygo.TextElementConfig{
					TextColor: visual.Shortcut, FontID: visual.FontMono, FontSize: visual.Type.Caption, WrapMode: claygo.TextWrapNone,
				})
				continue
			}
			breadcrumbItem(clay, state, visual, item)
		}
	})
}

func visibleBreadcrumbs(items []BreadcrumbItem, maximum int) []BreadcrumbItem {
	if maximum <= 0 || len(items) <= maximum || maximum < 3 {
		return items
	}
	visible := make([]BreadcrumbItem, 0, maximum)
	visible = append(visible, items[0], BreadcrumbItem{Label: "…"})
	visible = append(visible, items[len(items)-(maximum-2):]...)
	return visible
}

func breadcrumbSeparator(clay *claygo.Context, visual theme.Theme) {
	claygo.Text(clay, "▸", claygo.TextElementConfig{
		TextColor: visual.Shortcut, FontID: visual.FontMono, FontSize: visual.Type.Micro, WrapMode: claygo.TextWrapNone,
	})
}

func breadcrumbItem(clay *claygo.Context, state *input.State, visual theme.Theme, item BreadcrumbItem) {
	color, font := visual.Text, visual.FontMonoBold
	background := claygo.Color{}
	if item.Clickable {
		state.Register(item.ID)
		color, font = visual.TextMuted, visual.FontMono
		if state.Hovered(item.ID) {
			background = visual.SurfaceHover
			color = visual.Text
		}
	}
	claygo.BoxID(clay, item.ID, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingFit(), Height: claygo.SizingFixed(20)},
			Padding:        claygo.Padding{Left: visual.Space.S2, Right: visual.Space.S2},
			ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
		},
		BackgroundColor: background,
		CornerRadius:    claygo.UniformCornerRadius(visual.Radii.SM),
	}, func() {
		claygo.Text(clay, item.Label, claygo.TextElementConfig{
			TextColor: color, FontID: font, FontSize: visual.Type.Caption, WrapMode: claygo.TextWrapNone,
		})
	})
}
