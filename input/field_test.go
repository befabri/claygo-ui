package input

import (
	"errors"
	"testing"

	"github.com/befabri/claygo-ui/textedit"
)

// A field takes typing and editing chords only while it holds focus, and it
// cuts, copies and pastes with the window's clipboard.
func TestFieldTakesKeysOnlyWhileFocused(t *testing.T) {
	state := New(nil)
	clipboard := ""
	state.SetClipboard(Clipboard{
		Read:  func() (string, error) { return clipboard, nil },
		Write: func(value string) error { clipboard = value; return nil },
	})
	var editor textedit.Editor
	editor.SetText("alpha beta")

	typed := state.TypeInField("field", &editor, "x")
	edited, _ := state.EditField("field", &editor, ActionBackspace)
	if typed || edited || editor.Text() != "alpha beta" {
		t.Fatalf("a field without focus took the keys: typed %v, edited %v, text %q", typed, edited, editor.Text())
	}

	state.SetFocus("field")
	editor.SetSelection(6, 10)
	if _, err := state.EditField("field", &editor, ActionCut); err != nil || editor.Text() != "alpha " || clipboard != "beta" {
		t.Fatalf("cut left %q with %q on the clipboard: %v", editor.Text(), clipboard, err)
	}
	// A single-line field folds the breaks inside a paste and drops the ones
	// that end it.
	clipboard = "gamma\r\ndelta\n"
	if _, err := state.EditField("field", &editor, ActionPaste); err != nil || editor.Text() != "alpha gamma delta" {
		t.Fatalf("paste left %q: %v", editor.Text(), err)
	}
	if took, _ := state.EditField("field", &editor, ActionActivate); took {
		t.Fatal("the field took an action that is the application's")
	}

	// A concealed field pastes, and gives nothing to the clipboard.
	clipboard = "kept"
	editor.Concealed = true
	editor.SelectAll()
	state.EditField("field", &editor, ActionCopy)
	state.EditField("field", &editor, ActionCut)
	if clipboard != "kept" || editor.Text() != "alpha gamma delta" {
		t.Fatalf("a concealed field gave %q to the clipboard and kept %q", clipboard, editor.Text())
	}
	editor.Concealed = false

	// A clipboard that fails is reported and the cut text stays.
	state.SetClipboard(Clipboard{Write: func(string) error { return errors.New("unavailable") }})
	editor.SelectAll()
	if _, err := state.EditField("field", &editor, ActionCut); err == nil || editor.Text() != "alpha gamma delta" {
		t.Fatalf("a failed cut left %q: %v", editor.Text(), err)
	}
}
