package runtime

import (
	"slices"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
)

// box declares a 40 by 30 interactive box at the window's origin.
func box(frame *Frame) {
	frame.Input.Register("box")
	claygo.BoxID(frame.Clay, "box", claygo.Decl{
		Layout:          claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(40), Height: claygo.SizingFixed(30)}},
		BackgroundColor: claygo.RGBA(200, 30, 30, 255),
	}, nil)
}

// pressState is what a frame's layout saw of the press on the box.
type pressState struct {
	started, clicked, dragging bool
	clicks                     int
}

func TestVirtualCountsClicksAndKeepsADragThatLeavesTheWindow(t *testing.T) {
	requireHeadless(t)
	var seen pressState
	app := &scriptedApp{layout: func(frame *Frame) {
		seen = pressState{
			started: frame.Input.PressStarted("box"), clicked: frame.Input.Clicked("box"),
			dragging: frame.Input.Dragging("box"), clicks: frame.Input.ClickCount("box"),
		}
		box(frame)
	}}
	v := newTestScreen(t, Options{Width: 120, Height: 80}, app, VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	frame := func() pressState {
		t.Helper()
		if err := v.Frame(); err != nil {
			t.Fatal(err)
		}
		return seen
	}

	// A press and release between two frames is seen starting and ending.
	for clicks := 1; clicks <= 3; clicks++ {
		v.Click(10, 10)
		if got, want := frame(), (pressState{started: true, clicked: true, clicks: clicks}); got != want {
			t.Fatalf("click %d: %+v, want %+v", clicks, got, want)
		}
		if err := v.Advance(100 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if err := v.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	// A click and the next press in one frame: the press is the double.
	v.Click(10, 10)
	v.ButtonDown(uint8(sdl.BUTTON_LEFT), 10, 10)
	if got, want := frame(), (pressState{started: true, clicked: true, dragging: true, clicks: 2}); got != want {
		t.Fatalf("a click then a press in one frame: %+v, want %+v", got, want)
	}
	v.ButtonUp(uint8(sdl.BUTTON_LEFT), 10, 10)
	if err := v.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	v.ButtonDown(uint8(sdl.BUTTON_LEFT), 10, 10)
	if got, want := frame(), (pressState{started: true, dragging: true, clicks: 1}); got != want {
		t.Fatalf("a press after a pause: %+v, want %+v", got, want)
	}

	// The window keeps the pointer while the button is held, as a desktop
	// compositor's implicit grab does, and hears the release outside.
	v.MoveTo(300, 10)
	if got := frame(); !got.dragging || got.started {
		t.Fatalf("dragged outside the window: %+v, want the press still held", got)
	}
	if pointer := v.Input().Pointer(); pointer.X != 300 {
		t.Fatalf("pointer outside the window at %v, want x 300", pointer)
	}
	v.ButtonUp(uint8(sdl.BUTTON_LEFT), 300, 10)
	if got := frame(); got.dragging || got.clicked {
		t.Fatalf("released outside the window: %+v, want the press ended without a click", got)
	}
	if pointer := v.Input().Pointer(); pointer.X != -1 {
		t.Fatalf("pointer after the release outside at %v, want it gone from the window", pointer)
	}
}

func TestVirtualAppliesCursorTitleAndFolderPicker(t *testing.T) {
	requireHeadless(t)
	title := "first"
	var picked []string
	var pickedBeforeLayout []string
	app := &scriptedApp{layout: func(frame *Frame) {
		pickedBeforeLayout = slices.Clone(picked)
		if frame.Input.Hovered("box") {
			frame.Input.SetCursor(input.CursorResizeEW)
		}
		frame.SetTitle(title)
		if frame.Input.Clicked("box") {
			frame.PickFolder("/start", func(path string, err error) {
				if err != nil {
					t.Errorf("picker error: %v", err)
				}
				picked = append(picked, path)
			})
		}
		box(frame)
	}}
	v := newTestScreen(t, Options{Width: 120, Height: 80, Title: "initial"}, app, VirtualOptions{})
	if v.Title() != "initial" {
		t.Fatalf("title before a frame = %q, want the option's", v.Title())
	}
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if v.Title() != "first" || v.Cursor() != input.CursorDefault {
		t.Fatalf("after a frame: title %q cursor %d", v.Title(), v.Cursor())
	}

	v.MoveTo(10, 10)
	if err := v.Advance(v.session.interval); err != nil {
		t.Fatal(err)
	}
	if v.Cursor() != input.CursorResizeEW {
		t.Fatalf("cursor over the box = %d, want the resize cursor", v.Cursor())
	}
	v.MoveTo(100, 70)
	if err := v.Advance(v.session.interval); err != nil {
		t.Fatal(err)
	}
	if v.Cursor() != input.CursorDefault {
		t.Fatalf("cursor away from the box = %d, want the default", v.Cursor())
	}

	v.Click(10, 10)
	title = "second"
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	if picks := v.FolderPicks(); !slices.Equal(picks, []string{"/start"}) || v.Title() != "second" {
		t.Fatalf("after the click: picks %q title %q", picks, v.Title())
	}
	if !v.AnswerFolderPick("/chosen", nil) || v.AnswerFolderPick("", nil) {
		t.Fatal("AnswerFolderPick did not close exactly the one open picker")
	}
	// The answer wakes the application, whose next layout already has it.
	if err := v.Advance(v.session.interval); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(pickedBeforeLayout, []string{"/chosen"}) {
		t.Fatalf("layout after the answer saw %q, want the chosen folder", pickedBeforeLayout)
	}
}

// Letter spacing goes between characters: each glyph lands where it would
// alone, moved by the spacings before it, inside the box Clay measured.
func TestVirtualDrawsLetterSpacing(t *testing.T) {
	requireHeadless(t)
	const text, spacing = "m.w:M", 6
	mono := func(spacing uint16) claygo.TextElementConfig {
		return claygo.TextElementConfig{FontID: 2, FontSize: 16, LetterSpacing: spacing, TextColor: claygo.RGBA(255, 255, 255, 255)}
	}
	app := &scriptedApp{layout: func(frame *Frame) {
		claygo.Box(frame.Clay, claygo.Decl{Layout: claygo.LayoutConfig{
			LayoutDirection: claygo.TopToBottom, Padding: claygo.PaddingAll(8), ChildGap: 8,
		}}, func() {
			claygo.Text(frame.Clay, text, mono(spacing))
			for _, character := range text {
				claygo.Text(frame.Clay, string(character), mono(0))
			}
		})
	}}
	v := newTestScreen(t, Options{Width: 200, Height: 200}, app, VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	drawn := v.DrawnTexts()
	if len(drawn) != 1+len(text) {
		t.Fatalf("drew %d texts, want %d", len(drawn), 1+len(text))
	}
	spaced, advance := drawn[0].Box, drawn[1].Box.Width
	if inkEnd := spaced.X + advance*float32(len(text)) + spacing*float32(len(text)-1); spaced.X+spaced.Width < inkEnd {
		t.Fatalf("spaced box ends at %v, before its ink at %v", spaced.X+spaced.Width, inkEnd)
	}
	starts := v.inkStarts(spaced)
	if len(starts) != len(text) {
		t.Fatalf("spaced text has %d separate glyphs of ink, want %d", len(starts), len(text))
	}
	for index, alone := range drawn[1:] {
		bearing := v.inkStarts(alone.Box)[0] - int(alone.Box.X)
		if want := int(spaced.X) + index*int(advance+spacing) + bearing; starts[index] != want {
			t.Errorf("glyph %q starts at %d, want %d", text[index], starts[index], want)
		}
	}
}

// inkStarts lists the first column of each run of columns inside box that
// has a bright pixel.
func (v *Virtual) inkStarts(box claygo.BoundingBox) []int {
	width, _ := v.Size()
	pixels := v.Pixels()
	var starts []int
	inked := false
	for x := int(box.X); x < int(box.X+box.Width)+2; x++ {
		column := false
		for y := int(box.Y); y < int(box.Y+box.Height) && !column; y++ {
			column = pixels[(y*width+x)*4] > 128
		}
		if column && !inked {
			starts = append(starts, x)
		}
		inked = column
	}
	return starts
}

// TextFit agrees with TextWidth on kerned text, with letter spacing, and
// with subpixel advances: the beginning it finds fits, and one more
// character would not.
func TestVirtualTextFitAgreesWithTheMeasure(t *testing.T) {
	requireHeadless(t)
	for _, subpixel := range []bool{false, true} {
		v := newTestScreen(t, Options{Width: 120, Height: 80, SubpixelText: subpixel}, &scriptedApp{layout: box}, VirtualOptions{})
		state := v.Input()
		for _, combination := range []struct {
			text    string
			spacing uint16
		}{
			{"To AV Wa Ty fi ff r. T. V, P. résumé", 0},
			{"To AV Wa Ty fi ff r. T. V, P. résumé", 2},
			{"fix(trpc): report a stream’s error when it happens, even after the client left", 0},
		} {
			text, spacing := combination.text, combination.spacing
			config := claygo.TextElementConfig{FontSize: 13, LetterSpacing: spacing}
			for width := float32(1); width < state.TextWidth(text, config)+4; width += 0.75 {
				length, fitted := state.TextFit(text, config, width)
				if measured := state.TextWidth(text[:length], config); fitted != measured || fitted > width {
					t.Fatalf("subpixel %v spacing %d width %v: fit %q measured %v, reported %v", subpixel, spacing, width, text[:length], measured, fitted)
				}
				if length < len(text) {
					_, size := utf8.DecodeRuneInString(text[length:])
					if longer := state.TextWidth(text[:length+size], config); longer <= width {
						t.Fatalf("subpixel %v spacing %d width %v: %q fits too, yet the fit stopped at %q", subpixel, spacing, width, text[:length+size], text[:length])
					}
				}
			}
		}
		v.Close()
	}
}

// With subpixel advances, a line of many words is laid out as wide as it
// draws: Clay adds its words up, and each keeps its fraction of a pixel.
func TestVirtualSubpixelLineCoversItsInk(t *testing.T) {
	requireHeadless(t)
	const text = "Fix the sidebar cut when a commit subject is long and the window is narrow"
	app := &scriptedApp{layout: func(frame *Frame) {
		claygo.Box(frame.Clay, claygo.Decl{Layout: claygo.LayoutConfig{Padding: claygo.PaddingAll(8)}}, func() {
			claygo.Text(frame.Clay, text, claygo.TextElementConfig{FontSize: 13, TextColor: claygo.RGBA(255, 255, 255, 255)})
		})
	}}
	v := newTestScreen(t, Options{Width: 640, Height: 40, SubpixelText: true}, app, VirtualOptions{})
	if err := v.Frame(); err != nil {
		t.Fatal(err)
	}
	drawn := v.DrawnTexts()[0].Box
	wide := drawn
	wide.Width = 640 - drawn.X
	starts := v.inkStarts(wide)
	end := v.inkRight(wide)
	if len(starts) == 0 || float32(end) > drawn.X+drawn.Width+1 {
		t.Fatalf("ink ends at %d, past the box's end at %v", end, drawn.X+drawn.Width)
	}
}

// inkRight is the rightmost column inside box with a bright pixel.
func (v *Virtual) inkRight(box claygo.BoundingBox) int {
	width, _ := v.Size()
	pixels := v.Pixels()
	right := -1
	for y := int(box.Y); y < int(box.Y+box.Height); y++ {
		for x := int(box.X); x < int(box.X+box.Width); x++ {
			if pixels[(y*width+x)*4] > 128 {
				right = max(right, x)
			}
		}
	}
	return right
}
