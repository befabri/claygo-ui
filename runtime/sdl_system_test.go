package runtime

import (
	"slices"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
)

// The picker's answer crosses from C: a list of paths, an empty list for a
// cancel, or none for an error, routed back by the user data.
func TestFolderPickerCallbackReadsSDLsAnswer(t *testing.T) {
	requireHeadless(t)
	type answer struct {
		path   string
		failed bool
	}
	call := func(list unsafe.Pointer) answer {
		var got answer
		id := folderPickers.add(func(path string, err error) { got = answer{path, err != nil} })
		purego.SyscallN(folderPickerCallback(), id, uintptr(list), 0)
		return got
	}
	path := append([]byte("/home/user/project"), 0)
	chosen := []unsafe.Pointer{unsafe.Pointer(&path[0]), nil}
	if got := call(unsafe.Pointer(&chosen[0])); got != (answer{path: "/home/user/project"}) {
		t.Fatalf("chosen folder answered %+v", got)
	}
	cancelled := []unsafe.Pointer{nil}
	if got := call(unsafe.Pointer(&cancelled[0])); got != (answer{}) {
		t.Fatalf("cancelled picker answered %+v", got)
	}
	if got := call(nil); !got.failed {
		t.Fatalf("failed picker answered %+v, want an error", got)
	}
	if len(folderPickers.answers) != 0 {
		t.Fatalf("answered pickers left %d routes behind", len(folderPickers.answers))
	}
}

// Withdrawing the primary selection, which a field does during layout,
// reads nothing back off X11, where SDL clears only a selection still its
// own, and leaves a selection this process published since in place.
func TestWithdrawingThePrimarySelectionReadsNothingBack(t *testing.T) {
	requireHeadless(t)
	saved := sdlSystem
	t.Cleanup(func() { sdlSystem = saved })
	var set []string
	sdlSystem.setPrimarySelectionText = func(text string) bool { set = append(set, text); return true }
	sdlSystem.getPrimarySelectionText = func() unsafe.Pointer {
		t.Fatal("withdrawing read the primary selection back")
		return nil
	}
	_ = setPrimarySelection("first")
	_ = setPrimarySelection("second")
	_ = withdrawPrimarySelection("first")
	_ = withdrawPrimarySelection("second")
	if want := []string{"first", "second", ""}; !slices.Equal(set, want) {
		t.Fatalf("set the primary selection to %q, want %q", set, want)
	}
}
