package widgets

import "github.com/befabri/claygo"

// Divider draws a one-pixel horizontal rule.
func Divider(clay *claygo.Context, color claygo.Color) {
	claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
		Width: claygo.SizingGrow(), Height: claygo.SizingFixed(1),
	}}, BackgroundColor: color}, nil)
}

// highlightedTextMaximumRuns bounds scattered matches before they exhaust Clay's element budget.
const highlightedTextMaximumRuns = 32

// HighlightedText ignores invalid indexes and renders runs beyond its budget unhighlighted.
func HighlightedText(clay *claygo.Context, value string, highlight []int, base, matched claygo.TextElementConfig) {
	if len(highlight) == 0 {
		claygo.Text(clay, value, base)
		return
	}
	runes := []rune(value)
	matchedRunes := make([]bool, len(runes))
	for _, position := range highlight {
		if position >= 0 && position < len(runes) {
			matchedRunes[position] = true
		}
	}
	claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{
		Sizing:         claygo.Sizing{Width: claygo.SizingFit(), Height: claygo.SizingFit()},
		ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
	}}, func() {
		for start, runs := 0, 0; start < len(runes); {
			if runs == highlightedTextMaximumRuns-1 {
				claygo.Text(clay, string(runes[start:]), base)
				return
			}
			end := start
			for end < len(runes) && matchedRunes[end] == matchedRunes[start] {
				end++
			}
			config := base
			if matchedRunes[start] {
				config = matched
			}
			claygo.Text(clay, string(runes[start:end]), config)
			start = end
			runs++
		}
	})
}
