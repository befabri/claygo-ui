package sharedlib

import (
	"sync"

	"golang.org/x/sys/windows"
)

// preload loads the DLL at path, looking for its dependencies only beside it
// and in System32, so that a plain LoadLibrary of the same path, as go-sdl3
// makes, reuses the module instead of searching the current folder and PATH.
func preload(path string) (release func(), err error) {
	handle, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return nil, err
	}
	return func() { _ = windows.FreeLibrary(handle) }, nil
}

// restrictSearch keeps the DLLs the process loads by bare name, as SDL loads
// vulkan-1.dll, out of the current folder and PATH.
var restrictSearch = sync.OnceValue(func() error {
	return windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_DEFAULT_DIRS)
})
