package input

// FocusPolicy says how a text field comes by focus beyond the rule every
// field follows: a press on a field focuses it, and a press outside every
// field leaves none focused. A field states its policy where it is drawn and
// the policies combine.
type FocusPolicy uint8

const (
	// FocusOnOpen gives the field focus when the window opens.
	FocusOnOpen FocusPolicy = 1 << iota
	// FocusOnType gives the field focus when typing arrives while no field
	// has it: text given to it with TypeInField, or a composition under way
	// as it is drawn. A field beneath a dialog that has the keys must not
	// state it, or it claims the dialog's composition.
	FocusOnType
	// FocusKept lets the field keep focus through a press outside every
	// field. A press on another field still takes it, and so can the
	// application.
	FocusKept
)

type focusField struct {
	id     string
	policy FocusPolicy
}

// focus is a window's focused field and what decides it.
type focus struct {
	current string
	// fields are the fields the last frame drew, which are the ones a press
	// or typing can focus; drawing collects the frame being laid out.
	fields, drawing []focusField
	// opened is set once a frame has been laid out, after which FocusOnOpen
	// no longer applies.
	opened        bool
	windowBlurred bool
}

// RegisterField marks id as a text field for the frame being laid out, with
// the policy by which it takes focus. A field with no ID cannot be focused.
func (s *State) RegisterField(id string, policy FocusPolicy) {
	if id == "" {
		return
	}
	s.focusing.drawing = append(s.focusing.drawing, focusField{id: id, policy: policy})
	if s.focusing.current != "" {
		return
	}
	// A composition is no event the application could give a field, so a
	// FocusOnType field claims it here.
	opens := policy&FocusOnOpen != 0 && !s.focusing.opened
	composes := policy&FocusOnType != 0 && s.composition != ""
	if opens || composes {
		s.focusing.current = id
	}
}

// Focus returns the focused field, or "" when no field has focus.
func (s *State) Focus() string { return s.focusing.current }

// Focused reports whether id is the focused field.
func (s *State) Focused(id string) bool { return id != "" && s.focusing.current == id }

// SetFocus gives id focus for the application's own reasons: a key that
// enters a field, or an edit the application started itself.
func (s *State) SetFocus(id string) { s.focusing.current = id }

// Blur leaves no field focused, for a key that ends an edit or dismisses a
// search.
func (s *State) Blur() { s.focusing.current = "" }

// WindowFocused reports whether the window has keyboard focus, without which
// a focused field does not draw its caret.
func (s *State) WindowFocused() bool { return !s.focusing.windowBlurred }

func (f *focus) policy(id string) (FocusPolicy, bool) {
	for _, field := range f.fields {
		if field.id == id {
			return field.policy, true
		}
	}
	return 0, false
}

// endFrame adopts the fields the frame drew. A focused field that was not
// among them has gone, and focus with it.
func (f *focus) endFrame() {
	f.fields, f.drawing = f.drawing, f.fields[:0]
	f.opened = true
	if _, drawn := f.policy(f.current); !drawn {
		f.current = ""
	}
}

// press applies a primary press on target: a field takes focus, and anything
// else takes it away unless the focused field keeps it.
func (f *focus) press(target string) {
	if _, field := f.policy(target); field {
		f.current = target
		return
	}
	if policy, _ := f.policy(f.current); policy&FocusKept == 0 {
		f.current = ""
	}
}

// pasteInto gives a field a middle click pastes into focus; a middle click
// anywhere else changes nothing.
func (f *focus) pasteInto(target string) {
	if _, field := f.policy(target); field {
		f.current = target
	}
}

// takesTyping reports whether typed text is id's to take: id is focused, or
// no field is and id asked for focus on typing, which it is then given.
func (f *focus) takesTyping(id string) bool {
	if f.current == "" {
		if policy, _ := f.policy(id); policy&FocusOnType != 0 {
			f.current = id
		}
	}
	return id != "" && f.current == id
}
