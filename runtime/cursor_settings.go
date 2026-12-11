package runtime

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/Zyko0/go-sdl3/sdl"
	puregogen "github.com/Zyko0/purego-gen"
	"github.com/ebitengine/purego"
	"github.com/godbus/dbus/v5"
)

// cursorSettings is the cursor theme and size SDL's video driver shows its
// own cursors in, theme "" for the default and size 0 when unset.
type cursorSettings struct {
	theme string
	size  int
}

// waylandCursorSettings completes what the settings portal gave, as SDL's
// Wayland driver does: XCURSOR_THEME and XCURSOR_SIZE stand in for what the
// portal lacks.
func waylandCursorSettings(portal cursorSettings, getenv func(string) string) cursorSettings {
	if portal.theme == "" {
		portal.theme = getenv("XCURSOR_THEME")
	}
	if portal.size <= 0 {
		portal.size = max(sdlAtoi(getenv("XCURSOR_SIZE")), 0)
	}
	return portal
}

// portalCursorSettings reads the cursor theme and size from the desktop's
// settings portal, as SDL's Wayland driver does, zero where it has none.
func portalCursorSettings(ctx context.Context, getenv func(string) string) cursorSettings {
	address := sessionBusAddress(getenv)
	if address == "" {
		return cursorSettings{}
	}
	conn, err := dbus.Connect(address, dbus.WithContext(ctx))
	if err != nil {
		return cursorSettings{}
	}
	defer conn.Close()
	portal := conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop")
	var settings cursorSettings
	if size, ok := readPortalSetting(ctx, portal, "cursor-size").(int32); ok {
		settings.size = int(size)
	}
	if theme, ok := readPortalSetting(ctx, portal, "cursor-theme").(string); ok {
		settings.theme = theme
	}
	return settings
}

// readPortalSetting returns the value of org.gnome.desktop.interface's key,
// which the portal's Read wraps in two variants, or nil.
func readPortalSetting(ctx context.Context, portal dbus.BusObject, key string) any {
	var outer dbus.Variant
	call := portal.CallWithContext(ctx, "org.freedesktop.portal.Settings.Read", 0, "org.gnome.desktop.interface", key)
	if call.Store(&outer) != nil {
		return nil
	}
	inner, ok := outer.Value().(dbus.Variant)
	if !ok {
		return nil
	}
	return inner.Value()
}

// sessionBusAddress is the session bus's address, without starting one or
// setting DBUS_SESSION_BUS_ADDRESS as godbus would: that variable, else the
// socket in XDG_RUNTIME_DIR, else "".
func sessionBusAddress(getenv func(string) string) string {
	if address := getenv("DBUS_SESSION_BUS_ADDRESS"); address != "" && address != "autolaunch:" {
		return address
	}
	if dir := getenv("XDG_RUNTIME_DIR"); filepath.IsAbs(dir) {
		socket := filepath.Join(dir, "bus")
		if info, err := os.Stat(socket); err == nil && info.Mode().Type() == fs.ModeSocket {
			return "unix:path=" + socket
		}
	}
	return ""
}

// x11CursorSettings reads the theme and size libXcursor gives window's
// display, as SDL's X11 driver loads its cursors through it: XCURSOR_THEME
// and XCURSOR_SIZE, else the Xcursor.theme and Xcursor.size resources, else
// a size from the screen's resolution.
func x11CursorSettings(window *sdl.Window) (cursorSettings, error) {
	props, err := window.Properties()
	if err != nil {
		return cursorSettings{}, err
	}
	display := uintptr(unsafe.Pointer(props.PointerProperty("SDL.window.x11.display", nil)))
	if display == 0 {
		return cursorSettings{}, errors.New("no X11 display")
	}
	xcursor, err := loadXcursor()
	if err != nil {
		return cursorSettings{}, err
	}
	return cursorSettings{theme: xcursor.getTheme(display), size: max(int(xcursor.getSize(display)), 0)}, nil
}

type xcursorLibrary struct {
	getTheme func(display uintptr) string
	getSize  func(display uintptr) int32
}

// loadXcursor loads libXcursor once and keeps it: XcursorGetTheme hooks the
// display's close, which must find the library still there.
var loadXcursor = sync.OnceValues(func() (xcursorLibrary, error) {
	library, err := puregogen.OpenLibrary("libXcursor.so.1")
	if err != nil {
		return xcursorLibrary{}, err
	}
	var xcursor xcursorLibrary
	for name, function := range map[string]any{"XcursorGetTheme": &xcursor.getTheme, "XcursorGetDefaultSize": &xcursor.getSize} {
		if _, err := puregogen.OpenSymbol(library, name); err != nil {
			return xcursorLibrary{}, err
		}
		purego.RegisterLibFunc(function, library, name)
	}
	return xcursor, nil
})

// awaitPortal returns what the settings portal answered, or nothing once
// deadline passes: dialing the bus is not bounded by the read's timeout.
func awaitPortal(portal <-chan cursorSettings, deadline time.Time) cursorSettings {
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case settings := <-portal:
		return settings
	case <-timer.C:
		return cursorSettings{}
	}
}

// envCursorSettings reads XCURSOR_THEME and XCURSOR_SIZE alone.
func envCursorSettings(getenv func(string) string) cursorSettings {
	return cursorSettings{theme: getenv("XCURSOR_THEME"), size: max(sdlAtoi(getenv("XCURSOR_SIZE")), 0)}
}

// sdlAtoi reads a number as SDL_atoi and libXcursor's atoi do: spaces, a
// sign, then digits, 0 when there are none.
func sdlAtoi(s string) int {
	s = strings.TrimLeft(s, " \t\n\v\f\r")
	negative := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		negative, s = s[0] == '-', s[1:]
	}
	n := 0
	for i := 0; i < len(s) && '0' <= s[i] && s[i] <= '9'; i++ {
		n = min(n*10+int(s[i]-'0'), 1<<20)
	}
	if negative {
		return -n
	}
	return n
}
