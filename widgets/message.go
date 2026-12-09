package widgets

import "github.com/befabri/claygo"

// CenteredMessage centers text and clips it before it can widen sibling layout.
func CenteredMessage(clay *claygo.Context, message string, text claygo.TextElementConfig) {
	claygo.Box(clay, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingGrow()},
			ChildAlignment: claygo.ChildAlignment{X: claygo.AlignXCenter, Y: claygo.AlignYCenter},
		},
		Clip: claygo.ClipElementConfig{Horizontal: true},
	}, func() {
		claygo.Text(clay, message, text)
	})
}
