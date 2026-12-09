package widgets

import (
	"time"

	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/assets"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/theme"
)

// ResultRow configures a launcher result.
type ResultRow struct {
	ID             string
	Title          string
	Subtitle       string
	TitleHighlight []int
	Shortcut       string
	Icon           string
	IconPath       string
	IconColor      claygo.Color
	Pinned         bool
	Selected       bool
}

// ActionRowConfig configures an action result.
type ActionRowConfig struct {
	ID       string
	Label    string
	Title    string
	Detail   string
	Selected bool
}

// SearchFieldConfig describes caller-managed search editing state.
type SearchFieldConfig struct {
	ID             string
	Prefix         string
	PrefixColor    claygo.Color
	Value          string
	Composition    string
	Cursor         int
	SelectionStart int
	SelectionEnd   int
	Empty          bool
	Placeholder    string
	Result         string
	Mono           bool
	Flat           bool
	HideCaret      bool
	// Concealed draws one bullet for each character of Value and of the
	// composition, as a passphrase is shown. Positions stay those of Value.
	Concealed bool
	Height    float32
	FontSize  uint16
	// State makes the field one the user can focus: it keeps the scroll,
	// the pointer selection and the blink between frames, with Now the
	// frame's time. The field then draws its caret, its selection and the
	// window's composition only while it is focused, whatever Composition
	// holds, and Focus says how it comes by focus beyond a press on it.
	// Without State the field is a picture of one: it cannot be focused,
	// it shows the Composition it is given, and HideCaret alone decides
	// its steady caret.
	State *FieldState
	Now   time.Time
	Focus input.FocusPolicy
}

// FileRow configures a file result.
type FileRow struct {
	ID             string
	Type           string
	Title          string
	TitleHighlight []int
	Path           string
	Metadata       string
	Color          claygo.Color
	Selected       bool
}

// BangOptionRow configures a bang selector result.
type BangOptionRow struct {
	ID       string
	Trigger  string
	Title    string
	Selected bool
}

const (
	calculatorPanelPadding = 18
	calculatorLineHeight   = 16
	calculatorLineGap      = 9
)

// DetailLine is one label-value calculator detail.
type DetailLine struct {
	Label string
	Value string
}

// CalculatorPanel configures calculator detail lines.
type CalculatorPanel struct {
	ID       string
	Lines    []DetailLine
	Selected bool
}

// HistoryRow configures a calculator history result.
type HistoryRow struct {
	ID         string
	Expression string
	Result     string
	Selected   bool
}

// searchPrefixSlotWidth keeps the query text in place as one prefix replaces
// another.
const (
	searchFieldHeight      = 36
	searchFieldInset       = 8
	searchPrefixSlotWidth  = 46
	searchPrefixSlotHeight = 26
)

// SearchField draws a query field from caller-managed editing state.
func SearchField(clay *claygo.Context, state *input.State, visual theme.Theme, config SearchFieldConfig) {
	state.Register(config.ID)
	if config.State != nil {
		state.RegisterField(config.ID, config.Focus)
		// The pointer over a field that takes text is an I-beam, and stays
		// one while a selection is dragged out of it; a press held on
		// another element keeps that element's cursor.
		if state.Dragging(config.ID) || (state.Hovered(config.ID) && !state.PointerDown()) {
			state.SetCursor(input.CursorText)
		}
	}
	height := config.Height
	if height <= 0 {
		height = searchFieldHeight
	}
	if config.Flat {
		claygo.BoxID(clay, config.ID, claygo.Decl{Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(height)},
			ChildGap:       visual.Space.S5,
			ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
		}}, func() { fieldValue(clay, state, visual, config) })
		return
	}
	// A field with no prefix has no slot for one, so its text starts at the
	// same inset its right edge keeps.
	inset := visual.Space.S6
	if config.Prefix != "" {
		inset = visual.Space.S3
	}
	claygo.BoxID(clay, config.ID, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:  claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(height + 2*searchFieldInset)},
			Padding: claygo.Padding{Left: visual.Space.S6, Right: visual.Space.S6, Top: searchFieldInset, Bottom: searchFieldInset},
		},
		BackgroundColor: visual.Panel,
	}, func() {
		claygo.Box(clay, claygo.Decl{
			Layout: claygo.LayoutConfig{
				Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingGrow()},
				Padding:        claygo.Padding{Left: inset, Right: visual.Space.S6},
				ChildGap:       visual.Space.S5,
				ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
			},
			BackgroundColor: visual.InputSurface,
			CornerRadius:    claygo.UniformCornerRadius(visual.Radii.MD),
			Border:          claygo.BorderElementConfig{Color: visual.InputBorder, Width: claygo.BorderOutside(1)},
		}, func() {
			if config.Prefix != "" {
				prefix(clay, visual, config)
			}
			fieldValue(clay, state, visual, config)
		})
	})
}

func prefix(clay *claygo.Context, visual theme.Theme, config SearchFieldConfig) {
	claygo.Box(clay, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing: claygo.Sizing{
				Width:  claygo.SizingFit(searchPrefixSlotWidth),
				Height: claygo.SizingFixed(searchPrefixSlotHeight),
			},
			Padding:        claygo.Padding{Left: visual.Space.S3, Right: visual.Space.S3},
			ChildAlignment: claygo.ChildAlignment{X: claygo.AlignXCenter, Y: claygo.AlignYCenter},
		},
		BackgroundColor: visual.SurfaceSelected,
		CornerRadius:    claygo.UniformCornerRadius(visual.Radii.SM),
	}, func() {
		claygo.Text(clay, config.Prefix, claygo.TextElementConfig{
			TextColor: config.PrefixColor, FontID: visual.FontMonoBold, FontSize: visual.Type.Body, WrapMode: claygo.TextWrapNone,
		})
	})
}

func clampInt(value, minimum, maximum int) int {
	return min(max(value, minimum), maximum)
}

// LauncherRow draws one fixed-height result with an icon, title, subtitle, and shortcut.
func LauncherRow(clay *claygo.Context, state *input.State, visual theme.Theme, row ResultRow) {
	state.Register(row.ID)
	background := rowBackground(state, visual, row.ID, row.Selected)
	claygo.BoxID(clay, row.ID, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(launcherRowHeight)},
			Padding:        claygo.Padding{Left: visual.Space.S4, Right: visual.Space.S5},
			ChildGap:       11,
			ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
		},
		BackgroundColor: background,
		CornerRadius:    claygo.UniformCornerRadius(visual.Radii.SM),
	}, func() {
		launcherIcon(clay, visual, row)
		claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingGrow()},
			ChildGap:       visual.Space.S4,
			ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
		}, Clip: claygo.ClipElementConfig{Horizontal: true}}, func() {
			HighlightedText(clay, row.Title, row.TitleHighlight, claygo.TextElementConfig{
				TextColor: choose(row.Selected, visual.Text, visual.TextSecondary),
				FontID:    choose(row.Selected, visual.FontBold, visual.FontRegular), FontSize: visual.Type.Title, WrapMode: claygo.TextWrapNone,
			}, claygo.TextElementConfig{
				TextColor: visual.Accent, FontID: visual.FontBold, FontSize: visual.Type.Title, WrapMode: claygo.TextWrapNone,
			})
			if row.Subtitle != "" {
				claygo.Text(clay, row.Subtitle, claygo.TextElementConfig{
					TextColor: visual.TextMuted, FontID: visual.FontRegular, FontSize: visual.Type.Small, WrapMode: claygo.TextWrapNone,
				})
			}
		})
		if row.Pinned {
			claygo.Text(clay, "★", claygo.TextElementConfig{
				TextColor: visual.Accent, FontID: visual.FontRegular, FontSize: visual.Type.Small, WrapMode: claygo.TextWrapNone,
			})
		}
		if row.Shortcut != "" {
			claygo.Text(clay, row.Shortcut, claygo.TextElementConfig{
				TextColor: choose(row.Selected, visual.Accent, visual.Shortcut),
				FontID:    visual.FontMono, FontSize: visual.Type.Small, WrapMode: claygo.TextWrapNone,
			})
		}
	})
}

// ActionRow draws an action result.
func ActionRow(clay *claygo.Context, state *input.State, visual theme.Theme, row ActionRowConfig) {
	state.Register(row.ID)
	claygo.BoxID(clay, row.ID, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(actionRowHeight)},
			Padding:        claygo.Padding{Left: visual.Space.S4, Right: visual.Space.S4},
			ChildGap:       visual.Space.S5,
			ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
		},
		BackgroundColor: rowBackground(state, visual, row.ID, row.Selected),
		CornerRadius:    claygo.UniformCornerRadius(visual.Radii.SM),
	}, func() {
		claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
			Width: claygo.SizingFixed(48), Height: claygo.SizingFit(),
		}}}, func() {
			claygo.Text(clay, row.Label, claygo.TextElementConfig{
				TextColor: visual.Shortcut, FontID: visual.FontMono, FontSize: visual.Type.Micro, WrapMode: claygo.TextWrapNone,
			})
		})
		claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{
			Sizing:          claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFit()},
			LayoutDirection: claygo.TopToBottom,
			ChildGap:        visual.Space.S1,
		}, Clip: claygo.ClipElementConfig{Horizontal: true}}, func() {
			claygo.Text(clay, row.Title, claygo.TextElementConfig{
				TextColor: choose(row.Selected, visual.Text, visual.TextSecondary),
				FontID:    choose(row.Selected, visual.FontBold, visual.FontRegular), FontSize: visual.Type.Body, WrapMode: claygo.TextWrapNone,
			})
			if row.Detail != "" {
				claygo.Text(clay, row.Detail, claygo.TextElementConfig{
					TextColor: visual.TextMuted, FontID: visual.FontRegular, FontSize: visual.Type.Caption, WrapMode: claygo.TextWrapNone,
				})
			}
		})
	})
}

// LauncherRowHeight and related exported constants match their rendered geometry.
const (
	LauncherRowHeight  = launcherRowHeight
	ActionRowHeight    = actionRowHeight
	FileRowHeight      = fileRowHeight
	BangOptionHeight   = bangOptionHeight
	HistoryRowHeight   = historyRowHeight
	SectionLabelHeight = sectionLabelHeight
	launcherRowHeight  = 40
	launcherIconSize   = 24
	actionRowHeight    = 42
	fileRowHeight      = 36
	bangOptionHeight   = 36
	historyRowHeight   = 32
	sectionLabelHeight = 25
)

// SearchFieldOuterHeight includes insets and uses the default for non-positive heights.
func SearchFieldOuterHeight(height float32) float32 {
	if height <= 0 {
		height = searchFieldHeight
	}
	return height + 2*searchFieldInset
}

// CalculatorPanelHeight reports zero for a non-positive line count.
func CalculatorPanelHeight(lines int) float32 {
	if lines <= 0 {
		return 0
	}
	height := float32(calculatorPanelPadding + lines*calculatorLineHeight)
	if lines > 1 {
		height += float32((lines - 1) * calculatorLineGap)
	}
	return height
}

func launcherIcon(clay *claygo.Context, visual theme.Theme, row ResultRow) {
	if row.IconPath != "" {
		claygo.Box(clay, claygo.Decl{
			Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(launcherIconSize), Height: claygo.SizingFixed(launcherIconSize)}},
			Image:  claygo.ImageElementConfig{ImageData: assets.Image{Path: row.IconPath, Opacity: 1}},
		}, nil)
		return
	}
	claygo.Box(clay, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingFixed(launcherIconSize), Height: claygo.SizingFixed(launcherIconSize)},
			ChildAlignment: claygo.ChildAlignment{X: claygo.AlignXCenter, Y: claygo.AlignYCenter},
		},
		BackgroundColor: visual.IconSurface,
		CornerRadius:    claygo.UniformCornerRadius(visual.Radii.SM),
	}, func() {
		claygo.Text(clay, row.Icon, claygo.TextElementConfig{
			TextColor: row.IconColor, FontID: visual.FontMonoBold, FontSize: visual.Type.Small, WrapMode: claygo.TextWrapNone,
		})
	})
}

// FileResultRow draws a file result.
func FileResultRow(clay *claygo.Context, state *input.State, visual theme.Theme, row FileRow) {
	state.Register(row.ID)
	claygo.BoxID(clay, row.ID, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(fileRowHeight)},
			Padding:        claygo.Padding{Left: visual.Space.S4, Right: visual.Space.S4},
			ChildGap:       visual.Space.S5,
			ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
		},
		BackgroundColor: rowBackground(state, visual, row.ID, row.Selected),
		CornerRadius:    claygo.UniformCornerRadius(visual.Radii.SM),
	}, func() {
		claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
			Width: claygo.SizingFixed(34), Height: claygo.SizingFit(),
		}}}, func() {
			claygo.Text(clay, row.Type, claygo.TextElementConfig{
				TextColor: row.Color, FontID: visual.FontMono, FontSize: visual.Type.Caption, WrapMode: claygo.TextWrapNone,
			})
		})
		claygo.Box(clay, claygo.Decl{
			Layout: claygo.LayoutConfig{
				Sizing:         claygo.Sizing{Width: claygo.SizingPercent(0.48), Height: claygo.SizingGrow()},
				ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
			},
			Clip: claygo.ClipElementConfig{Horizontal: true},
		}, func() {
			HighlightedText(clay, row.Title, row.TitleHighlight, claygo.TextElementConfig{
				TextColor: choose(row.Selected, visual.Text, visual.TextSecondary),
				FontID:    choose(row.Selected, visual.FontMonoBold, visual.FontMono), FontSize: visual.Type.Body, WrapMode: claygo.TextWrapNone,
			}, claygo.TextElementConfig{
				TextColor: visual.Accent, FontID: visual.FontMonoBold, FontSize: visual.Type.Body, WrapMode: claygo.TextWrapNone,
			})
		})
		trailing := row.Path
		if row.Metadata != "" {
			trailing += " · " + row.Metadata
		}
		claygo.Box(clay, claygo.Decl{
			Layout: claygo.LayoutConfig{
				Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingGrow()},
				ChildAlignment: claygo.ChildAlignment{X: claygo.AlignXRight, Y: claygo.AlignYCenter},
			},
			Clip: claygo.ClipElementConfig{Horizontal: true},
		}, func() {
			claygo.Text(clay, trailing, claygo.TextElementConfig{
				TextColor: visual.TextMuted, FontID: visual.FontMono, FontSize: visual.Type.Caption, WrapMode: claygo.TextWrapNone,
			})
		})
	})
}

// BangOption draws a bang selector result.
func BangOption(clay *claygo.Context, state *input.State, visual theme.Theme, row BangOptionRow) {
	state.Register(row.ID)
	claygo.BoxID(clay, row.ID, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(bangOptionHeight)},
			Padding:        claygo.Padding{Left: visual.Space.S4, Right: visual.Space.S4},
			ChildGap:       visual.Space.S6,
			ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
		},
		BackgroundColor: rowBackground(state, visual, row.ID, row.Selected),
		CornerRadius:    claygo.UniformCornerRadius(visual.Radii.SM),
	}, func() {
		claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
			Width: claygo.SizingFixed(48), Height: claygo.SizingFit(),
		}}}, func() {
			claygo.Text(clay, "!"+row.Trigger, claygo.TextElementConfig{
				TextColor: visual.TextMuted, FontID: visual.FontMono, FontSize: visual.Type.Small, WrapMode: claygo.TextWrapNone,
			})
		})
		claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingGrow()},
			ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
		}, Clip: claygo.ClipElementConfig{Horizontal: true}}, func() {
			claygo.Text(clay, row.Title, claygo.TextElementConfig{
				TextColor: visual.TextSecondary, FontID: visual.FontRegular, FontSize: visual.Type.Body, WrapMode: claygo.TextWrapNone,
			})
		})
	})
}

// SectionLabel draws a launcher section heading.
func SectionLabel(clay *claygo.Context, visual theme.Theme, label string) {
	claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{
		Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(sectionLabelHeight)},
		Padding:        claygo.Padding{Left: visual.Space.S4, Right: visual.Space.S4, Top: 7, Bottom: 4},
		ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
	}}, func() {
		claygo.Text(clay, label, claygo.TextElementConfig{
			TextColor: visual.Shortcut, FontID: visual.FontMono, FontSize: visual.Type.Caption, LetterSpacing: 1, WrapMode: claygo.TextWrapNone,
		})
	})
}

// CalculatorDetails draws calculator label-value details.
func CalculatorDetails(clay *claygo.Context, state *input.State, visual theme.Theme, panel CalculatorPanel) {
	state.Register(panel.ID)
	const lineHeight = calculatorLineHeight
	const lineGap = calculatorLineGap
	height := CalculatorPanelHeight(len(panel.Lines))
	claygo.BoxID(clay, panel.ID, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:          claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(height)},
			Padding:         claygo.Padding{Left: visual.Space.S4, Right: visual.Space.S4, Top: 6, Bottom: 12},
			ChildGap:        lineGap,
			LayoutDirection: claygo.TopToBottom,
		},
		BackgroundColor: visual.Panel,
	}, func() {
		for _, line := range panel.Lines {
			LabelValueRow(clay, LabelValueRowConfig{
				Label: line.Label, Value: line.Value, Height: lineHeight, LabelWidth: 52, Gap: visual.Space.S5,
				LabelText: claygo.TextElementConfig{
					TextColor: visual.Shortcut, FontID: visual.FontMono, FontSize: visual.Type.Small, WrapMode: claygo.TextWrapNone,
				},
				ValueText: claygo.TextElementConfig{
					TextColor: visual.TextSecondary, FontID: visual.FontMono, FontSize: visual.Type.Small, WrapMode: claygo.TextWrapNone,
				},
			})
		}
	})
}

// CalculatorHistoryRow draws a calculator history result.
func CalculatorHistoryRow(clay *claygo.Context, state *input.State, visual theme.Theme, row HistoryRow) {
	state.Register(row.ID)
	claygo.BoxID(clay, row.ID, claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingFixed(historyRowHeight)},
			Padding:        claygo.Padding{Left: visual.Space.S4, Right: visual.Space.S4},
			ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
		},
		BackgroundColor: rowBackground(state, visual, row.ID, row.Selected),
		CornerRadius:    claygo.UniformCornerRadius(visual.Radii.SM),
	}, func() {
		claygo.Box(clay, claygo.Decl{
			Layout: claygo.LayoutConfig{
				Sizing:         claygo.Sizing{Width: claygo.SizingPercent(0.65), Height: claygo.SizingGrow()},
				ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter},
			},
			Clip: claygo.ClipElementConfig{Horizontal: true},
		}, func() {
			claygo.Text(clay, row.Expression, claygo.TextElementConfig{
				TextColor: visual.TextMuted, FontID: visual.FontMono, FontSize: visual.Type.Label, WrapMode: claygo.TextWrapNone,
			})
		})
		claygo.Box(clay, claygo.Decl{
			Layout: claygo.LayoutConfig{
				Sizing:         claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingGrow()},
				ChildAlignment: claygo.ChildAlignment{X: claygo.AlignXRight, Y: claygo.AlignYCenter},
			},
			Clip: claygo.ClipElementConfig{Horizontal: true},
		}, func() {
			claygo.Text(clay, row.Result, claygo.TextElementConfig{
				TextColor: visual.TextSecondary, FontID: visual.FontMono, FontSize: visual.Type.Label, WrapMode: claygo.TextWrapNone,
			})
		})
	})
}

func rowBackground(state *input.State, visual theme.Theme, id string, selected bool) claygo.Color {
	background := visual.Panel
	if state.Hovered(id) {
		background = visual.SurfaceHover
	}
	if selected {
		background = visual.SurfaceSelected
	}
	if state.Pressed(id) {
		background = visual.Shortcut
	}
	return background
}

func choose[T any](condition bool, whenTrue, whenFalse T) T {
	if condition {
		return whenTrue
	}
	return whenFalse
}
