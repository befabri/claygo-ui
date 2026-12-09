package input

import (
	"fmt"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo-ui/textedit"
)

// Action identifies an application command independently of its key binding.
type Action string

// KeyBinding maps a keyboard chord to an Action.
type KeyBinding struct {
	Action Action
	Key    sdl.Keycode
	Mod    sdl.Keymod
	Repeat bool
}

// Bind returns an edge-triggered key binding.
func Bind(action Action, key sdl.Keycode, modifiers sdl.Keymod) KeyBinding {
	return KeyBinding{Action: action, Key: key, Mod: modifiers}
}

// BindRepeating returns a key binding that accepts SDL key-repeat events.
func BindRepeating(action Action, key sdl.Keycode, modifiers sdl.Keymod) KeyBinding {
	return KeyBinding{Action: action, Key: key, Mod: modifiers, Repeat: true}
}

// Text-editing and selection actions.
const (
	ActionSelectAll       Action = "input.edit.select-all"
	ActionCopy            Action = "input.edit.copy"
	ActionCut             Action = "input.edit.cut"
	ActionPaste           Action = "input.edit.paste"
	ActionUndo            Action = "input.edit.undo"
	ActionRedo            Action = "input.edit.redo"
	ActionDeleteWordBack  Action = "input.edit.delete-word-back"
	ActionDeleteToStart   Action = "input.edit.delete-to-start"
	ActionBackspace       Action = "input.edit.backspace"
	ActionBackspaceWord   Action = "input.edit.backspace-word"
	ActionDelete          Action = "input.edit.delete"
	ActionDeleteWord      Action = "input.edit.delete-word"
	ActionMoveLeft        Action = "input.edit.move-left"
	ActionSelectLeft      Action = "input.edit.select-left"
	ActionMoveWordLeft    Action = "input.edit.move-word-left"
	ActionSelectWordLeft  Action = "input.edit.select-word-left"
	ActionMoveRight       Action = "input.edit.move-right"
	ActionSelectRight     Action = "input.edit.select-right"
	ActionMoveWordRight   Action = "input.edit.move-word-right"
	ActionSelectWordRight Action = "input.edit.select-word-right"
	ActionMoveHome        Action = "input.edit.move-home"
	ActionSelectHome      Action = "input.edit.select-home"
	ActionMoveEnd         Action = "input.edit.move-end"
	ActionSelectEnd       Action = "input.edit.select-end"
	ActionCancel          Action = "input.cancel"
	ActionMoveDown        Action = "input.selection.down"
	ActionMoveUp          Action = "input.selection.up"
	ActionPageDown        Action = "input.selection.page-down"
	ActionPageUp          Action = "input.selection.page-up"
	ActionActivate        Action = "input.selection.activate"
)

// TextEditingKeymap contains the common single-line editor and result-list
// bindings used by focused search fields.
var TextEditingKeymap = MustKeymap(
	Bind(ActionSelectAll, sdl.K_A, sdl.KMOD_CTRL),
	Bind(ActionCopy, sdl.K_C, sdl.KMOD_CTRL),
	Bind(ActionCut, sdl.K_X, sdl.KMOD_CTRL),
	Bind(ActionPaste, sdl.K_V, sdl.KMOD_CTRL),
	Bind(ActionCopy, sdl.K_INSERT, sdl.KMOD_CTRL),
	Bind(ActionCut, sdl.K_DELETE, sdl.KMOD_SHIFT),
	Bind(ActionPaste, sdl.K_INSERT, sdl.KMOD_SHIFT),
	BindRepeating(ActionUndo, sdl.K_Z, sdl.KMOD_CTRL),
	BindRepeating(ActionRedo, sdl.K_Z, sdl.KMOD_CTRL|sdl.KMOD_SHIFT),
	BindRepeating(ActionRedo, sdl.K_Y, sdl.KMOD_CTRL),
	BindRepeating(ActionDeleteWordBack, sdl.K_W, sdl.KMOD_CTRL),
	BindRepeating(ActionDeleteWordBack, sdl.K_W, sdl.KMOD_CTRL|sdl.KMOD_SHIFT),
	BindRepeating(ActionDeleteToStart, sdl.K_U, sdl.KMOD_CTRL),
	BindRepeating(ActionDeleteToStart, sdl.K_U, sdl.KMOD_CTRL|sdl.KMOD_SHIFT),
	BindRepeating(ActionBackspace, sdl.K_BACKSPACE, sdl.KMOD_NONE),
	BindRepeating(ActionBackspace, sdl.K_BACKSPACE, sdl.KMOD_SHIFT),
	BindRepeating(ActionBackspaceWord, sdl.K_BACKSPACE, sdl.KMOD_CTRL),
	BindRepeating(ActionBackspaceWord, sdl.K_BACKSPACE, sdl.KMOD_CTRL|sdl.KMOD_SHIFT),
	BindRepeating(ActionDelete, sdl.K_DELETE, sdl.KMOD_NONE),
	BindRepeating(ActionDeleteWord, sdl.K_DELETE, sdl.KMOD_CTRL),
	BindRepeating(ActionDeleteWord, sdl.K_DELETE, sdl.KMOD_CTRL|sdl.KMOD_SHIFT),
	BindRepeating(ActionMoveLeft, sdl.K_LEFT, sdl.KMOD_NONE),
	BindRepeating(ActionSelectLeft, sdl.K_LEFT, sdl.KMOD_SHIFT),
	BindRepeating(ActionMoveWordLeft, sdl.K_LEFT, sdl.KMOD_CTRL),
	BindRepeating(ActionSelectWordLeft, sdl.K_LEFT, sdl.KMOD_CTRL|sdl.KMOD_SHIFT),
	BindRepeating(ActionMoveRight, sdl.K_RIGHT, sdl.KMOD_NONE),
	BindRepeating(ActionSelectRight, sdl.K_RIGHT, sdl.KMOD_SHIFT),
	BindRepeating(ActionMoveWordRight, sdl.K_RIGHT, sdl.KMOD_CTRL),
	BindRepeating(ActionSelectWordRight, sdl.K_RIGHT, sdl.KMOD_CTRL|sdl.KMOD_SHIFT),
	BindRepeating(ActionMoveHome, sdl.K_HOME, sdl.KMOD_NONE),
	BindRepeating(ActionMoveHome, sdl.K_HOME, sdl.KMOD_CTRL),
	BindRepeating(ActionSelectHome, sdl.K_HOME, sdl.KMOD_SHIFT),
	BindRepeating(ActionSelectHome, sdl.K_HOME, sdl.KMOD_CTRL|sdl.KMOD_SHIFT),
	BindRepeating(ActionMoveEnd, sdl.K_END, sdl.KMOD_NONE),
	BindRepeating(ActionMoveEnd, sdl.K_END, sdl.KMOD_CTRL),
	BindRepeating(ActionSelectEnd, sdl.K_END, sdl.KMOD_SHIFT),
	BindRepeating(ActionSelectEnd, sdl.K_END, sdl.KMOD_CTRL|sdl.KMOD_SHIFT),
	Bind(ActionCancel, sdl.K_ESCAPE, sdl.KMOD_NONE),
	Bind(ActionCancel, sdl.K_ESCAPE, sdl.KMOD_SHIFT),
	BindRepeating(ActionMoveDown, sdl.K_DOWN, sdl.KMOD_NONE),
	BindRepeating(ActionMoveUp, sdl.K_UP, sdl.KMOD_NONE),
	BindRepeating(ActionPageDown, sdl.K_PAGEDOWN, sdl.KMOD_NONE),
	BindRepeating(ActionPageUp, sdl.K_PAGEUP, sdl.KMOD_NONE),
	Bind(ActionActivate, sdl.K_RETURN, sdl.KMOD_NONE),
	Bind(ActionActivate, sdl.K_KP_ENTER, sdl.KMOD_NONE),
	Bind(ActionActivate, sdl.K_RETURN, sdl.KMOD_SHIFT),
	Bind(ActionActivate, sdl.K_KP_ENTER, sdl.KMOD_SHIFT),
)

// ActionEvent is the command-level form of a keyboard FrameEvent.
type ActionEvent struct {
	Action Action
}

// ApplyTextEditingAction applies an editing command to editor and reports
// whether action is one. It has no clipboard, so copy, cut and paste do
// nothing; State.EditField performs them for a focused field.
func ApplyTextEditingAction(editor *textedit.Editor, action Action) bool {
	switch action {
	case ActionSelectAll:
		editor.SelectAll()
	case ActionCopy, ActionCut, ActionPaste:
	case ActionUndo:
		editor.Undo()
	case ActionRedo:
		editor.Redo()
	case ActionDeleteWordBack:
		editor.Backspace(true)
	case ActionDeleteToStart:
		editor.DeleteToStart()
	case ActionBackspace, ActionBackspaceWord:
		editor.Backspace(action == ActionBackspaceWord)
	case ActionDelete, ActionDeleteWord:
		editor.Delete(action == ActionDeleteWord)
	case ActionMoveLeft, ActionSelectLeft, ActionMoveWordLeft, ActionSelectWordLeft:
		word := action == ActionMoveWordLeft || action == ActionSelectWordLeft
		selecting := action == ActionSelectLeft || action == ActionSelectWordLeft
		editor.MoveLeft(word, selecting)
	case ActionMoveRight, ActionSelectRight, ActionMoveWordRight, ActionSelectWordRight:
		word := action == ActionMoveWordRight || action == ActionSelectWordRight
		selecting := action == ActionSelectRight || action == ActionSelectWordRight
		editor.MoveRight(word, selecting)
	case ActionMoveHome, ActionSelectHome:
		editor.MoveHome(action == ActionSelectHome)
	case ActionMoveEnd, ActionSelectEnd:
		editor.MoveEnd(action == ActionSelectEnd)
	default:
		return false
	}
	return true
}

// LineEndAction returns the action a field with no list around it takes for
// action: Up moves to the start of its text and Down to the end, as in a
// browser's input. Any other action is returned as it is.
func LineEndAction(action Action) Action {
	switch action {
	case ActionMoveUp:
		return ActionMoveHome
	case ActionMoveDown:
		return ActionMoveEnd
	}
	return action
}

type keyChord struct {
	key sdl.Keycode
	mod sdl.Keymod
}

type resolvedBinding struct {
	action Action
	repeat bool
}

// Keymap resolves normalized keyboard chords to application actions.
type Keymap struct {
	bindings map[keyChord]resolvedBinding
}

// NewKeymap returns a keymap and rejects empty actions or duplicate normalized chords.
func NewKeymap(bindings ...KeyBinding) (Keymap, error) {
	keymap := Keymap{bindings: make(map[keyChord]resolvedBinding, len(bindings))}
	for _, binding := range bindings {
		if binding.Action == "" {
			return Keymap{}, fmt.Errorf("input: key binding has an empty action")
		}
		if binding.Mod&sdl.KMOD_GUI != 0 {
			return Keymap{}, fmt.Errorf("input: key %d for %q binds Super, which the compositor owns", binding.Key, binding.Action)
		}
		chord := keyChord{key: binding.Key, mod: normalizeModifiers(binding.Mod)}
		if previous, exists := keymap.bindings[chord]; exists {
			return Keymap{}, fmt.Errorf(
				"input: key %d with modifiers %#x is bound to both %q and %q",
				binding.Key, chord.mod, previous.action, binding.Action,
			)
		}
		keymap.bindings[chord] = resolvedBinding{action: binding.Action, repeat: binding.Repeat}
	}
	return keymap, nil
}

// MustKeymap returns a Keymap and panics if bindings are invalid.
func MustKeymap(bindings ...KeyBinding) Keymap {
	keymap, err := NewKeymap(bindings...)
	if err != nil {
		panic(err)
	}
	return keymap
}

// Resolve returns the action for event and reports whether it matched an
// eligible key binding. Repeated events match only repeating bindings.
func (m Keymap) Resolve(event FrameEvent) (ActionEvent, bool) {
	if event.Kind != FrameEventKey {
		return ActionEvent{}, false
	}
	binding, ok := m.bindings[keyChord{key: event.Key, mod: normalizeModifiers(event.Mod)}]
	if !ok || event.Repeat && !binding.repeat {
		return ActionEvent{}, false
	}
	return ActionEvent{Action: binding.action}, true
}

// ResolveAction returns the first action resolved by keymaps in argument order.
func ResolveAction(event FrameEvent, keymaps ...Keymap) (ActionEvent, bool) {
	for _, keymap := range keymaps {
		if action, ok := keymap.Resolve(event); ok {
			return action, true
		}
	}
	return ActionEvent{}, false
}

// normalizeModifiers folds left/right variants, preserves AltGr and level-5
// shift, and discards lock bits and Super. The compositor owns Super: a
// surface opened by a Super shortcut sees it held until the hand lets go,
// and a chord the compositor passes through is the key without it.
func normalizeModifiers(modifiers sdl.Keymod) sdl.Keymod {
	var normalized sdl.Keymod
	if modifiers&sdl.KMOD_CTRL != 0 {
		normalized |= sdl.KMOD_CTRL
	}
	if modifiers&sdl.KMOD_SHIFT != 0 {
		normalized |= sdl.KMOD_SHIFT
	}
	if modifiers&sdl.KMOD_ALT != 0 {
		normalized |= sdl.KMOD_ALT
	}
	normalized |= modifiers & (sdl.KMOD_MODE | sdl.KMOD_LEVEL5)
	return normalized
}
