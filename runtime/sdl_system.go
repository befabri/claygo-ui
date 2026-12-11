package runtime

import (
	"errors"
	"fmt"
	goruntime "runtime"
	"sync"
	"unsafe"

	"github.com/Zyko0/go-sdl3/sdl"
	puregogen "github.com/Zyko0/purego-gen"
	"github.com/befabri/claygo-ui/input"
	"github.com/ebitengine/purego"
)

// sdlSystem holds the SDL functions go-sdl3 leaves unexported or binds in a
// way the runtime cannot use: the primary selection, the last error, and the
// folder picker with the user data that routes its answer. A function the
// loaded SDL lacks stays nil, and only what needs it goes without.
var sdlSystem struct {
	setPrimarySelectionText func(text string) bool
	getPrimarySelectionText func() unsafe.Pointer
	free                    func(pointer unsafe.Pointer)
	getError                func() string
	clearError              func() bool
	showOpenFolderDialog    func(callback, userdata uintptr, window *sdl.Window, start *byte, allowMany bool)

	// published is the text this process last made the primary selection.
	published string
}

// bindSDLSystem binds sdlSystem's functions in the SDL library at path,
// which go-sdl3 has already loaded, so the same copy of SDL answers both.
func bindSDLSystem(path string) error {
	sdlSystem.setPrimarySelectionText, sdlSystem.getPrimarySelectionText = nil, nil
	sdlSystem.free, sdlSystem.getError, sdlSystem.clearError, sdlSystem.showOpenFolderDialog = nil, nil, nil, nil
	sdlSystem.published = ""
	library, err := puregogen.OpenLibrary(path)
	if err != nil {
		return fmt.Errorf("open %s for its system functions: %w", path, err)
	}
	bindSDLFunction(&sdlSystem.setPrimarySelectionText, library, "SDL_SetPrimarySelectionText")
	bindSDLFunction(&sdlSystem.getPrimarySelectionText, library, "SDL_GetPrimarySelectionText")
	bindSDLFunction(&sdlSystem.free, library, "SDL_free")
	bindSDLFunction(&sdlSystem.getError, library, "SDL_GetError")
	bindSDLFunction(&sdlSystem.clearError, library, "SDL_ClearError")
	bindSDLFunction(&sdlSystem.showOpenFolderDialog, library, "SDL_ShowOpenFolderDialog")
	return nil
}

// bindSDLFunction binds name into function, which stays nil when the library
// lacks the symbol.
func bindSDLFunction[F any](function *F, library uintptr, name string) {
	if _, err := puregogen.OpenSymbol(library, name); err != nil {
		return
	}
	purego.RegisterLibFunc(function, library, name)
}

// errUnsupported reports a system function the loaded SDL lacks.
var errUnsupported = errors.New("not supported by the loaded SDL")

// sdlError is SDL's last error on the calling thread.
func sdlError(action string) error {
	if sdlSystem.getError != nil {
		if message := sdlSystem.getError(); message != "" {
			return fmt.Errorf("%s: %s", action, message)
		}
	}
	return errors.New(action)
}

// primarySelectionClipboard returns the primary selection's functions for
// input.Clipboard, nil where the loaded SDL cannot reach it.
func primarySelectionClipboard() (read func() (string, error), write, withdraw func(string) error) {
	if sdlSystem.getPrimarySelectionText != nil && sdlSystem.free != nil && sdlSystem.clearError != nil {
		read = primarySelection
	}
	if sdlSystem.setPrimarySelectionText != nil {
		write, withdraw = setPrimarySelection, withdrawPrimarySelection
	}
	return read, write, withdraw
}

func setPrimarySelection(text string) error {
	if !sdlSystem.setPrimarySelectionText(text) {
		return sdlError("set the primary selection")
	}
	sdlSystem.published = text
	return nil
}

// withdrawPrimarySelection clears the primary selection if it still holds
// text, the last this process published, without waiting on another
// client. SDL 3.4 reports no change of the primary selection's owner, so
// whether it is still ours is SDL's to know:
//
//   - On Wayland, clearing it sends a null selection only while SDL's own
//     source is the selection, and does nothing once SDL has seen another
//     client take it. Reading it back would wait on that client's pipe, up
//     to five seconds a read.
//   - On X11, clearing it takes PRIMARY from whoever holds it, so it is
//     read back first: from memory while this process owns it, and with a
//     wait of up to a second on another client otherwise.
//   - Other drivers keep it in this process's memory.
func withdrawPrimarySelection(text string) error {
	if text == "" || text != sdlSystem.published {
		// Another selection of this process's replaced it.
		return nil
	}
	if sdl.GetCurrentVideoDriver() == "x11" {
		if sdlSystem.getPrimarySelectionText == nil {
			return nil
		}
		if current, err := primarySelection(); err != nil || current != text {
			return err
		}
	}
	return setPrimarySelection("")
}

// primarySelection returns the primary selection, "" when it is empty. SDL
// answers a failure with an empty string too, told apart by its error.
func primarySelection() (string, error) {
	sdlSystem.clearError()
	pointer := sdlSystem.getPrimarySelectionText()
	if pointer == nil {
		return "", sdlError("get the primary selection")
	}
	defer sdlSystem.free(pointer)
	text := cString(pointer)
	if text == "" && sdlSystem.getError != nil && sdlSystem.getError() != "" {
		return "", sdlError("get the primary selection")
	}
	return text, nil
}

// cString copies the NUL-terminated string at pointer.
func cString(pointer unsafe.Pointer) string {
	length := 0
	for *(*byte)(unsafe.Add(pointer, length)) != 0 {
		length++
	}
	return string(unsafe.Slice((*byte)(pointer), length))
}

// SetCursor shows SDL's system cursor for cursor or, for a shape SDL lacks,
// one made from images, else the default arrow. Each is created once.
func (h sdlHost) SetCursor(cursor input.Cursor) error {
	if themeCursorNames[cursor] == "" {
		return h.cursors.showSystem(systemCursors[cursor])
	}
	scale, err := h.window.DisplayScale()
	if err != nil || !(scale > 0) {
		scale = 1
	}
	made, err := h.cursors.madeFor(cursor, scale)
	if made == nil {
		return errors.Join(err, h.cursors.showSystem(sdl.SYSTEM_CURSOR_DEFAULT))
	}
	return errors.Join(err, sdl.SetCursor(made))
}

// destroyCursors frees the cursors SetCursor made.
func (h sdlHost) destroyCursors() { h.cursors.destroy() }

var systemCursors = [input.CursorCount]sdl.SystemCursor{
	input.CursorDefault:    sdl.SYSTEM_CURSOR_DEFAULT,
	input.CursorText:       sdl.SYSTEM_CURSOR_TEXT,
	input.CursorPointer:    sdl.SYSTEM_CURSOR_POINTER,
	input.CursorWait:       sdl.SYSTEM_CURSOR_WAIT,
	input.CursorProgress:   sdl.SYSTEM_CURSOR_PROGRESS,
	input.CursorCrosshair:  sdl.SYSTEM_CURSOR_CROSSHAIR,
	input.CursorMove:       sdl.SYSTEM_CURSOR_MOVE,
	input.CursorNotAllowed: sdl.SYSTEM_CURSOR_NOT_ALLOWED,
	input.CursorResizeEW:   sdl.SYSTEM_CURSOR_EW_RESIZE,
	input.CursorResizeNS:   sdl.SYSTEM_CURSOR_NS_RESIZE,
	input.CursorResizeNWSE: sdl.SYSTEM_CURSOR_NWSE_RESIZE,
	input.CursorResizeNESW: sdl.SYSTEM_CURSOR_NESW_RESIZE,
	input.CursorResizeN:    sdl.SYSTEM_CURSOR_N_RESIZE,
	input.CursorResizeE:    sdl.SYSTEM_CURSOR_E_RESIZE,
	input.CursorResizeS:    sdl.SYSTEM_CURSOR_S_RESIZE,
	input.CursorResizeW:    sdl.SYSTEM_CURSOR_W_RESIZE,
	input.CursorResizeNE:   sdl.SYSTEM_CURSOR_NE_RESIZE,
	input.CursorResizeNW:   sdl.SYSTEM_CURSOR_NW_RESIZE,
	input.CursorResizeSE:   sdl.SYSTEM_CURSOR_SE_RESIZE,
	input.CursorResizeSW:   sdl.SYSTEM_CURSOR_SW_RESIZE,
}

// PickFolder shows SDL's folder picker, the desktop portal's where there is
// one, parented to the window.
func (h sdlHost) PickFolder(start string, answer func(path string, err error)) {
	if sdlSystem.showOpenFolderDialog == nil {
		answer("", fmt.Errorf("show the folder picker: %w", errUnsupported))
		return
	}
	id := folderPickers.add(answer)
	var location []byte
	if start != "" {
		location = append([]byte(start), 0)
	}
	sdlSystem.showOpenFolderDialog(folderPickerCallback(), id, h.window, unsafe.SliceData(location), false)
	// SDL copies the location before it returns.
	goruntime.KeepAlive(location)
}

// pickerRoutes hands each picker's answer to its caller by the user data
// SDL passes back.
type pickerRoutes struct {
	mu      sync.Mutex
	next    uintptr
	answers map[uintptr]func(path string, err error)
}

func (p *pickerRoutes) add(answer func(string, error)) uintptr {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next++
	p.answers[p.next] = answer
	return p.next
}

// take removes and returns the answer for id.
func (p *pickerRoutes) take(id uintptr) func(string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	answer := p.answers[id]
	delete(p.answers, id)
	return answer
}

var folderPickers = pickerRoutes{answers: make(map[uintptr]func(string, error))}

// folderPickerCallback is made once: purego cannot free a callback.
var folderPickerCallback = sync.OnceValue(func() uintptr {
	return purego.NewCallback(func(userdata uintptr, files unsafe.Pointer, _ int32) {
		// The error is the calling thread's, so it is read here, before
		// anything else can replace it.
		path, err := pickedPath(files)
		if answer := folderPickers.take(userdata); answer != nil {
			answer(path, err)
		}
	})
})

// pickedPath reads SDL's answer: a NULL list for an error, an empty one for
// a cancelled picker, else the chosen paths.
func pickedPath(files unsafe.Pointer) (string, error) {
	if files == nil {
		return "", sdlError("show the folder picker")
	}
	first := *(*unsafe.Pointer)(files)
	if first == nil {
		return "", nil
	}
	return cString(first), nil
}
