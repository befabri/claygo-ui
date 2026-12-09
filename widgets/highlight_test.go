package widgets

import (
	"strings"
	"testing"

	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/theme"
)

func TestHighlightedTextBoundsScatteredMatchRuns(t *testing.T) {
	visual := theme.Default
	value := strings.Repeat("ab", 200)
	highlight := make([]int, 0, 200)
	for position := 0; position < 400; position += 2 {
		highlight = append(highlight, position)
	}
	base := claygo.TextElementConfig{TextColor: visual.TextSecondary, FontID: visual.FontMono, FontSize: 10}
	matched := claygo.TextElementConfig{TextColor: visual.Accent, FontID: visual.FontMonoBold, FontSize: 10}
	commands := renderWidget(t, 4000, 100, func(clay *claygo.Context, state *input.State) {
		HighlightedText(clay, value, highlight, base, matched)
	})

	runs := 0
	var rendered strings.Builder
	for _, command := range commands.Commands {
		if command.CommandType != claygo.RenderCommandTypeText {
			continue
		}
		runs++
		rendered.WriteString(command.RenderData.Text.StringContents.Text)
	}
	if runs == 0 || runs > highlightedTextMaximumRuns {
		t.Fatalf("scattered match rendered %d text runs, want 1..%d", runs, highlightedTextMaximumRuns)
	}
	if rendered.String() != value {
		t.Fatalf("bounded segmentation dropped content: got %d runes, want %d", len(rendered.String()), len(value))
	}
}
