package input

import (
	"github.com/befabri/claygo-ui/textedit"
	"github.com/befabri/claygo-ui/textutil"
)

// Clipboard is the system clipboard as a window reaches it, and the primary
// selection beside it: the text last selected, which a middle click pastes
// on Linux. Any function may be nil, and a State given none copies and
// pastes nothing.
type Clipboard struct {
	Read  func() (string, error)
	Write func(string) error

	ReadPrimary  func() (string, error)
	WritePrimary func(string) error
	// WithdrawPrimary clears the primary selection if it still holds text,
	// which this application published, leaving one published since in
	// place.
	WithdrawPrimary func(text string) error
}

// SetClipboard gives the state the clipboard its fields copy, cut and paste
// with.
func (s *State) SetClipboard(clipboard Clipboard) { s.clipboard = clipboard }

// WriteClipboard copies text to the clipboard, for a view that copies
// outside a field.
func (s *State) WriteClipboard(text string) error { return write(s.clipboard.Write, text) }

// ReadClipboard returns the clipboard's text, or "" when there is none.
func (s *State) ReadClipboard() (string, error) { return read(s.clipboard.Read) }

// WritePrimarySelection makes text the primary selection, as selecting it
// does in other Linux applications.
func (s *State) WritePrimarySelection(text string) error {
	if s.clipboard.WritePrimary == nil {
		return nil
	}
	if err := s.clipboard.WritePrimary(text); err != nil {
		return err
	}
	s.primaryWrites++
	return nil
}

// PrimaryWrites counts the primary selections written through the state,
// so one that a field published can be told from any written since, even
// of the same text.
func (s *State) PrimaryWrites() uint64 { return s.primaryWrites }

// ReadPrimarySelection returns the primary selection's text, for a middle
// click that pastes it.
func (s *State) ReadPrimarySelection() (string, error) { return read(s.clipboard.ReadPrimary) }

// WithdrawPrimarySelection clears the primary selection if it still holds
// text, which this state wrote as the write PrimaryWrites counted at
// written, leaving one published since, here or by another application, in
// place. On Wayland it does not wait on another application, so a frame can
// call it; on X11 the runtime reads the selection back first, which waits
// up to a second on another holder.
func (s *State) WithdrawPrimarySelection(text string, written uint64) error {
	if text == "" || written != s.primaryWrites {
		return nil
	}
	return write(s.clipboard.WithdrawPrimary, text)
}

func write(to func(string) error, text string) error {
	if to == nil {
		return nil
	}
	return to(text)
}

func read(from func() (string, error)) (string, error) {
	if from == nil {
		return "", nil
	}
	return from()
}

// TypeInField inserts typed text into the field id, whose text editor holds,
// when typing is the field's to take: it is focused, or no field is and it
// asked for focus on typing, which it is then given. It reports whether the
// field took the text.
func (s *State) TypeInField(id string, editor *textedit.Editor, text string) bool {
	if !s.focusing.takesTyping(id) {
		return false
	}
	editor.Insert(textutil.SingleLineBounded(text, textedit.MaximumRunes))
	s.fieldEdited = id
	return true
}

// EditField applies an editing action to the field id, whose text editor
// holds, when the field is focused, and reports whether the field took it.
// An action that is not an editing one, and any action while another field
// or none is focused, is left to the application. Copy, cut and paste use
// the state's clipboard, and the error is the clipboard's. A concealed
// editor is never copied or cut from.
func (s *State) EditField(id string, editor *textedit.Editor, action Action) (bool, error) {
	if !s.Focused(id) {
		return false, nil
	}
	edited := s.fieldEdited
	s.fieldEdited = id
	switch action {
	case ActionCopy, ActionCut:
		selected := editor.SelectedText()
		// Without a clipboard a cut would only delete.
		if selected == "" || editor.Concealed || s.clipboard.Write == nil {
			return true, nil
		}
		if err := s.WriteClipboard(selected); err != nil {
			return true, err
		}
		if action == ActionCut {
			editor.Delete(false)
		}
		return true, nil
	case ActionPaste:
		value, err := s.ReadClipboard()
		if err != nil {
			return true, err
		}
		editor.Paste(textutil.PastedLine(value, textedit.MaximumRunes))
		return true, nil
	}
	handled := ApplyTextEditingAction(editor, action)
	if !handled {
		s.fieldEdited = edited
	}
	return handled, nil
}
