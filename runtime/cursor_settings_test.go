//go:build unix

package runtime

import (
	"bufio"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakePortal answers the settings portal's Read as xdg-desktop-portal does,
// each value wrapped in two variants, or in one when single is set.
type fakePortal struct {
	values map[string]any
	single bool
}

func (p fakePortal) Read(namespace, key string) (dbus.Variant, *dbus.Error) {
	value, ok := p.values[key]
	if namespace != "org.gnome.desktop.interface" || !ok {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.portal.Error.NotFound", []any{"no such key"})
	}
	if p.single {
		return dbus.MakeVariant(value), nil
	}
	return dbus.MakeVariant(dbus.MakeVariant(value)), nil
}

// startBus runs a private dbus-daemon with portal on it, returning its
// address.
func startBus(t *testing.T, portal fakePortal) string {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("no dbus-daemon")
	}
	// The session configuration, with the fake owning the portal's name
	// before any call, so the real portal is never started for it.
	socket := filepath.Join(t.TempDir(), "bus")
	cmd := exec.Command(daemon, "--session", "--address=unix:path="+socket, "--nofork", "--nopidfile", "--print-address=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	address, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Skipf("dbus-daemon did not start: %v", err)
	}
	address = strings.TrimSpace(address)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	server, err := dbus.Connect(address, dbus.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	if err := server.Export(portal, "/org/freedesktop/portal/desktop", "org.freedesktop.portal.Settings"); err != nil {
		t.Fatal(err)
	}
	if reply, err := server.RequestName("org.freedesktop.portal.Desktop", dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("own the portal's name: %v, %v", reply, err)
	}
	return address
}

func readPortal(t *testing.T, address string) cursorSettings {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return portalCursorSettings(ctx, func(key string) string {
		if key == "DBUS_SESSION_BUS_ADDRESS" {
			return address
		}
		return ""
	})
}

// The cursor theme and size come from the settings portal as SDL's Wayland
// driver reads them, and XCURSOR_THEME and XCURSOR_SIZE fill in what it
// lacks.
func TestPortalCursorSettings(t *testing.T) {
	address := startBus(t, fakePortal{values: map[string]any{"cursor-theme": "Fixture", "cursor-size": int32(48)}})
	if got, want := readPortal(t, address), (cursorSettings{theme: "Fixture", size: 48}); got != want {
		t.Fatalf("portal gave %+v, want %+v", got, want)
	}
	env := map[string]string{"XCURSOR_THEME": "Env", "XCURSOR_SIZE": "32"}
	getenv := func(key string) string { return env[key] }

	address = startBus(t, fakePortal{values: map[string]any{"cursor-theme": "Fixture"}})
	got := waylandCursorSettings(readPortal(t, address), getenv)
	if want := (cursorSettings{theme: "Fixture", size: 32}); got != want {
		t.Fatalf("portal without a size gave %+v, want %+v", got, want)
	}

	// SDL takes only Read's two variants, not ReadOne's one.
	address = startBus(t, fakePortal{values: map[string]any{"cursor-theme": "Fixture", "cursor-size": int32(48)}, single: true})
	if got := readPortal(t, address); got != (cursorSettings{}) {
		t.Fatalf("single variants gave %+v, want nothing", got)
	}
	if got := waylandCursorSettings(readPortal(t, ""), getenv); got != (cursorSettings{theme: "Env", size: 32}) {
		t.Fatalf("no bus gave %+v, want the environment's", got)
	}
}

func TestSessionBusAddress(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/elsewhere", "XDG_RUNTIME_DIR": dir}
	getenv := func(key string) string { return env[key] }
	if got := sessionBusAddress(getenv); got != "unix:path=/run/elsewhere" {
		t.Errorf("with DBUS_SESSION_BUS_ADDRESS: %q", got)
	}
	env["DBUS_SESSION_BUS_ADDRESS"] = "autolaunch:"
	if got := sessionBusAddress(getenv); got != "" {
		t.Errorf("without a socket: %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "bus"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := sessionBusAddress(getenv); got != "" {
		t.Errorf("with a plain file named bus: %q", got)
	}
	socketDir := t.TempDir()
	listener, err := net.Listen("unix", filepath.Join(socketDir, "bus"))
	if err != nil {
		t.Skipf("no unix sockets: %v", err)
	}
	defer listener.Close()
	env["XDG_RUNTIME_DIR"] = socketDir
	if got, want := sessionBusAddress(getenv), "unix:path="+filepath.Join(socketDir, "bus"); got != want {
		t.Errorf("with the runtime folder's socket: %q, want %q", got, want)
	}
}

// The wait for the portal ends at its deadline, which also bounds dialing
// the bus.
func TestAwaitPortalStopsAtItsDeadline(t *testing.T) {
	answered := make(chan cursorSettings, 1)
	answered <- cursorSettings{theme: "Fixture", size: 32}
	if got := awaitPortal(answered, time.Now().Add(time.Second)); got != (cursorSettings{theme: "Fixture", size: 32}) {
		t.Fatalf("answered portal gave %+v", got)
	}
	start := time.Now()
	if got := awaitPortal(make(chan cursorSettings), start.Add(20*time.Millisecond)); got != (cursorSettings{}) || time.Since(start) > 2*time.Second {
		t.Fatalf("silent portal gave %+v after %v", got, time.Since(start))
	}
}

func TestEnvCursorSettings(t *testing.T) {
	env := map[string]string{"XCURSOR_THEME": "Env", "XCURSOR_SIZE": "-4"}
	if got := envCursorSettings(func(key string) string { return env[key] }); got != (cursorSettings{theme: "Env"}) {
		t.Errorf("got %+v", got)
	}
}
