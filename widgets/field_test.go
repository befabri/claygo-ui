package widgets

import (
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/textedit"
	"github.com/befabri/claygo-ui/theme"
	"github.com/befabri/claygo-ui/uibench"
)

// fieldHarness drives one flat field at the window's origin the way an
// application does: the pointer is applied from the last layout, the frame's
// typing and chords are offered to the field, then the field is drawn. At
// font size 10 the harness measures every character 5.5 wide, so character n
// starts at 5.5n.
type fieldHarness struct {
	*primitiveHarness
	editor textedit.Editor
	field  FieldState
	focus  input.FocusPolicy
	now    time.Time
	width  float32
	// concealed draws the field as a passphrase's.
	concealed bool
}

const fieldCharacter = 5.5

// newFieldHarness draws a field that holds focus from the start, as a
// launcher's does.
func newFieldHarness(t *testing.T, text string, width float32) *fieldHarness {
	t.Helper()
	return newFieldHarnessWith(t, text, width, input.FocusOnOpen|input.FocusKept)
}

func newFieldHarnessWith(t *testing.T, text string, width float32, focus input.FocusPolicy) *fieldHarness {
	t.Helper()
	harness := &fieldHarness{primitiveHarness: newPrimitiveHarness(t, 400, 80), focus: focus, now: time.Unix(1000, 0), width: width}
	harness.editor.SetText(text)
	harness.frame()
	return harness
}

func (h *fieldHarness) caretDrawn() bool {
	for _, command := range h.frame().Commands {
		if command.CommandType == claygo.RenderCommandTypeRectangle &&
			command.RenderData.Rectangle.BackgroundColor == theme.Default.InputCaret {
			return true
		}
	}
	return false
}

func (h *fieldHarness) config() SearchFieldConfig {
	start, end, _ := h.editor.Selection()
	return SearchFieldConfig{
		ID: "field", Flat: true, Value: h.editor.Text(), Cursor: h.editor.Cursor(),
		SelectionStart: start, SelectionEnd: end, FontSize: 10, State: &h.field, Now: h.now, Focus: h.focus,
		Concealed: h.concealed,
	}
}

func (h *fieldHarness) frame() claygo.RenderCommandArray {
	_, _ = h.field.Pointer(h.clay, h.state, theme.Default, h.config()).Apply(&h.editor)
	for _, event := range h.state.Events() {
		if event.Kind == input.FrameEventText {
			h.state.TypeInField("field", &h.editor, event.Text)
		} else if action, ok := input.TextEditingKeymap.Resolve(event); ok {
			h.state.EditField("field", &h.editor, action.Action)
		}
	}
	return h.render(func() {
		claygo.Box(h.clay, claygo.Decl{Layout: claygo.LayoutConfig{
			Sizing: claygo.Sizing{Width: claygo.SizingFixed(h.width), Height: claygo.SizingFixed(30)},
		}}, func() { SearchField(h.clay, h.state, theme.Default, h.config()) })
	})
}

// press, drag and release put the pointer at a position measured in
// characters, so 2.25 is a quarter of the way across the third character.
func (h *fieldHarness) press(characters float32) {
	uibench.MouseButton(h.state, sdl.EVENT_MOUSE_BUTTON_DOWN, uint8(sdl.BUTTON_LEFT), characters*fieldCharacter, 15)
	h.frame()
}

func (h *fieldHarness) drag(characters float32) {
	uibench.MouseMotion(h.state, characters*fieldCharacter, 15)
	h.frame()
}

func (h *fieldHarness) release(characters float32) {
	uibench.MouseButton(h.state, sdl.EVENT_MOUSE_BUTTON_UP, uint8(sdl.BUTTON_LEFT), characters*fieldCharacter, 15)
	h.frame()
}

func (h *fieldHarness) expect(t *testing.T, what string, anchor, cursor int) {
	t.Helper()
	start, end, _ := h.editor.Selection()
	gotAnchor := start
	if h.editor.Cursor() == start {
		gotAnchor = end
	}
	if gotAnchor != anchor || h.editor.Cursor() != cursor {
		t.Fatalf("%s: anchor %d cursor %d, want anchor %d cursor %d", what, gotAnchor, h.editor.Cursor(), anchor, cursor)
	}
}

// The pointer does in a field what it does in a browser's text input: a
// press places the caret at the nearer edge of a character, a drag selects,
// a double-click takes a word without its space and then extends by words,
// a triple-click takes everything, and Shift extends from the anchor.
func TestFieldPointerSelectsLikeATextInput(t *testing.T) {
	harness := newFieldHarness(t, "alpha beta, gamma", 300)

	harness.press(2.25)
	harness.expect(t, "a press in the first half of a character", 2, 2)
	harness.release(2.25)
	harness.now = harness.now.Add(time.Second)
	harness.press(2.75)
	harness.expect(t, "a press in the second half of a character", 3, 3)
	harness.drag(8.75)
	harness.expect(t, "a drag", 3, 9)
	harness.drag(0.25)
	harness.expect(t, "a drag back past the anchor", 3, 0)
	harness.release(0.25)

	harness.now = harness.now.Add(time.Second)
	harness.press(7.25)
	harness.release(7.25)
	harness.now = harness.now.Add(100 * time.Millisecond)
	harness.press(7.25)
	harness.expect(t, "a double-click on a word", 6, 10)
	harness.drag(14.25)
	harness.expect(t, "a double-click dragged into a later word", 6, 17)
	harness.drag(1.25)
	harness.expect(t, "a double-click dragged into an earlier word", 10, 0)
	harness.release(1.25)

	harness.now = harness.now.Add(time.Second)
	for range 2 {
		harness.press(7.25)
		harness.release(7.25)
		harness.now = harness.now.Add(100 * time.Millisecond)
	}
	harness.press(7.25)
	harness.expect(t, "a triple-click", 0, 17)
	harness.release(7.25)

	harness.now = harness.now.Add(time.Second)
	harness.press(5.25)
	harness.expect(t, "a double-click on a space", 5, 5)
	harness.release(5.25)
	harness.now = harness.now.Add(100 * time.Millisecond)
	harness.press(5.25)
	harness.expect(t, "a double-click on a space", 5, 6)
	harness.release(5.25)

	harness.now = harness.now.Add(time.Second)
	harness.press(2.25)
	harness.release(2.25)
	harness.now = harness.now.Add(time.Second)
	uibench.KeyDown(harness.state, sdl.K_LSHIFT, sdl.KMOD_LSHIFT)
	harness.press(8.25)
	harness.expect(t, "a press with Shift", 2, 8)
}

// The caret is drawn over the text, so moving it must not move a glyph, and
// text longer than its field scrolls by the least that keeps the caret in it.
func TestFieldCaretFloatsOverTextAndScrollsItIntoView(t *testing.T) {
	const text = "the quick brown fox jumps over the lazy dog"
	harness := newFieldHarness(t, text, 110)
	geometry := func() (textX, caretX float32, caret bool) {
		t.Helper()
		// The first frame after a change scrolls from the layout before it.
		harness.frame()
		for _, command := range harness.frame().Commands {
			switch command.CommandType {
			case claygo.RenderCommandTypeText:
				if command.RenderData.Text.StringContents.Text == text {
					textX = command.BoundingBox.X
				}
			case claygo.RenderCommandTypeRectangle:
				if command.RenderData.Rectangle.BackgroundColor == theme.Default.InputCaret {
					caretX, caret = command.BoundingBox.X, true
				}
			}
		}
		return textX, caretX, caret
	}

	harness.editor.MoveHome(false)
	textX, caretX, caret := geometry()
	if !caret || textX != 0 || caretX != 0 {
		t.Fatalf("at the start the text is at %v and the caret at %v (drawn %v), want both at 0", textX, caretX, caret)
	}
	harness.editor.SetSelection(5, 5)
	if moved, caretX, _ := geometry(); moved != textX || caretX != 5*fieldCharacter {
		t.Fatalf("moving the caret inside the view put the text at %v and the caret at %v", moved, caretX)
	}
	harness.editor.MoveEnd(false)
	textX, caretX, _ = geometry()
	if want := float32(110 - caretWidth); caretX != want {
		t.Fatalf("at the end the caret is at %v, want it on the field's edge at %v", caretX, want)
	}
	if want := 110 - caretWidth - float32(len(text))*fieldCharacter; textX != want {
		t.Fatalf("at the end the text starts at %v, want %v", textX, want)
	}
	harness.editor.SetSelection(30, 30)
	if moved, _, _ := geometry(); moved != textX {
		t.Fatalf("a caret still in view scrolled the text from %v to %v", textX, moved)
	}
	harness.editor.MoveHome(false)
	if textX, caretX, _ = geometry(); textX != 0 || caretX != 0 {
		t.Fatalf("back at the start the text is at %v and the caret at %v", textX, caretX)
	}
}

type recordedSchedule struct {
	animate bool
	after   time.Duration
}

func (r *recordedSchedule) RequestFrame()                         { r.animate = true }
func (r *recordedSchedule) RequestFrameAfter(delay time.Duration) { r.after = delay }

// The caret is solid after it moves, then blinks, then rests solid, and asks
// for a frame only at each edge of the blink.
func TestFieldCaretBlinksFromItsLastMove(t *testing.T) {
	harness := newFieldHarness(t, "query", 300)
	moved := harness.now
	caretDrawn := harness.caretDrawn
	for _, test := range []struct {
		after time.Duration
		on    bool
		next  time.Duration
	}{
		{0, true, 600 * time.Millisecond},
		{500 * time.Millisecond, true, 100 * time.Millisecond},
		{700 * time.Millisecond, false, 500 * time.Millisecond},
		{1300 * time.Millisecond, true, 500 * time.Millisecond},
		{11 * time.Second, true, 0},
	} {
		harness.now = moved.Add(test.after)
		if on := caretDrawn(); on != test.on {
			t.Errorf("%v after a move the caret is drawn = %v, want %v", test.after, on, test.on)
		}
		var schedule recordedSchedule
		harness.field.Schedule(&schedule)
		if schedule.animate || schedule.after != test.next {
			t.Errorf("%v after a move the next frame is %+v, want one after %v", test.after, schedule, test.next)
		}
	}
	harness.editor.SelectAll()
	if caretDrawn() {
		t.Error("the caret is drawn beside a selection")
	}

	// A field that opens empty has shown nothing yet and must blink all the
	// same.
	empty := newFieldHarness(t, "", 300)
	var first recordedSchedule
	empty.field.Schedule(&first)
	if first.after != 600*time.Millisecond {
		t.Errorf("an empty field's first frame asked for %+v, want its first blink edge", first)
	}
	var schedule recordedSchedule
	harness.field.Schedule(&schedule)
	if schedule != (recordedSchedule{}) {
		t.Errorf("a field with a selection asked for a frame: %+v", schedule)
	}
}

// Selecting must not move a glyph: the text stays one run where it was, and
// the highlight lies behind exactly the selected characters.
func TestFieldSelectionHighlightsBehindOneRunOfText(t *testing.T) {
	const text = "HELLO WORLD"
	harness := newFieldHarness(t, text, 300)
	drawn := func() (runs []claygo.BoundingBox, highlight claygo.BoundingBox) {
		for _, command := range harness.frame().Commands {
			switch command.CommandType {
			case claygo.RenderCommandTypeText:
				if command.RenderData.Text.StringContents.Text != text {
					t.Fatalf("the text was drawn in pieces: %q", command.RenderData.Text.StringContents.Text)
				}
				runs = append(runs, command.BoundingBox)
			case claygo.RenderCommandTypeRectangle:
				if command.RenderData.Rectangle.BackgroundColor == theme.Default.SurfaceSelected {
					highlight = command.BoundingBox
				}
			}
		}
		return runs, highlight
	}
	before, _ := drawn()
	harness.editor.SetSelection(7, 10)
	after, highlight := drawn()
	if len(before) != 1 || len(after) != 1 || before[0] != after[0] {
		t.Fatalf("selecting moved the text from %+v to %+v", before, after)
	}
	if highlight.X != 7*fieldCharacter || highlight.Width != 3*fieldCharacter {
		t.Fatalf("the highlight covers %v to %v, want characters 7 to 10", highlight.X, highlight.X+highlight.Width)
	}
}

// A concealed field draws a bullet for each character and a double-click
// selects all of it, so neither the screen nor the pointer shows where a
// word of the secret ends.
func TestConcealedFieldDrawsBulletsAndSelectsWhole(t *testing.T) {
	harness := newFieldHarness(t, "open sesame", 300)
	harness.concealed = true
	for _, command := range harness.frame().Commands {
		if command.CommandType != claygo.RenderCommandTypeText {
			continue
		}
		if drawn := command.RenderData.Text.StringContents.Text; drawn != strings.Repeat("•", 11) {
			t.Fatalf("a concealed field drew %q", drawn)
		}
	}
	harness.press(2.25)
	harness.release(2.25)
	harness.now = harness.now.Add(100 * time.Millisecond)
	harness.press(2.25)
	harness.expect(t, "a double-click on a concealed field", 0, 11)
}

// pressOutside presses below the field's box, which is 30 tall, where
// nothing is registered.
func (h *fieldHarness) pressOutside() {
	uibench.MouseButton(h.state, sdl.EVENT_MOUSE_BUTTON_DOWN, uint8(sdl.BUTTON_LEFT), 10, 60)
	h.frame()
	uibench.MouseButton(h.state, sdl.EVENT_MOUSE_BUTTON_UP, uint8(sdl.BUTTON_LEFT), 10, 60)
	h.frame()
}

// Focus is one rule for every field: a press on a field focuses it and a
// press outside takes focus away, the field's policy adds how else it comes
// by focus, and only a focused field in a focused window takes the keys and
// draws a caret.
func TestFieldFocusFollowsItsPolicy(t *testing.T) {
	t.Run("a press", func(t *testing.T) {
		harness := newFieldHarnessWith(t, "query", 300, 0)
		if harness.state.Focus() != "" || harness.caretDrawn() {
			t.Fatal("a field with no policy was focused before anything pressed it")
		}
		uibench.TextInput(harness.state, "x")
		harness.frame()
		if harness.state.Focus() != "" || harness.editor.Text() != "query" {
			t.Fatalf("typing reached a field that did not ask for it: %q", harness.editor.Text())
		}
		harness.press(2.25)
		harness.release(2.25)
		if !harness.state.Focused("field") || !harness.caretDrawn() {
			t.Fatal("a press on the field did not focus it")
		}
		uibench.KeyDown(harness.state, sdl.K_BACKSPACE, sdl.KMOD_NONE)
		harness.frame()
		if harness.editor.Text() != "qery" {
			t.Fatalf("Backspace in the focused field left %q", harness.editor.Text())
		}
		harness.pressOutside()
		if harness.state.Focus() != "" || harness.caretDrawn() {
			t.Fatal("a press outside the field left it focused")
		}
		uibench.KeyDown(harness.state, sdl.K_BACKSPACE, sdl.KMOD_NONE)
		harness.frame()
		if harness.editor.Text() != "qery" {
			t.Fatalf("Backspace edited a field without focus: %q", harness.editor.Text())
		}
	})
	t.Run("on open", func(t *testing.T) {
		harness := newFieldHarnessWith(t, "query", 300, input.FocusOnOpen)
		if !harness.state.Focused("field") || !harness.caretDrawn() {
			t.Fatal("a field focused on open was not")
		}
		harness.pressOutside()
		if harness.state.Focus() != "" {
			t.Fatal("a field focused on open kept focus it was not asked to keep")
		}
		harness.frame()
		if harness.state.Focus() != "" {
			t.Fatal("focus on open applied again after the window had opened")
		}
	})
	t.Run("on typing", func(t *testing.T) {
		harness := newFieldHarnessWith(t, "query", 300, input.FocusOnType)
		if harness.state.Focus() != "" {
			t.Fatal("a field focused by typing was focused before any")
		}
		// Text the application keeps from the field, as a dialog over it
		// does, focuses nothing.
		uibench.TextInput(harness.state, "x")
		harness.render(func() { SearchField(harness.clay, harness.state, theme.Default, harness.config()) })
		if harness.state.Focus() != "" {
			t.Fatal("text the field was never given focused it")
		}
		uibench.TextInput(harness.state, "x")
		if !harness.caretDrawn() || !harness.state.Focused("field") || harness.editor.Text() != "queryx" {
			t.Fatalf("typing did not focus the field that asked for it: %q", harness.editor.Text())
		}
		harness.pressOutside()
		if harness.state.Focus() != "" {
			t.Fatal("a press outside left the field focused")
		}
	})
	t.Run("kept", func(t *testing.T) {
		harness := newFieldHarness(t, "query", 300)
		harness.pressOutside()
		if !harness.state.Focused("field") || !harness.caretDrawn() {
			t.Fatal("a press outside took focus from a field that keeps it")
		}
		harness.state.Blur()
		if harness.state.Focus() != "" || harness.caretDrawn() {
			t.Fatal("the application could not take focus from a field that keeps it")
		}
	})
	t.Run("the window and the field", func(t *testing.T) {
		harness := newFieldHarness(t, "query", 300)
		uibench.WindowEvent(harness.state, sdl.EVENT_WINDOW_FOCUS_LOST)
		if harness.caretDrawn() {
			t.Fatal("a window without keyboard focus drew a caret")
		}
		uibench.WindowEvent(harness.state, sdl.EVENT_WINDOW_FOCUS_GAINED)
		if !harness.caretDrawn() {
			t.Fatal("the caret did not come back with the window's focus")
		}
		// A focused field that is no longer drawn has gone, and focus with it.
		harness.render(func() {})
		if harness.state.Focus() != "" {
			t.Fatalf("focus stayed on %q after its field was gone", harness.state.Focus())
		}
	})
}

// The selection a field settles on becomes the primary selection, and a
// middle click pastes the primary selection where it lands: over the
// selection when it lands inside it, else at the pointer.
func TestFieldPublishesItsSelectionAndPastesTheMiddleClick(t *testing.T) {
	primary := "elsewhere"
	h := newFieldHarnessWith(t, "hello world", 200, input.FocusKept)
	h.state.SetClipboard(input.Clipboard{
		ReadPrimary:  func() (string, error) { return primary, nil },
		WritePrimary: func(value string) error { primary = value; return nil },
		WithdrawPrimary: func(value string) error {
			if primary == value {
				primary = ""
			}
			return nil
		},
	})
	middle := func(characters float32) {
		uibench.MouseButton(h.state, sdl.EVENT_MOUSE_BUTTON_DOWN, uint8(sdl.BUTTON_MIDDLE), characters*fieldCharacter, 15)
		uibench.MouseButton(h.state, sdl.EVENT_MOUSE_BUTTON_UP, uint8(sdl.BUTTON_MIDDLE), characters*fieldCharacter, 15)
		h.frame()
	}

	// A middle click pastes into a field that had no focus and gives it focus.
	middle(5)
	if h.editor.Text() != "helloelsewhere world" || !h.state.Focused("field") {
		t.Fatalf("after the middle click: %q, focused %v", h.editor.Text(), h.state.Focused("field"))
	}

	h.editor.SetText("hello world")
	h.press(6)
	h.drag(11)
	if primary != "elsewhere" {
		t.Fatalf("published %q while the drag was under way", primary)
	}
	h.release(11)
	h.frame()
	if primary != "world" {
		t.Fatalf("primary selection %q after the drag, want the selected word", primary)
	}

	// Landing inside the selection replaces it.
	primary = "there"
	middle(8)
	if h.editor.Text() != "hello there" {
		t.Fatalf("a middle click inside the selection left %q", h.editor.Text())
	}

	// The keys select, and an emptied selection withdraws what the field
	// published.
	shiftLeft := func() {
		uibench.KeyDown(h.state, sdl.K_LEFT, sdl.KMOD_LSHIFT)
		var up sdl.Event
		*(*sdl.KeyboardEvent)(unsafe.Pointer(&up)) = sdl.KeyboardEvent{Type: sdl.EVENT_KEY_UP, Key: sdl.K_LSHIFT}
		h.state.Handle(&up)
		h.frame()
	}
	h.editor.SetSelection(5, 5)
	shiftLeft()
	if primary != "o" {
		t.Fatalf("Shift+Left published %q", primary)
	}
	h.editor.SetSelection(5, 5)
	h.frame()
	if primary != "" {
		t.Fatalf("an emptied selection left %q as the primary selection", primary)
	}

	h.concealed = true
	shiftLeft()
	if primary != "" {
		t.Fatalf("a concealed field published %q", primary)
	}
}

// What a field does with events that arrive in one batch, and with the
// primary selection: a press, drag and release before a frame select from
// the press to the release; only a selection the user made is published,
// and a drag publishes even text it published before; an emptied selection
// is withdrawn only while it is still the primary one; and a middle click
// pastes where it landed, ignores a selection the field was not showing,
// folds line breaks, and places the caret even with nothing to paste.
func TestFieldOnBatchedEventsAndThePrimarySelection(t *testing.T) {
	primary := "elsewhere"
	h := newFieldHarness(t, "hello world", 200)
	h.state.SetClipboard(input.Clipboard{
		ReadPrimary:  func() (string, error) { return primary, nil },
		WritePrimary: func(value string) error { primary = value; return nil },
		WithdrawPrimary: func(value string) error {
			if primary == value {
				primary = ""
			}
			return nil
		},
	})
	left, middle := uint8(sdl.BUTTON_LEFT), uint8(sdl.BUTTON_MIDDLE)
	at := func(characters float32) float32 { return characters * fieldCharacter }
	click := func(button uint8, characters float32) {
		uibench.MouseButton(h.state, sdl.EVENT_MOUSE_BUTTON_DOWN, button, at(characters), 15)
		uibench.MouseButton(h.state, sdl.EVENT_MOUSE_BUTTON_UP, button, at(characters), 15)
	}
	later := func() { h.now = h.now.Add(time.Second) }

	if h.state.Cursor() != input.CursorDefault {
		t.Fatalf("cursor %d before the pointer is over the field", h.state.Cursor())
	}
	uibench.MouseMotion(h.state, at(2), 15)
	h.frame()
	if h.state.Cursor() != input.CursorText {
		t.Fatalf("cursor %d over the field, want the I-beam", h.state.Cursor())
	}

	uibench.MouseButton(h.state, sdl.EVENT_MOUSE_BUTTON_DOWN, left, at(1.25), 15)
	uibench.MouseMotion(h.state, at(5.25), 15)
	uibench.MouseButton(h.state, sdl.EVENT_MOUSE_BUTTON_UP, left, at(8.25), 15)
	h.frame()
	h.expect(t, "a press, drag and release in one batch", 1, 8)
	if primary != "ello wo" {
		t.Fatalf("primary selection %q after the drag, want what it selected", primary)
	}

	primary = "elsewhere"
	h.editor.SetSelection(0, 5)
	h.frame()
	if primary != "elsewhere" {
		t.Fatalf("a selection the application made was published as %q", primary)
	}
	uibench.KeyDown(h.state, sdl.K_RIGHT, sdl.KMOD_LSHIFT)
	var shiftUp sdl.Event
	*(*sdl.KeyboardEvent)(unsafe.Pointer(&shiftUp)) = sdl.KeyboardEvent{Type: sdl.EVENT_KEY_UP, Key: sdl.K_LSHIFT}
	h.state.Handle(&shiftUp)
	h.frame()
	if primary != "hello " {
		t.Fatalf("a selection the keys made published %q", primary)
	}
	primary = "terminal"
	h.editor.SetSelection(3, 3)
	h.frame()
	if primary != "terminal" {
		t.Fatalf("emptying the selection took back another application's %q", primary)
	}

	for range 2 {
		later()
		h.press(6.25)
		h.drag(11)
		h.release(11)
		if primary != "world" {
			t.Fatalf("a drag over world published %q", primary)
		}
		primary = "terminal"
	}

	later()
	primary = "a\nb\n"
	h.editor.SetSelection(11, 11)
	click(middle, 5.25)
	uibench.MouseMotion(h.state, at(1), 15)
	h.frame()
	if h.editor.Text() != "helloa b world" {
		t.Fatalf("a middle click pasted to %q, want a b where it landed, on one line", h.editor.Text())
	}

	later()
	primary = ""
	click(middle, 2.25)
	h.frame()
	h.expect(t, "a middle click with nothing to paste", 2, 2)

	// Another field takes focus; this one keeps its selection undrawn.
	later()
	h.editor.SetText("hello world")
	h.editor.SetSelection(6, 11)
	h.state.Blur()
	h.frame()
	primary = "X"
	click(middle, 8.25)
	h.frame()
	if h.editor.Text() != "hello woXrld" {
		t.Fatalf("a middle click on a selection the field was not showing gave %q", h.editor.Text())
	}
}
