package input

import (
	"strings"
	"testing"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo-ui/textedit"
)

const (
	testActionMove Action = "test.move"
	testActionOpen Action = "test.open"
)

func TestKeymapResolvesNormalizedChord(t *testing.T) {
	keymap := MustKeymap(Bind(testActionOpen, sdl.K_O, sdl.KMOD_CTRL))
	for _, modifiers := range []sdl.Keymod{
		sdl.KMOD_LCTRL,
		sdl.KMOD_RCTRL,
		sdl.KMOD_LCTRL | sdl.KMOD_CAPS | sdl.KMOD_NUM,
	} {
		action, ok := keymap.Resolve(FrameEvent{Kind: FrameEventKey, Key: sdl.K_O, Mod: modifiers})
		if !ok || action.Action != testActionOpen {
			t.Fatalf("modifiers %#x resolved to %#v, %v", modifiers, action, ok)
		}
	}
}

func TestKeymapRequiresExactSemanticModifiers(t *testing.T) {
	keymap := MustKeymap(
		Bind(testActionOpen, sdl.K_O, sdl.KMOD_CTRL),
		Bind(testActionMove, sdl.K_DOWN, sdl.KMOD_NONE),
	)
	for _, event := range []FrameEvent{
		{Kind: FrameEventKey, Key: sdl.K_O, Mod: sdl.KMOD_CTRL | sdl.KMOD_SHIFT},
		{Kind: FrameEventKey, Key: sdl.K_DOWN, Mod: sdl.KMOD_ALT},
		{Kind: FrameEventKey, Key: sdl.K_DOWN, Mod: sdl.KMOD_MODE},
	} {
		if action, ok := keymap.Resolve(event); ok {
			t.Fatalf("event %#v unexpectedly resolved to %#v", event, action)
		}
	}
}

func TestKeymapRepeatPolicy(t *testing.T) {
	keymap := MustKeymap(
		Bind(testActionOpen, sdl.K_RETURN, sdl.KMOD_NONE),
		BindRepeating(testActionMove, sdl.K_DOWN, sdl.KMOD_NONE),
	)
	if action, ok := keymap.Resolve(FrameEvent{Kind: FrameEventKey, Key: sdl.K_RETURN, Repeat: true}); ok {
		t.Fatalf("edge-triggered binding resolved repeat to %#v", action)
	}
	action, ok := keymap.Resolve(FrameEvent{Kind: FrameEventKey, Key: sdl.K_DOWN, Repeat: true})
	if !ok || action.Action != testActionMove {
		t.Fatalf("repeating binding resolved to %#v, %v", action, ok)
	}
}

func TestNewKeymapRejectsNormalizedDuplicate(t *testing.T) {
	_, err := NewKeymap(
		Bind(testActionOpen, sdl.K_O, sdl.KMOD_LCTRL),
		Bind(testActionMove, sdl.K_O, sdl.KMOD_RCTRL),
	)
	if err == nil || !strings.Contains(err.Error(), "bound to both") {
		t.Fatalf("duplicate error = %v", err)
	}
}

func TestResolveActionUsesContextPrecedence(t *testing.T) {
	modal := MustKeymap(Bind(testActionOpen, sdl.K_ESCAPE, sdl.KMOD_NONE))
	global := MustKeymap(Bind(testActionMove, sdl.K_ESCAPE, sdl.KMOD_NONE))
	action, ok := ResolveAction(
		FrameEvent{Kind: FrameEventKey, Key: sdl.K_ESCAPE}, modal, global,
	)
	if !ok || action.Action != testActionOpen {
		t.Fatalf("resolved action = %#v, %v", action, ok)
	}
}

func TestKeymapIgnoresTextEvents(t *testing.T) {
	keymap := MustKeymap(Bind(testActionOpen, sdl.K_O, sdl.KMOD_NONE))
	if action, ok := keymap.Resolve(FrameEvent{Kind: FrameEventText, Text: "o", Key: sdl.K_O}); ok {
		t.Fatalf("text event resolved to %#v", action)
	}
}

func TestTextEditingKeymapUsesSharedEditorActions(t *testing.T) {
	action, ok := TextEditingKeymap.Resolve(FrameEvent{
		Kind: FrameEventKey, Key: sdl.K_W, Mod: sdl.KMOD_CTRL,
	})
	if !ok || action.Action != ActionDeleteWordBack {
		t.Fatalf("Ctrl+W resolved to %#v, %v", action, ok)
	}
	var editor textedit.Editor
	editor.SetText("alpha beta")
	if !ApplyTextEditingAction(&editor, action.Action) {
		t.Fatal("shared editing action was not consumed")
	}
	if got := editor.Text(); got != "alpha " {
		t.Fatalf("Ctrl+W result = %q", got)
	}
}

func TestTextEditingKeymapKeepsCompatibleShiftChords(t *testing.T) {
	for _, test := range []struct {
		event FrameEvent
		want  Action
	}{
		{FrameEvent{Kind: FrameEventKey, Key: sdl.K_BACKSPACE, Mod: sdl.KMOD_CTRL | sdl.KMOD_SHIFT}, ActionBackspaceWord},
		{FrameEvent{Kind: FrameEventKey, Key: sdl.K_ESCAPE, Mod: sdl.KMOD_SHIFT}, ActionCancel},
		{FrameEvent{Kind: FrameEventKey, Key: sdl.K_RETURN, Mod: sdl.KMOD_SHIFT}, ActionActivate},
	} {
		action, ok := TextEditingKeymap.Resolve(test.event)
		if !ok || action.Action != test.want {
			t.Errorf("event %#v resolved to %#v, %v; want %q", test.event, action, ok, test.want)
		}
	}
}

func TestKeymapIgnoresSuperHeldFromTheCompositorShortcut(t *testing.T) {
	keymap := MustKeymap(Bind("cancel", sdl.K_ESCAPE, sdl.KMOD_NONE), Bind("copy", sdl.K_C, sdl.KMOD_CTRL))
	for _, mod := range []sdl.Keymod{sdl.KMOD_LGUI, sdl.KMOD_RGUI, sdl.KMOD_GUI | sdl.KMOD_NUM} {
		if action, ok := keymap.Resolve(FrameEvent{Kind: FrameEventKey, Key: sdl.K_ESCAPE, Mod: mod}); !ok || action.Action != "cancel" {
			t.Errorf("Escape with modifiers %#x: action %q ok %v, want cancel", mod, action.Action, ok)
		}
	}
	if action, ok := keymap.Resolve(FrameEvent{Kind: FrameEventKey, Key: sdl.K_C, Mod: sdl.KMOD_LCTRL | sdl.KMOD_LGUI}); !ok || action.Action != "copy" {
		t.Errorf("Ctrl+C with Super held: action %q ok %v, want copy", action.Action, ok)
	}
	if _, err := NewKeymap(Bind("super", sdl.K_A, sdl.KMOD_GUI)); err == nil {
		t.Error("a binding on Super was accepted although it could never match")
	}
}
