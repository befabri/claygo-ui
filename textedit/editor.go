// Package textedit provides renderer-independent Unicode editing for a single
// focused text field.
package textedit

import (
	"slices"
	"unicode"
)

// MaximumRunes caps every editor, including paste and IME input, at 16 KiB of UTF-8.
const MaximumRunes = 4096

// historyLimit is how many undo steps an editor keeps.
const historyLimit = 200

// Editor stores text with rune-based selection endpoints; the cursor is active
// and the anchor fixed. It keeps an undo history of its own edits, which
// SetText drops when it replaces the text. To start over with no history,
// use a new Editor.
type Editor struct {
	// MaxRunes caps the text when positive, as an input's maxlength does.
	// The cap is otherwise MaximumRunes, which it cannot exceed.
	MaxRunes int
	// Concealed marks text that is hidden from view, as a passphrase is. Its
	// whole text is one word, so word movement cannot find where a word of it
	// ends.
	Concealed bool

	value  []rune
	cursor int
	anchor int

	undo, redo []snapshot
	// chain is the kind of the last edit and chainCursor where it left the
	// caret: an edit of the same kind made from there joins its undo step.
	chain       editKind
	chainCursor int
}

// snapshot is an editor's text and selection at one undo step.
type snapshot struct {
	value          []rune
	cursor, anchor int
}

// editKind says which edits join into one undo step.
type editKind uint8

const (
	// editAlone is an edit that is always a step of its own: a paste, a cut,
	// the deletion of a selection or of a word.
	editAlone editKind = iota
	editTyping
	editBackspace
	editDelete
)

// record opens an undo step for an edit about to be made, unless the edit
// continues the step before it.
func (e *Editor) record(kind editKind, joins bool) {
	if !joins || kind == editAlone || kind != e.chain || e.cursor != e.chainCursor {
		e.undo = append(e.undo, snapshot{value: slices.Clone(e.value), cursor: e.cursor, anchor: e.anchor})
		if len(e.undo) > historyLimit {
			e.undo = slices.Delete(e.undo, 0, 1)
		}
	}
	e.redo = nil
	e.chain = kind
}

// Undo takes back the last step and reports whether there was one. The
// selection the step removed comes back with its text.
func (e *Editor) Undo() bool { return e.travel(&e.undo, &e.redo) }

// Redo makes the step Undo last took back and reports whether there was one.
func (e *Editor) Redo() bool { return e.travel(&e.redo, &e.undo) }

func (e *Editor) travel(from, to *[]snapshot) bool {
	if len(*from) == 0 {
		return false
	}
	*to = append(*to, snapshot{value: e.value, cursor: e.cursor, anchor: e.anchor})
	last := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	e.value, e.cursor, e.anchor = last.value, last.cursor, last.anchor
	e.chain = editAlone
	return true
}

func (e *Editor) Text() string { return string(e.value) }

func (e *Editor) limit() int {
	if e.MaxRunes > 0 {
		return min(e.MaxRunes, MaximumRunes)
	}
	return MaximumRunes
}

// wordBefore and wordAfter return the word boundary a word movement or
// deletion from cursor reaches.
func (e *Editor) wordBefore(cursor int) int {
	if e.Concealed {
		return 0
	}
	return previousWordBoundary(e.value, cursor)
}

func (e *Editor) wordAfter(cursor int) int {
	if e.Concealed {
		return len(e.value)
	}
	return nextWordBoundary(e.value, cursor)
}

func (e *Editor) Cursor() int { return e.cursor }

// SetText replaces text and moves the caret to the end; setting the current
// value preserves the selection and the undo history.
func (e *Editor) SetText(value string) {
	if string(e.value) == value {
		return
	}
	e.value = boundedRunes(value, e.limit())
	e.cursor = len(e.value)
	e.anchor = e.cursor
	e.undo, e.redo, e.chain = nil, nil, editAlone
}

// SetSelection sets the anchor and active cursor, clamped to the current text.
func (e *Editor) SetSelection(anchor, cursor int) {
	e.anchor = clamp(anchor, 0, len(e.value))
	e.cursor = clamp(cursor, 0, len(e.value))
	e.chain = editAlone
}

// Selection returns ordered selection bounds and whether they are non-empty.
func (e *Editor) Selection() (start, end int, selected bool) {
	start, end = min(e.anchor, e.cursor), max(e.anchor, e.cursor)
	return start, end, start != end
}

func (e *Editor) SelectedText() string {
	start, end, selected := e.Selection()
	if !selected {
		return ""
	}
	return string(e.value[start:end])
}

func (e *Editor) SelectAll() {
	e.anchor = 0
	e.cursor = len(e.value)
	e.chain = editAlone
}

// Insert replaces the selection, if any, and inserts typed text at the caret.
func (e *Editor) Insert(value string) { e.insert(value, true) }

// Paste inserts value as Insert does, as an undo step of its own however
// short it is.
func (e *Editor) Paste(value string) { e.insert(value, false) }

func (e *Editor) insert(value string, typed bool) {
	start, end, _ := e.Selection()
	available := e.limit() - (len(e.value) - (end - start))
	inserted := boundedRunes(value, max(0, available))
	if len(inserted) == 0 && start == end {
		return
	}
	// One character typed with nothing selected continues the typing before
	// it, except a space that begins a new word, so undo goes back by words.
	kind := editAlone
	if typed && len(inserted) == 1 && start == end {
		kind = editTyping
	}
	startsWord := kind == editTyping && unicode.IsSpace(inserted[0]) && start > 0 && !unicode.IsSpace(e.value[start-1])
	e.record(kind, !startsWord)
	next := make([]rune, 0, len(e.value)-(end-start)+len(inserted))
	next = append(next, e.value[:start]...)
	next = append(next, inserted...)
	next = append(next, e.value[end:]...)
	e.value = next
	e.cursor = start + len(inserted)
	e.anchor = e.cursor
	e.chainCursor = e.cursor
}

func boundedRunes(value string, maximum int) []rune {
	if maximum <= 0 {
		return nil
	}
	runes := make([]rune, 0, min(len(value), maximum))
	for _, current := range value {
		if len(runes) == maximum {
			break
		}
		runes = append(runes, current)
	}
	return runes
}

// MoveLeft moves by one rune or word. Without extension a selection
// collapses: to its left edge for a rune, and for a word to where the word
// movement takes the cursor.
func (e *Editor) MoveLeft(word, extend bool) {
	start, _, selected := e.Selection()
	if selected && !extend && !word {
		e.move(start, false)
		return
	}
	next := e.cursor - 1
	if word {
		next = e.wordBefore(e.cursor)
	}
	e.move(next, extend)
}

// MoveRight is MoveLeft toward the end of the text.
func (e *Editor) MoveRight(word, extend bool) {
	_, end, selected := e.Selection()
	if selected && !extend && !word {
		e.move(end, false)
		return
	}
	next := e.cursor + 1
	if word {
		next = e.wordAfter(e.cursor)
	}
	e.move(next, extend)
}

func (e *Editor) MoveHome(extend bool) { e.move(0, extend) }

func (e *Editor) MoveEnd(extend bool) { e.move(len(e.value), extend) }

// Backspace deletes the selection, a preceding rune, or the preceding word.
func (e *Editor) Backspace(word bool) {
	start, end, selected := e.Selection()
	kind := editAlone
	if !selected {
		end = e.cursor
		start = e.cursor - 1
		if word {
			start = e.wordBefore(e.cursor)
		} else {
			kind = editBackspace
		}
	}
	e.delete(start, end, kind)
}

// Delete removes the selection, a following rune, or the following word.
func (e *Editor) Delete(word bool) {
	start, end, selected := e.Selection()
	kind := editAlone
	if !selected {
		start = e.cursor
		end = e.cursor + 1
		if word {
			end = e.wordAfter(e.cursor)
		} else {
			kind = editDelete
		}
	}
	e.delete(start, end, kind)
}

// DeleteToStart implements the conventional Ctrl+U editing command.
func (e *Editor) DeleteToStart() {
	if _, _, selected := e.Selection(); selected {
		e.Delete(false)
		return
	}
	e.delete(0, e.cursor, editAlone)
}

func (e *Editor) move(position int, extend bool) {
	e.cursor = clamp(position, 0, len(e.value))
	if !extend {
		e.anchor = e.cursor
	}
	e.chain = editAlone
}

func (e *Editor) delete(start, end int, kind editKind) {
	start = clamp(start, 0, len(e.value))
	end = clamp(end, start, len(e.value))
	if start == end {
		return
	}
	e.record(kind, true)
	// The removed text stays intact in the undo step, so the edit is made on
	// a copy.
	e.value = append(slices.Clone(e.value[:start]), e.value[end:]...)
	e.cursor = start
	e.anchor = start
	e.chainCursor = start
}

type runeClass uint8

const (
	classSpace runeClass = iota
	classWord
	classPunctuation
)

func classify(value rune) runeClass {
	if unicode.IsSpace(value) {
		return classSpace
	}
	if unicode.IsLetter(value) || unicode.IsDigit(value) || value == '_' {
		return classWord
	}
	return classPunctuation
}

func previousWordBoundary(value []rune, cursor int) int {
	cursor = clamp(cursor, 0, len(value))
	for cursor > 0 && classify(value[cursor-1]) == classSpace {
		cursor--
	}
	if cursor == 0 {
		return 0
	}
	class := classify(value[cursor-1])
	for cursor > 0 && classify(value[cursor-1]) == class {
		cursor--
	}
	return cursor
}

// nextWordBoundary returns the end of the next word: it passes any spaces,
// then one run of word characters or of punctuation, and stops before the
// space that follows. That is where Linux stops; Windows goes on to the start
// of the word after.
func nextWordBoundary(value []rune, cursor int) int {
	cursor = clamp(cursor, 0, len(value))
	for cursor < len(value) && classify(value[cursor]) == classSpace {
		cursor++
	}
	if cursor == len(value) {
		return cursor
	}
	class := classify(value[cursor])
	for cursor < len(value) && classify(value[cursor]) == class {
		cursor++
	}
	return cursor
}

// WordBounds returns the run of text around the character at index that a
// double-click selects: a word, a run of punctuation, or a run of spaces. An
// index at or past the end takes the last character's run.
func WordBounds(text []rune, index int) (start, end int) {
	if len(text) == 0 {
		return 0, 0
	}
	index = clamp(index, 0, len(text)-1)
	class := classify(text[index])
	start, end = index, index+1
	for start > 0 && classify(text[start-1]) == class {
		start--
	}
	for end < len(text) && classify(text[end]) == class {
		end++
	}
	return start, end
}

func clamp(value, minimum, maximum int) int {
	return min(max(value, minimum), maximum)
}
