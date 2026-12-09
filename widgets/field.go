package widgets

import (
	"cmp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/input"
	"github.com/befabri/claygo-ui/textedit"
	"github.com/befabri/claygo-ui/textutil"
	"github.com/befabri/claygo-ui/theme"
)

// Caret and press timing. docs/text-input.md says where each comes from.
const (
	// caretPhase is how long the caret stays on, and then off: solid for one
	// phase after it last moved, then blinking.
	caretPhase = 600 * time.Millisecond
	// caretRest is how long the caret blinks without input before it stays on.
	caretRest  = 10 * time.Second
	caretWidth = 1.5
	// multiPress bounds the time and travel between presses that count as a
	// double or triple click. A field counts presses by these GTK defaults,
	// as docs/text-input.md specifies, rather than by input.State's
	// ClickCount, which is SDL's rule.
	multiPress       = 400 * time.Millisecond
	multiPressTravel = 5
)

// FieldState is what a text field keeps between frames: how far its text has
// scrolled, the pointer selection in progress, and when its caret last had a
// reason to be solid. The application showing a field owns its state; the
// zero value is ready.
type FieldState struct {
	scroll float32

	dragging bool
	// outside is set while a drag has left the field's ends, which is when
	// the text scrolls under it on every frame.
	outside    bool
	presses    int
	pressedAt  time.Time
	pressPoint claygo.Vector2
	// origin is what the drag started on: a point for one press, a word for
	// two, the whole text for three.
	originStart, originEnd int

	// published is the selection the field last made the primary one, as
	// the state's write publishedAt, and settle is set by a drag, after
	// which the selection is published even when it is the same text
	// again: another application may have taken the primary selection
	// since.
	published   string
	publishedAt uint64
	settle      bool

	shown    fieldShown
	drawnAt  time.Time
	touched  time.Time
	blinking bool
}

// fieldShown is what a field last drew, to tell when its caret has moved or
// has just appeared.
type fieldShown struct {
	value, composition string
	cursor, start, end int
	focused            bool
}

// FrameScheduler is the part of a runtime frame a field needs to stay drawn.
type FrameScheduler interface {
	RequestFrame()
	RequestFrameAfter(time.Duration)
}

// Schedule asks frame for the field's next frame: at once while a drag runs
// past an end of the field, otherwise at the caret's next blink edge. Call it
// after drawing the field.
func (s *FieldState) Schedule(frame FrameScheduler) {
	if s.dragging && s.outside {
		frame.RequestFrame()
		return
	}
	if !s.blinking || s.touched.IsZero() {
		return
	}
	if elapsed := s.drawnAt.Sub(s.touched); elapsed < caretRest {
		frame.RequestFrameAfter(caretPhase - elapsed%caretPhase)
	}
}

// FieldPointer is what the pointer does to a field's text in a frame, in
// characters of its config's Value, for Apply to make in the field's
// editor.
type FieldPointer struct {
	// selecting is set while a press on the field is held, and in the frame
	// it is let go: the selection runs from anchor to cursor.
	selecting bool
	// pasting is set by a middle click, which pastes paste, the primary
	// selection, over anchor to cursor: the selection when the click landed
	// on it, else a caret at the click.
	pasting bool
	paste   string
	// err is why the primary selection could not be read.
	err error

	anchor, cursor int
}

// Apply makes the pointer's change in editor, whose text is the field's
// Value. It reports whether the editor's text changed, for an application
// that filters as the text changes, and why the primary selection could
// not be read, for it to report as it reports a clipboard that fails.
func (p FieldPointer) Apply(editor *textedit.Editor) (edited bool, err error) {
	if !p.selecting && !p.pasting {
		return false, p.err
	}
	before := editor.Text()
	editor.SetSelection(p.anchor, p.cursor)
	if p.pasting {
		editor.Paste(textutil.PastedLine(p.paste, textedit.MaximumRunes))
	}
	return editor.Text() != before, p.err
}

// Pointer returns what the pointer does to the field this frame, using the
// layout of the frame before: the selection a held press drags out, or the
// paste of a middle click. It reports neither when clay is nil. Call it
// before the frame's keys are applied, so what is typed lands where the
// pointer put the caret.
func (s *FieldState) Pointer(clay *claygo.Context, state *input.State, visual theme.Theme, config SearchFieldConfig) FieldPointer {
	if clay == nil || config.ID == "" {
		s.dragging, s.outside = false, false
		return FieldPointer{}
	}
	if at, clicked := state.MiddleClick(config.ID); clicked {
		s.dragging, s.outside = false, false
		return s.middlePaste(clay, state, visual, config, at)
	}
	point, held := state.DragPoint(config.ID)
	if !held || state.PressStarted(config.ID) {
		s.dragging, s.outside = false, false
	}
	if !held {
		return FieldPointer{}
	}
	anchor, cursor, selecting := s.drag(clay, state, visual, config, point)
	// A press let go since the last frame ends its drag here, at the point
	// it was let go, and the selection it made settles.
	if !state.Dragging(config.ID) {
		s.dragging, s.outside = false, false
	}
	return FieldPointer{selecting: selecting, anchor: anchor, cursor: cursor}
}

// middlePaste places the paste of a middle click let go at at: over the
// selection when the click lands on its drawn text, else at the boundary
// nearest the click. A selection the field was not showing, which it keeps
// while another field has focus, is not one the click can land on. With
// nothing to paste the click still places the caret.
func (s *FieldState) middlePaste(clay *claygo.Context, state *input.State, visual theme.Theme, config SearchFieldConfig, at claygo.Vector2) FieldPointer {
	paste, err := state.ReadPrimarySelection()
	if err != nil {
		return FieldPointer{err: err}
	}
	shown := config.shown()
	data := clay.GetElementData(claygo.GetElementID(fieldValueID(config.ID)))
	if !data.Found {
		return FieldPointer{}
	}
	text := []rune(shown.Value)
	style := fieldTextConfig(visual, shown)
	x := at.X - data.BoundingBox.X + s.scroll
	boundary, _ := fieldIndexAt(state, style, text, x)
	start := clampInt(config.SelectionStart, 0, len(text))
	end := clampInt(config.SelectionEnd, start, len(text))
	s.touched = config.Now
	width := func(count int) float32 { return state.TextWidth(string(text[:count]), style) }
	if paste != "" && s.shown.focused && start < end && x >= width(start) && x < width(end) {
		return FieldPointer{pasting: true, paste: paste, anchor: start, cursor: end}
	}
	return FieldPointer{pasting: paste != "", selecting: paste == "", paste: paste, anchor: boundary, cursor: boundary}
}

// drag returns the selection a press held at pointer asks for, as an anchor
// and a cursor.
func (s *FieldState) drag(clay *claygo.Context, state *input.State, visual theme.Theme, config SearchFieldConfig, pointer claygo.Vector2) (anchor, cursor int, held bool) {
	config = config.shown()
	data := clay.GetElementData(claygo.GetElementID(fieldValueID(config.ID)))
	if !data.Found {
		return 0, 0, false
	}
	text := []rune(config.Value)
	box := data.BoundingBox
	boundary, under := fieldIndexAt(state, fieldTextConfig(visual, config), text, pointer.X-box.X+s.scroll)
	if !s.dragging {
		s.dragging = true
		s.settle = true
		// The press is counted, and anchors, where the button went down,
		// which may be behind the pointer by the time the frame sees it.
		pressed, _ := state.PressPoint(config.ID)
		pressedAt, pressedUnder := fieldIndexAt(state, fieldTextConfig(visual, config), text, pressed.X-box.X+s.scroll)
		travelX, travelY := pressed.X-s.pressPoint.X, pressed.Y-s.pressPoint.Y
		repeated := s.presses > 0 && config.Now.Sub(s.pressedAt) <= multiPress &&
			travelX*travelX+travelY*travelY <= multiPressTravel*multiPressTravel
		if repeated {
			s.presses = min(s.presses+1, 3)
		} else {
			s.presses = 1
		}
		// Presses that came in one batch, a double click on a slow frame,
		// are one press here and count for all of them.
		s.presses = min(s.presses+max(state.PressesBegun(config.ID)-1, 0), 3)
		s.pressedAt, s.pressPoint, s.touched = config.Now, pressed, config.Now
		switch {
		case s.presses == 2:
			s.originStart, s.originEnd = textedit.WordBounds(text, pressedUnder)
		case s.presses == 3:
			s.originStart, s.originEnd = 0, len(text)
		case state.PressModifiers(config.ID)&sdl.KMOD_SHIFT != 0:
			held := config.Cursor
			if config.SelectionStart != config.SelectionEnd {
				held = config.SelectionStart + config.SelectionEnd - config.Cursor
			}
			held = clampInt(held, 0, len(text))
			s.originStart, s.originEnd = held, held
		default:
			s.originStart, s.originEnd = pressedAt, pressedAt
		}
	}
	s.outside = pointer.X < box.X || pointer.X > box.X+box.Width
	switch s.presses {
	case 3:
		return 0, len(text), true
	case 2:
		start, end := textedit.WordBounds(text, under)
		switch {
		case start < s.originStart:
			return s.originEnd, start, true
		case end > s.originEnd:
			return s.originStart, end, true
		}
		return s.originStart, s.originEnd, true
	}
	return s.originStart, boundary, true
}

// publish makes the field's selection the primary selection once it
// settles, which is when no drag is under way, and withdraws what it
// published when the selection empties, unless another selection has
// replaced it since. A field that is not focused keeps what it published,
// and a concealed field never publishes. Failures are not reported: the
// primary selection is a convenience the next selection retries.
func (s *FieldState) publish(state *input.State, config SearchFieldConfig, focused bool) {
	if config.Concealed {
		// A field concealed again takes back what it published revealed.
		s.Withdraw(state)
		return
	}
	if !focused || s.dragging {
		return
	}
	text := []rune(config.Value)
	start := clampInt(config.SelectionStart, 0, len(text))
	end := clampInt(config.SelectionEnd, start, len(text))
	selected := string(text[start:end])
	// Only a selection the user made is published: one a drag settled on,
	// or one the keys made. A selection the application set, a search's
	// seed for one, is not.
	settled := s.settle
	s.settle = false
	switch {
	case selected == "":
		s.Withdraw(state)
	case settled || state.FieldEdited(config.ID) && selected != s.published:
		if state.WritePrimarySelection(selected) == nil {
			s.published, s.publishedAt = selected, state.PrimaryWrites()
		}
	}
}

// Withdraw takes back the selection the field published, unless another
// selection has replaced it since, another field's of the same text
// included: for a field whose text goes away, a passphrase prompt's when it
// closes, which must not leave its text to be pasted. It runs during
// layout, so it does not read the selection back from another application:
// on Wayland SDL clears only a selection that is still its own, and only on
// X11 is it read back first (see the runtime's withdrawPrimarySelection).
func (s *FieldState) Withdraw(state *input.State) {
	if s.published == "" {
		return
	}
	_ = state.WithdrawPrimarySelection(s.published, s.publishedAt)
	s.published = ""
}

// observe restarts the caret's solid phase when what the field shows changed,
// and starts it on the field's first frame, so a field that opens empty
// blinks before anything is typed.
func (s *FieldState) observe(config SearchFieldConfig, focused bool) {
	shown := fieldShown{
		value: config.Value, composition: config.Composition,
		cursor: config.Cursor, start: config.SelectionStart, end: config.SelectionEnd,
		focused: focused,
	}
	if shown != s.shown || s.touched.IsZero() {
		s.shown, s.touched = shown, config.Now
	}
	s.drawnAt = config.Now
}

// caretOn reports whether the blink shows the caret at now. A field drawn
// without a clock has a steady caret.
func (s *FieldState) caretOn(now time.Time) bool {
	if now.IsZero() || s.touched.IsZero() {
		return true
	}
	elapsed := now.Sub(s.touched)
	return elapsed >= caretRest || (elapsed/caretPhase)%2 == 0
}

// reveal scrolls by the least that brings the caret into a viewport of the
// given width, and pulls the text back so no gap follows it while it still
// overflows. A viewport not laid out yet leaves the scroll alone.
func (s *FieldState) reveal(caret, text, viewport float32) {
	if viewport <= 0 {
		return
	}
	if caret-s.scroll > viewport-caretWidth {
		s.scroll = caret - viewport + caretWidth
	}
	if caret < s.scroll {
		s.scroll = caret
	}
	s.scroll = max(min(s.scroll, text+caretWidth-viewport), 0)
}

// concealedRune stands for each character of a concealed field.
const concealedRune = "•"

// shown returns config with the text the field draws: a concealed field's
// value and composition become one bullet per character, so what is measured
// and what the pointer lands on are bullets too. A double-click then finds
// one run from end to end and selects everything.
func (config SearchFieldConfig) shown() SearchFieldConfig {
	if config.Concealed {
		config.Value = strings.Repeat(concealedRune, utf8.RuneCountInString(config.Value))
		config.Composition = strings.Repeat(concealedRune, utf8.RuneCountInString(config.Composition))
	}
	return config
}

func fieldValueID(id string) string { return id + "-value" }

// FieldCaretID is the element a field with the given ID draws its caret as,
// which exists only on frames where the caret shows.
func FieldCaretID(id string) string { return id + "-caret" }

func fieldTextConfig(visual theme.Theme, config SearchFieldConfig) claygo.TextElementConfig {
	font := visual.FontRegular
	if config.Mono {
		font = visual.FontMono
	}
	return claygo.TextElementConfig{
		TextColor: visual.InputText, FontID: font, FontSize: cmp.Or(config.FontSize, visual.Type.Lead),
		WrapMode: claygo.TextWrapNone,
	}
}

// fieldIndexAt returns the character boundary nearest to x, measured from the
// start of text, and the index of the character x falls on. A boundary takes
// the pointer from half-way across the character before it.
func fieldIndexAt(state *input.State, style claygo.TextElementConfig, text []rune, x float32) (boundary, under int) {
	if len(text) == 0 || x <= 0 {
		return 0, 0
	}
	width := func(count int) float32 { return state.TextWidth(string(text[:count]), style) }
	// The last boundary at or before x.
	low, high := 0, len(text)
	for low < high {
		middle := (low + high + 1) / 2
		if width(middle) <= x {
			low = middle
		} else {
			high = middle - 1
		}
	}
	if low == len(text) {
		return low, low - 1
	}
	left, right := width(low), width(low+1)
	if x-left >= (right-left)/2 {
		return low + 1, low
	}
	return low, low
}

// fieldValue draws a field's text in a viewport that scrolls with the caret.
// The text is one run however the caret and the selection move, because a run
// split at either would lose the kerning across the split and shift its
// glyphs. So the selection is a highlight behind the text and the caret a bar
// over it, layers stacked back to front at measured positions.
func fieldValue(clay *claygo.Context, state *input.State, visual theme.Theme, config SearchFieldConfig) {
	field := config.State
	if field == nil {
		field = &FieldState{}
	}
	// A field the user can focus shows its caret, its selection and the
	// window's composition only while it holds focus; a picture of a field
	// shows what it was given.
	focused := true
	if config.State != nil {
		focused = state.Focused(config.ID)
		config.Composition = ""
		if focused {
			config.Composition = state.Composition()
		}
		field.publish(state, config, focused)
	}
	config = config.shown()
	style := fieldTextConfig(visual, config)
	text := []rune(config.Value)
	cursor := clampInt(config.Cursor, 0, len(text))
	start := clampInt(config.SelectionStart, 0, len(text))
	end := clampInt(config.SelectionEnd, start, len(text))
	composing := config.Composition != ""
	// A composition replaces the selection, so none is drawn beside one.
	selected := start != end && !composing && focused
	field.observe(config, focused)

	width := func(count int) float32 { return state.TextWidth(string(text[:count]), style) }
	composed := state.TextWidth(config.Composition, style)
	caret := width(cursor) + composed
	id := fieldValueID(config.ID)
	if config.ID != "" {
		if data := clay.GetElementData(claygo.GetElementID(id)); data.Found {
			field.reveal(caret, width(len(text))+composed, data.BoundingBox.Width)
		}
	}
	field.blinking = focused && state.WindowFocused() && !config.HideCaret && !selected
	write := func(value string, color claygo.Color) {
		if value == "" {
			return
		}
		run := style
		run.TextColor = color
		claygo.Text(clay, value, run)
	}
	// The viewport stacks its layers back to front, each a run from the
	// left of the text, and scrolls them all together.
	decl := claygo.Decl{
		Layout: claygo.LayoutConfig{
			Sizing:          claygo.Sizing{Width: claygo.SizingGrow(), Height: claygo.SizingGrow()},
			ChildAlignment:  claygo.ChildAlignment{Y: claygo.AlignYCenter},
			LayoutDirection: claygo.BackToFront,
		},
		Clip: claygo.ClipElementConfig{Horizontal: true, ChildOffset: claygo.Vector2{X: -field.scroll}},
	}
	// layer places a box x from the start of the text.
	layer := func(x float32, box func()) {
		claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{ChildAlignment: claygo.ChildAlignment{Y: claygo.AlignYCenter}}}, func() {
			if x > 0 {
				claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(x)}}}, nil)
			}
			box()
		})
	}
	content := func() {
		if selected {
			from, to := width(start), width(end)
			layer(from, func() {
				claygo.Box(clay, claygo.Decl{
					Layout:          claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(to - from), Height: claygo.SizingFixed(float32(style.FontSize) + 7)}},
					BackgroundColor: visual.SurfaceSelected,
					CornerRadius:    claygo.UniformCornerRadius(2),
				}, nil)
			})
		}
		layer(0, func() {
			switch {
			case config.Empty && !composing:
				write(config.Placeholder, visual.InputPlaceholder)
			case !composing:
				write(config.Value, visual.InputText)
			default:
				write(string(text[:cursor]), visual.InputText)
				write(config.Composition, config.PrefixColor)
				write(string(text[cursor:]), visual.InputText)
			}
		})
		if field.blinking && field.caretOn(config.Now) {
			bar := claygo.Decl{
				Layout:          claygo.LayoutConfig{Sizing: claygo.Sizing{Width: claygo.SizingFixed(caretWidth), Height: claygo.SizingFixed(float32(style.FontSize) + 4)}},
				BackgroundColor: visual.InputCaret,
			}
			layer(caret, func() {
				if config.ID == "" {
					claygo.Box(clay, bar, nil)
				} else {
					claygo.BoxID(clay, FieldCaretID(config.ID), bar, nil)
				}
			})
		}
	}
	if config.ID == "" {
		claygo.Box(clay, decl, content)
	} else {
		claygo.BoxID(clay, id, decl, content)
	}
	if config.Result != "" {
		claygo.Text(clay, config.Result, claygo.TextElementConfig{
			TextColor: config.PrefixColor, FontID: visual.FontMonoBold, FontSize: style.FontSize, WrapMode: claygo.TextWrapNone,
		})
	}
}
