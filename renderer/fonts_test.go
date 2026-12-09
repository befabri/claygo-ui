package renderer

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/Zyko0/go-sdl3/ttf"
)

func clearFontOverrides(t *testing.T) {
	t.Helper()
	for _, name := range []string{"CLAYGO_UI_FONT", "CLAYGO_UI_FONT_BOLD", "CLAYGO_UI_FONT_MONO", "CLAYGO_UI_FONT_MONO_BOLD", "CLAYGO_UI_FONT_FALLBACK", "CLAYGO_UI_FONT_FALLBACK_BOLD"} {
		t.Setenv(name, "")
	}
}

func testFontFile(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFontconfigMatchesKeepFacesAndRejectBitmapFonts(t *testing.T) {
	dir := t.TempDir()
	collection := testFontFile(t, dir, "user font.ttc")
	bitmap := testFontFile(t, dir, "emoji.ttf")
	output := fmt.Sprintf("%s\t2\tTrue\n%s\t0\tFalse\n%s\t1\tTrue\n%s\t2\tTrue\n%s\t-1\tTrue\n%s\tbad\tTrue\n%s\t0\tTrue\ninvalid\n",
		collection, bitmap, collection, collection, collection, collection, filepath.Join(dir, "missing.ttf"))
	want := []fontSource{{path: collection, index: 2}, {path: collection, index: 1}}
	if got := parseFontMatches(output); !slices.Equal(got, want) {
		t.Fatalf("matches = %#v, want %#v", got, want)
	}
}

func TestFontDiscoveryUsesUserPreferencesAndOverrides(t *testing.T) {
	clearFontOverrides(t)
	dir := t.TempDir()
	regular := fontSource{path: testFontFile(t, dir, "preferred.ttf")}
	bold := fontSource{path: testFontFile(t, dir, "preferred-bold.ttf")}
	mono := fontSource{path: testFontFile(t, dir, "preferred-mono.ttc"), index: 3}
	monoBold := fontSource{path: mono.path, index: 4}
	fallback := fontSource{path: testFontFile(t, dir, "fallback.ttc"), index: 2}
	want := [4]fontSource{regular, bold, mono, monoBold}
	match := func(pattern string) []fontSource {
		primary := regular
		switch pattern {
		case "sans-serif:weight=bold":
			primary = bold
		case "monospace:weight=regular":
			primary = mono
		case "monospace:weight=bold":
			primary = monoBold
		case "sans-serif:weight=regular":
		default:
			t.Fatalf("unexpected pattern %q", pattern)
		}
		return []fontSource{primary, fallback}
	}
	sets, err := discoverFonts(desktopFonts{}, match)
	if err != nil {
		t.Fatal(err)
	}
	for slot, set := range sets {
		if set.primary != want[slot] || !slices.Equal(set.fallbacks, []fontSource{want[slot], fallback}) {
			t.Errorf("slot %d = %#v", slot, set)
		}
	}
	custom := testFontFile(t, dir, "custom.ttf")
	t.Setenv("CLAYGO_UI_FONT", custom)
	t.Setenv("CLAYGO_UI_FONT_FALLBACK", fallback.path+":"+custom+":"+fallback.path)
	// A nonempty override replaces the default even when no file exists.
	t.Setenv("CLAYGO_UI_FONT_FALLBACK_BOLD", filepath.Join(dir, "missing.ttf"))
	sets, err = discoverFonts(desktopFonts{}, match)
	if err != nil {
		t.Fatal(err)
	}
	if sets[0].primary != (fontSource{path: custom}) || sets[2].primary != mono {
		t.Fatalf("primary overrides = %#v", sets)
	}
	for _, slot := range []int{0, 2} {
		if !slices.Equal(sets[slot].fallbacks, []fontSource{{path: fallback.path}, {path: custom}}) {
			t.Fatalf("fallback override for slot %d = %#v", slot, sets[slot].fallbacks)
		}
	}
	if len(sets[1].fallbacks) != 0 || len(sets[3].fallbacks) != 0 {
		t.Fatal("invalid explicit fallback override restored defaults")
	}
}

func TestFontDiscoveryWithoutFontconfig(t *testing.T) {
	clearFontOverrides(t)
	dir := t.TempDir()
	custom := testFontFile(t, dir, "custom.ttf")
	for _, name := range []string{"CLAYGO_UI_FONT", "CLAYGO_UI_FONT_BOLD", "CLAYGO_UI_FONT_MONO", "CLAYGO_UI_FONT_MONO_BOLD"} {
		t.Setenv(name, custom)
	}
	t.Setenv("PATH", dir)
	sets, err := discoverFonts(desktopFonts{}, matchSystemFonts)
	if err != nil {
		t.Fatal(err)
	}
	for slot, set := range sets {
		if set.primary.path != custom {
			t.Fatalf("slot %d lost explicit font without Fontconfig", slot)
		}
	}
}

func TestFontconfigHonorsUserConfiguration(t *testing.T) {
	if _, err := exec.LookPath("fc-match"); err != nil {
		t.Skip("Fontconfig unavailable")
	}
	// Use an installed file, but an isolated configuration that makes it the
	// preferred sans face. This exercises the real command and inherited config.
	installed := firstFontPath(legacyFontPaths[2]...)
	if installed == "" {
		t.Skip("no fixture font installed")
	}
	dir := t.TempDir()
	fontDir := filepath.Join(dir, "fonts")
	if err := os.Mkdir(fontDir, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(fontDir, "preferred.ttf")
	if err := os.Symlink(installed, link); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "fonts.conf")
	if err := os.WriteFile(config, []byte(fmt.Sprintf(`<?xml version="1.0"?><!DOCTYPE fontconfig SYSTEM "urn:fontconfig:fonts.dtd"><fontconfig><dir>%s</dir><cachedir>%s</cachedir></fontconfig>`, fontDir, filepath.Join(dir, "cache"))), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FONTCONFIG_FILE", config)
	clearFontOverrides(t)
	sets, err := discoverFonts(desktopFonts{}, matchSystemFonts)
	if err != nil {
		t.Fatal(err)
	}
	for slot, set := range sets {
		if set.primary.path != link {
			t.Errorf("slot %d ignored user Fontconfig: %#v", slot, set.primary)
		}
	}
}

func initFontTest(t *testing.T) {
	t.Helper()
	loaded := slices.ContainsFunc([]string{os.Getenv("SDL3_LIBRARY"), "libSDL3.so.0", "libSDL3.so"},
		func(path string) bool { return path != "" && sdl.LoadLibrary(path) == nil })
	if !loaded {
		t.Skip("SDL3 unavailable")
	}
	if err := sdl.Init(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		sdl.Quit()
		_ = sdl.CloseLibrary()
		runtime.UnlockOSThread()
	})
	if err := ttf.LoadLibrary(ttf.Path()); err != nil {
		t.Skipf("SDL3_ttf unavailable: %v", err)
	}
	if err := ttf.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ttf.Quit()
		_ = ttf.CloseLibrary()
	})
}

func TestSystemFallbackFontsStayWithinTextSize(t *testing.T) {
	initFontTest(t)
	clearFontOverrides(t)
	sets, err := discoverSystemFonts()
	if err != nil {
		t.Skipf("no installed fonts: %v", err)
	}
	r := &Renderer{
		fontSets: sets, fonts: make(map[fontKey]*ttf.Font), fallbacks: make(map[fallbackFace]*ttf.Font),
		backed: make(map[fontKey]bool), scale: pixelScale{x: 1, y: 1, density: 1},
	}
	t.Cleanup(r.destroyFonts)
	for slot := range uint16(4) {
		t.Logf("slot %d uses %s (face %d)", slot, sets[slot].primary.path, sets[slot].primary.index)
		for _, size := range []uint16{12, 24} {
			key := fontKey{id: slot, size: size}
			if _, err := r.fontFor(key, "Live music"); err != nil {
				t.Fatal(err)
			}
			if r.backed[key] {
				t.Fatalf("slot %d at %dpx opened fallbacks for text its primary face draws", slot, size)
			}
			const emoji = "Live 🔴 music 🎵 shark 🦈"
			font, err := r.fontFor(key, emoji)
			if err != nil {
				t.Fatal(err)
			}
			width, height, err := font.StringSize(emoji)
			if err != nil || width <= 0 || height > int32(size*2) {
				t.Fatalf("slot %d at %dpx measures %dx%d: %v", slot, size, width, height, err)
			}
		}
	}
}

func TestBitmapEmojiCannotExpandLabels(t *testing.T) {
	initFontTest(t)
	path := firstFontPath("/usr/share/fonts/noto/NotoColorEmoji.ttf", "/usr/share/fonts/truetype/noto/NotoColorEmoji.ttf")
	if path == "" {
		t.Skip("bitmap emoji fixture unavailable")
	}
	font, err := openFont(fontSource{path: path}, 12, ttf.HINTING_NORMAL)
	if font != nil {
		font.Close()
		t.Fatal("accepted bitmap emoji as a scalable fallback")
	}
	if err == nil || !strings.Contains(err.Error(), "bitmap-only") {
		t.Fatalf("expected bitmap rejection, got %v", err)
	}
}

func TestOpenFontPreservesCollectionFace(t *testing.T) {
	initFontTest(t)
	path := firstFontPath("/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc", "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc")
	if path == "" {
		t.Skip("font collection fixture unavailable")
	}
	first, err := openFont(fontSource{path: path}, 12, ttf.HINTING_NORMAL)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := openFont(fontSource{path: path, index: 1}, 12, ttf.HINTING_NORMAL)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if first.FamilyName() == second.FamilyName() {
		t.Fatal("collection face index was ignored")
	}
}
