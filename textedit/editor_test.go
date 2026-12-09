package textedit

import (
	"slices"
	"strings"
	"testing"
)

func TestUnicodeInsertionSelectionAndDeletion(t *testing.T) {
	var editor Editor
	editor.SetText("café 東京")
	editor.SetSelection(4, 7)
	if got := editor.SelectedText(); got != " 東京" {
		t.Fatalf("SelectedText() = %q", got)
	}
	editor.Insert(" noir")
	if got := editor.Text(); got != "café noir" || editor.Cursor() != 9 {
		t.Fatalf("replacement = %q at %d", got, editor.Cursor())
	}
	editor.Backspace(false)
	if got := editor.Text(); got != "café noi" {
		t.Fatalf("unicode backspace = %q", got)
	}
}

func TestMovementCollapsesAndExtendsSelection(t *testing.T) {
	var editor Editor
	editor.SetText("alpha beta")
	editor.MoveLeft(true, false)
	if editor.Cursor() != 6 {
		t.Fatalf("Ctrl+Left cursor = %d, want 6", editor.Cursor())
	}
	editor.MoveLeft(false, true)
	if start, end, selected := editor.Selection(); !selected || start != 5 || end != 6 {
		t.Fatalf("Shift+Left selection = (%d, %d, %v)", start, end, selected)
	}
	editor.MoveLeft(false, false)
	if editor.Cursor() != 5 {
		t.Fatalf("collapsed-left cursor = %d", editor.Cursor())
	}
	editor.SetSelection(2, 8)
	editor.MoveRight(false, false)
	if editor.Cursor() != 8 {
		t.Fatalf("collapsed-right cursor = %d", editor.Cursor())
	}
	// A word movement out of a selection starts at its cursor.
	editor.SetSelection(2, 8)
	editor.MoveLeft(true, false)
	if _, _, selected := editor.Selection(); selected || editor.Cursor() != 6 {
		t.Fatalf("Ctrl+Left out of a selection: cursor %d, selected %v, want 6 collapsed", editor.Cursor(), selected)
	}
}

func TestWordAndLineEditingCommands(t *testing.T) {
	var editor Editor
	editor.SetText("open /mnt/archive file")
	editor.Backspace(true)
	if got := editor.Text(); got != "open /mnt/archive " {
		t.Fatalf("Ctrl+W result = %q", got)
	}
	editor.MoveLeft(true, false)
	editor.Delete(true)
	// Deleting a word forward stops at its end and leaves the space after it.
	if got := editor.Text(); got != "open /mnt/ " {
		t.Fatalf("word delete result = %q", got)
	}
	editor.SetText("prefix query")
	editor.MoveLeft(true, false)
	editor.DeleteToStart()
	if got := editor.Text(); got != "query" {
		t.Fatalf("Ctrl+U result = %q", got)
	}
}

func TestSelectAllAndExternalNoopPreserveSelection(t *testing.T) {
	var editor Editor
	editor.SetText("needle")
	editor.SelectAll()
	editor.SetText("needle")
	if got := editor.SelectedText(); got != "needle" {
		t.Fatalf("selection was lost: %q", got)
	}
	editor.Insert("replacement")
	if got := editor.Text(); got != "replacement" {
		t.Fatalf("replacement = %q", got)
	}
}

func TestEditorBoundsSetAndInsertionWithoutSplittingUnicode(t *testing.T) {
	var editor Editor
	editor.SetText(strings.Repeat("界", MaximumRunes+10))
	if got := []rune(editor.Text()); len(got) != MaximumRunes || got[len(got)-1] != '界' {
		t.Fatalf("bounded SetText retained %d runes", len(got))
	}
	editor.SetSelection(MaximumRunes-2, MaximumRunes)
	editor.Insert("🙂🙂🙂")
	got := []rune(editor.Text())
	if len(got) != MaximumRunes || got[MaximumRunes-2] != '🙂' || got[MaximumRunes-1] != '🙂' {
		t.Fatalf("bounded replacement tail = %q (%d runes)", string(got[MaximumRunes-4:]), len(got))
	}

	short := Editor{MaxRunes: 4}
	short.Insert("abc")
	short.Paste("defg")
	if short.Text() != "abcd" {
		t.Fatalf("an editor capped at four runes holds %q", short.Text())
	}
}

// A concealed editor is one word from end to end, so neither word movement
// nor word deletion stops where a word of the secret does.
func TestConcealedTextIsOneWord(t *testing.T) {
	editor := Editor{Concealed: true}
	editor.SetText("correct horse battery")
	editor.MoveLeft(true, false)
	if editor.Cursor() != 0 {
		t.Fatalf("Ctrl+Left stopped at %d inside a concealed text", editor.Cursor())
	}
	editor.MoveRight(true, false)
	if editor.Cursor() != 21 {
		t.Fatalf("Ctrl+Right stopped at %d inside a concealed text", editor.Cursor())
	}
	editor.Backspace(true)
	if editor.Text() != "" {
		t.Fatalf("Ctrl+Backspace left %q of a concealed text", editor.Text())
	}
}

// Ctrl+Right stops at the end of a word, as every Linux field does, and a
// double-click takes the run under the pointer without the space after it.
func TestWordStopsFollowTheLinuxConvention(t *testing.T) {
	var editor Editor
	editor.SetText("abc  def, ghi")
	editor.MoveHome(false)
	var stops []int
	for range 5 {
		editor.MoveRight(true, false)
		stops = append(stops, editor.Cursor())
	}
	if want := []int{3, 8, 9, 13, 13}; !slices.Equal(stops, want) {
		t.Fatalf("Ctrl+Right stops = %v, want %v", stops, want)
	}
	stops = stops[:0]
	for range 5 {
		editor.MoveLeft(true, false)
		stops = append(stops, editor.Cursor())
	}
	if want := []int{10, 8, 5, 0, 0}; !slices.Equal(stops, want) {
		t.Fatalf("Ctrl+Left stops = %v, want %v", stops, want)
	}
	text := []rune("abc  def, ghi")
	for _, test := range []struct{ index, start, end int }{
		{0, 0, 3}, {2, 0, 3}, {3, 3, 5}, {5, 5, 8}, {8, 8, 9}, {12, 10, 13}, {99, 10, 13},
	} {
		if start, end := WordBounds(text, test.index); start != test.start || end != test.end {
			t.Errorf("WordBounds(%d) = %d..%d, want %d..%d", test.index, start, end, test.start, test.end)
		}
	}
}

// Undo goes back by what the user would call one edit: a word of typing, a
// run of Backspaces, a paste, or a deleted selection, which comes back
// selected.
func TestUndoStepsAreWordsRunsAndWholeEdits(t *testing.T) {
	var editor Editor
	typed := func(text string) {
		for _, character := range text {
			editor.Insert(string(character))
		}
	}
	undone := func(what, want string) {
		t.Helper()
		if !editor.Undo() || editor.Text() != want {
			t.Fatalf("undoing %s left %q, want %q", what, editor.Text(), want)
		}
	}
	typed("open the file")
	undone("the last word", "open the")
	undone("the word before", "open")
	editor.Redo()
	editor.Redo()
	if editor.Text() != "open the file" {
		t.Fatalf("redo restored %q", editor.Text())
	}

	editor.Backspace(false)
	editor.Backspace(false)
	editor.Backspace(false)
	undone("a run of Backspaces", "open the file")

	editor.Insert("pasted text")
	undone("a paste", "open the file")
	// A paste is a step of its own even when it is one character after typing.
	typed("s")
	editor.Paste("!")
	undone("a one-character paste", "open the files")
	undone("the typing before it", "open the file")

	editor.MoveHome(false)
	typed("x")
	editor.MoveEnd(false)
	typed("y")
	undone("typing after the caret moved", "xopen the file")
	undone("typing before it moved", "open the file")

	editor.SetSelection(5, 8)
	editor.Backspace(false)
	if editor.Text() != "open  file" {
		t.Fatalf("deleting a selection left %q", editor.Text())
	}
	undone("a deleted selection", "open the file")
	if editor.SelectedText() != "the" {
		t.Fatalf("undoing a deleted selection reselected %q", editor.SelectedText())
	}

	editor.SetText("replaced by the application")
	if editor.Undo() {
		t.Fatal("undo reached past text the application replaced")
	}
}
