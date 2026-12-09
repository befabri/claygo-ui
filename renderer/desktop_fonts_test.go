package renderer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopFontDescriptions(t *testing.T) {
	for _, test := range []struct{ description, family string }{
		{"Adwaita Sans 11", "Adwaita Sans"},
		{"Noto Sans Semi-Bold Italic 10.5", "Noto Sans"},
		{"CaskaydiaMono Nerd Font 12px", "CaskaydiaMono Nerd Font"},
		{"Noto Sans 12 @wght=500", "Noto Sans"},
		{"Noto Sans 12 #tnum=1", "Noto Sans"},
		{"Book, 12", "Book"},
		{"", ""},
	} {
		if got := desktopFontFamily(test.description); got != test.family {
			t.Errorf("family(%q) = %q, want %q", test.description, got, test.family)
		}
	}
}

func TestDesktopFontsPreferGTKSettingsThenGSettings(t *testing.T) {
	dir := t.TempDir()
	query := func(key string) string {
		switch key {
		case "font-name":
			return "Adwaita Sans 11"
		case "monospace-font-name":
			return "Adwaita Mono 11"
		default:
			t.Fatalf("unexpected desktop setting %s", key)
			return ""
		}
	}
	if got := readDesktopFonts(dir, query); got != (desktopFonts{sans: "Adwaita Sans", mono: "Adwaita Mono"}) {
		t.Fatalf("GSettings preference = %#v", got)
	}
	for version, family := range map[string]string{"gtk-3.0": "User Sans", "gtk-4.0": "Other Sans"} {
		folder := filepath.Join(dir, version)
		if err := os.Mkdir(folder, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "settings.ini"), []byte("[Other]\ngtk-font-name=Ignored 10\n[Settings]\ngtk-font-name = "+family+" 13\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if got := readDesktopFonts(dir, query); got != (desktopFonts{sans: "User Sans", mono: "Adwaita Mono"}) {
		t.Fatalf("GTK preference = %#v", got)
	}
}

func TestDesktopFontTakesPriorityOverGenericFontconfig(t *testing.T) {
	clearFontOverrides(t)
	dir := t.TempDir()
	preferred := testFontFile(t, dir, "desktop.ttf")
	generic := testFontFile(t, dir, "generic.ttf")
	fonts := desktopFonts{sans: "User Sans", mono: "User Mono"}
	var patterns []string
	sets, err := discoverFonts(fonts, func(pattern string) []fontSource {
		patterns = append(patterns, pattern)
		switch pattern {
		case "User Sans,sans-serif:weight=regular", "User Sans,sans-serif:weight=bold", "User Mono,monospace:weight=regular", "User Mono,monospace:weight=bold":
			return []fontSource{{path: preferred}}
		default:
			return []fontSource{{path: generic}}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	for slot, set := range sets {
		if set.primary.path != preferred {
			t.Errorf("slot %d selected generic font over desktop font: patterns %v", slot, patterns)
		}
	}
	// Explicit paths still win over the desktop preference.
	t.Setenv("CLAYGO_UI_FONT", generic)
	sets, err = discoverFonts(fonts, func(string) []fontSource { return []fontSource{{path: preferred}} })
	if err != nil || sets[0].primary.path != generic {
		t.Fatalf("explicit override lost precedence: %#v, %v", sets[0], err)
	}
}

func TestDesktopFontPatternEscapesFamily(t *testing.T) {
	fonts := desktopFonts{sans: `Family-Test:Name`}
	if got := fonts.pattern(0, "sans-serif:weight=bold"); got != `Family\-Test\:Name,sans-serif:weight=bold` {
		t.Fatalf("unescaped family pattern %q", got)
	}
	if got := fonts.pattern(2, "monospace:weight=regular"); got != "monospace:weight=regular" {
		t.Fatalf("missing desktop preference did not use generic alias: %q", got)
	}
}
