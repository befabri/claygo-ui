package widgets

import (
	"testing"

	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/assets"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/theme"
)

func TestLauncherRowPreservesIconSizeAndNameSpacing(t *testing.T) {
	visual := theme.Default
	commands := renderWidget(t, 720, 100, func(clay *claygo.Context, state *input.State) {
		LauncherRow(clay, state, visual, ResultRow{
			ID: "activity", Title: "Activity", Icon: "A", IconColor: visual.Accent, Selected: true,
		})
	})

	var icon, title claygo.BoundingBox
	for _, command := range commands.Commands {
		switch command.CommandType {
		case claygo.RenderCommandTypeRectangle:
			if command.RenderData.Rectangle.BackgroundColor == visual.IconSurface {
				icon = command.BoundingBox
			}
		case claygo.RenderCommandTypeText:
			if command.RenderData.Text.StringContents.Text == "Activity" {
				title = command.BoundingBox
			}
		}
	}
	if icon.Width != launcherIconSize || icon.Height != launcherIconSize {
		t.Fatalf("icon bounds = %#v, want %dx%d", icon, launcherIconSize, launcherIconSize)
	}
	if gap := title.X - (icon.X + icon.Width); gap != 11 {
		t.Fatalf("icon/title gap = %v, want 11", gap)
	}
}

func TestFileBackedLauncherIconHasNoImposedTile(t *testing.T) {
	visual := theme.Default
	commands := renderWidget(t, 720, 100, func(clay *claygo.Context, state *input.State) {
		LauncherRow(clay, state, visual, ResultRow{
			ID: "activity", Title: "Activity", IconPath: "/icons/activity.svg", Selected: true,
		})
	})

	var imageBounds claygo.BoundingBox
	for _, command := range commands.Commands {
		if command.CommandType == claygo.RenderCommandTypeRectangle &&
			command.RenderData.Rectangle.BackgroundColor == visual.IconSurface &&
			command.BoundingBox.Width == launcherIconSize && command.BoundingBox.Height == launcherIconSize {
			t.Fatal("file-backed icon received the fallback icon tile")
		}
		if command.CommandType == claygo.RenderCommandTypeImage {
			handle, ok := command.RenderData.Image.ImageData.(assets.Image)
			if !ok || handle.Path != "/icons/activity.svg" {
				t.Fatalf("image handle = %#v", command.RenderData.Image.ImageData)
			}
			imageBounds = command.BoundingBox
		}
	}
	if imageBounds.Width != launcherIconSize || imageBounds.Height != launcherIconSize {
		t.Fatalf("file-backed icon bounds = %#v, want %dx%d", imageBounds, launcherIconSize, launcherIconSize)
	}
}

func TestPinnedApplicationAndActionRowHaveExplicitPresentation(t *testing.T) {
	visual := theme.Default
	commands := renderWidget(t, 720, 130, func(clay *claygo.Context, state *input.State) {
		LauncherRow(clay, state, visual, ResultRow{
			ID: "pinned", Title: "Pinned", Icon: "P", IconColor: visual.Accent, Pinned: true,
		})
		ActionRow(clay, state, visual, ActionRowConfig{
			ID: "action", Label: "ACTION", Title: "Open containing folder", Detail: "~/Documents", Selected: true,
		})
	})
	star := false
	actionHeight := float32(0)
	for _, command := range commands.Commands {
		if command.CommandType == claygo.RenderCommandTypeText && command.RenderData.Text.StringContents.Text == "★" {
			star = true
		}
		if command.CommandType == claygo.RenderCommandTypeRectangle &&
			command.RenderData.Rectangle.BackgroundColor == visual.SurfaceSelected {
			actionHeight = command.BoundingBox.Height
		}
	}
	if !star || actionHeight != 42 {
		t.Fatalf("pinned star = %v, selected action height = %v", star, actionHeight)
	}
}

func TestFileResultRowIsCompactAndMonospaced(t *testing.T) {
	visual := theme.Default
	commands := renderWidget(t, 720, 100, func(clay *claygo.Context, state *input.State) {
		FileResultRow(clay, state, visual, FileRow{
			ID: "report", Type: "pdf", Title: "report.pdf", Path: "~/Documents", Selected: true,
		})
	})

	var selectedHeight float32
	var titleFont uint16
	for _, command := range commands.Commands {
		if command.CommandType == claygo.RenderCommandTypeRectangle &&
			command.RenderData.Rectangle.BackgroundColor == visual.SurfaceSelected {
			selectedHeight = command.BoundingBox.Height
		}
		if command.CommandType == claygo.RenderCommandTypeText && command.RenderData.Text.StringContents.Text == "report.pdf" {
			titleFont = command.RenderData.Text.FontID
		}
	}
	if selectedHeight != 36 {
		t.Fatalf("file row height = %v, want 36", selectedHeight)
	}
	if titleFont != visual.FontMonoBold {
		t.Fatalf("file title font = %d, want mono bold %d", titleFont, visual.FontMonoBold)
	}
}

func TestCalculatorDetailsUseFlatReferenceGeometry(t *testing.T) {
	visual := theme.Default
	commands := renderWidget(t, 720, 120, func(clay *claygo.Context, state *input.State) {
		CalculatorDetails(clay, state, visual, CalculatorPanel{
			ID: "calculation", Selected: true,
			Lines: []DetailLine{{Label: "EXACT", Value: "48"}, {Label: "HEX", Value: "0x30"}},
		})
	})

	var panelHeight float32
	for _, command := range commands.Commands {
		if command.CommandType == claygo.RenderCommandTypeRectangle &&
			command.RenderData.Rectangle.BackgroundColor == visual.SurfaceSelected {
			t.Fatal("calculator detail block must not render as a selected launcher row")
		}
		if command.CommandType == claygo.RenderCommandTypeRectangle &&
			command.RenderData.Rectangle.BackgroundColor == visual.Panel {
			panelHeight = command.BoundingBox.Height
		}
	}
	if panelHeight != 59 {
		t.Fatalf("calculator detail height = %v, want 59", panelHeight)
	}
}

func TestCalculatorHistoryUsesCompactReferenceRow(t *testing.T) {
	visual := theme.Default
	commands := renderWidget(t, 720, 80, func(clay *claygo.Context, state *input.State) {
		CalculatorHistoryRow(clay, state, visual, HistoryRow{
			ID: "history", Expression: "sqrt(2)", Result: "1.41421356", Selected: true,
		})
	})

	var selectedHeight float32
	for _, command := range commands.Commands {
		if command.CommandType == claygo.RenderCommandTypeRectangle &&
			command.RenderData.Rectangle.BackgroundColor == visual.SurfaceSelected {
			selectedHeight = command.BoundingBox.Height
		}
		if command.CommandType == claygo.RenderCommandTypeText &&
			(command.RenderData.Text.StringContents.Text == "sqrt(2)" || command.RenderData.Text.StringContents.Text == "1.41421356") &&
			command.RenderData.Text.FontSize != 12 {
			t.Fatalf("history font size = %d, want 12", command.RenderData.Text.FontSize)
		}
	}
	if selectedHeight != 32 {
		t.Fatalf("calculator history height = %v, want 32", selectedHeight)
	}
}

func TestSearchFieldShowsCompositionWhileSelectionIsActive(t *testing.T) {
	visual := theme.Default
	commands := renderWidget(t, 720, 80, func(clay *claygo.Context, state *input.State) {
		SearchField(clay, state, visual, SearchFieldConfig{
			ID: "search", Value: "selected", Cursor: 8,
			SelectionStart: 0, SelectionEnd: 8, Composition: "入力",
		})
	})
	for _, command := range commands.Commands {
		if command.CommandType == claygo.RenderCommandTypeText && command.RenderData.Text.StringContents.Text == "入力" {
			return
		}
	}
	t.Fatal("IME composition text was not rendered")
}

func renderWidget(t *testing.T, width, height float32, render func(*claygo.Context, *input.State)) claygo.RenderCommandArray {
	t.Helper()
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: width, Height: height}, claygo.ErrorHandler{
		Func: func(data claygo.ErrorData) { t.Errorf("clay: %s", data.Text) },
	})
	clay.SetMeasureTextFunction(func(text claygo.StringSlice, config *claygo.TextElementConfig, _ any) claygo.Dimensions {
		return claygo.Dimensions{Width: float32(len(text.Text)) * float32(config.FontSize) * 0.55, Height: float32(config.FontSize + 4)}
	}, nil)
	state := input.New(clay)
	state.BeginFrame()
	clay.BeginLayout()
	render(clay, state)
	commands := clay.EndLayout(0)
	state.EndFrame()
	return commands
}

func TestSearchFieldValueKeepsItsPositionAcrossModes(t *testing.T) {
	visual := theme.Default
	valueLeft := func(prefix, value string) float32 {
		t.Helper()
		commands := renderWidget(t, 560, 120, func(clay *claygo.Context, state *input.State) {
			SearchField(clay, state, visual, SearchFieldConfig{
				ID: "search", Prefix: prefix, PrefixColor: visual.Accent, Value: value, Cursor: len(value),
			})
		})
		for _, command := range commands.Commands {
			if command.CommandType == claygo.RenderCommandTypeText &&
				command.RenderData.Text.StringContents.Text == value {
				return command.BoundingBox.X
			}
		}
		t.Fatalf("value %q was not rendered for prefix %q", value, prefix)
		return 0
	}

	const value = "wayland"
	want := valueLeft("›", value)
	for _, prefix := range []string{"~/", "=", "!gh"} {
		if got := valueLeft(prefix, value); got != want {
			t.Errorf("prefix %q put the value at x=%v, want x=%v", prefix, got, want)
		}
	}
	if got := valueLeft("!verylongbang", value); got <= want {
		t.Errorf("an over-wide trigger put the value at x=%v, want more than %v", got, want)
	}
	if got := valueLeft("", value); got >= want {
		t.Errorf("a field with no prefix put the value at x=%v, behind an empty slot", got)
	}
}

func TestSearchFieldDrawsItsOwnInputSurface(t *testing.T) {
	visual := theme.Default
	commands := renderWidget(t, 560, 120, func(clay *claygo.Context, state *input.State) {
		SearchField(clay, state, visual, SearchFieldConfig{
			ID: "search", Prefix: "›", PrefixColor: visual.Accent, Empty: true, Placeholder: "Search",
		})
	})
	surface, border, caret := false, false, false
	for _, command := range commands.Commands {
		switch command.CommandType {
		case claygo.RenderCommandTypeRectangle:
			switch command.RenderData.Rectangle.BackgroundColor {
			case visual.InputSurface:
				surface = true
			case visual.InputCaret:
				caret = true
			}
		case claygo.RenderCommandTypeBorder:
			if command.RenderData.Border.Color == visual.InputBorder {
				border = true
			}
		}
	}
	if !surface || !border || !caret {
		t.Fatalf("input chrome: surface=%v border=%v caret=%v", surface, border, caret)
	}
}
