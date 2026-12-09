package renderer

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type desktopFonts struct {
	sans string
	mono string
}

// Hyprland appearance tools commonly write GTK settings.ini or the GNOME
// interface GSettings keys. Read those before asking Fontconfig for generic
// aliases, which can resolve to a different family from desktop applications.
func userDesktopFonts() desktopFonts {
	configDir, _ := os.UserConfigDir()
	// Each key is a gsettings run; both are asked at once.
	return readDesktopFonts(configDir, ahead([]string{"font-name", "monospace-font-name"}, readInterfaceFont))
}

func readDesktopFonts(configDir string, setting func(string) string) desktopFonts {
	var fonts desktopFonts
	for _, version := range []string{"gtk-3.0", "gtk-4.0"} {
		if configDir == "" {
			break
		}
		data, err := os.ReadFile(filepath.Join(configDir, version, "settings.ini"))
		if err != nil {
			continue
		}
		section := ""
		for line := range strings.SplitSeq(string(data), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
				section = line
				continue
			}
			if section != "[Settings]" {
				continue
			}
			key, value, ok := strings.Cut(line, "=")
			if ok && strings.TrimSpace(key) == "gtk-font-name" && fonts.sans == "" {
				fonts.sans = desktopFontFamily(value)
			}
		}
	}
	if fonts.sans == "" {
		fonts.sans = desktopFontFamily(setting("font-name"))
	}
	fonts.mono = desktopFontFamily(setting("monospace-font-name"))
	return fonts
}

func readInterfaceFont(key string) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "gsettings", "get", "org.gnome.desktop.interface", key).Output()
	if err != nil {
		return ""
	}
	// gsettings prints a GVariant string, enclosed in single or double quotes.
	value := strings.TrimSpace(string(output))
	if len(value) < 2 || (value[0] != '\'' && value[0] != '"') || value[len(value)-1] != value[0] {
		return ""
	}
	value = value[1 : len(value)-1]
	return strings.NewReplacer(`\'`, `'`, `\"`, `"`, `\\`, `\`).Replace(value)
}

// Desktop font settings use Pango descriptions (family, optional style, size).
// Preserve the family; layout controls sizes and the four renderer slots select
// regular/bold weights. A trailing comma disambiguates a family ending in a
// style word, such as "Book,".
func desktopFontFamily(description string) string {
	description = strings.TrimSpace(description)
	for _, marker := range []string{" @", " #"} {
		if before, _, ok := strings.Cut(description, marker); ok {
			description = before
		}
	}
	words := strings.Fields(description)
	if len(words) == 0 {
		return ""
	}
	if _, err := strconv.ParseFloat(strings.TrimSuffix(words[len(words)-1], "px"), 64); err == nil {
		words = words[:len(words)-1]
	}
	for len(words) > 0 {
		style := strings.ToLower(strings.ReplaceAll(words[len(words)-1], "-", ""))
		switch style {
		case "normal", "roman", "regular", "oblique", "italic", "thin", "ultralight", "extralight", "light", "semilight", "demilight", "book", "medium", "semibold", "demibold", "bold", "ultrabold", "extrabold", "heavy", "black", "ultraheavy", "ultrablack", "extrablack", "ultracondensed", "extracondensed", "condensed", "semicondensed", "semiexpanded", "expanded", "extraexpanded", "ultraexpanded", "smallcaps":
			words = words[:len(words)-1]
		default:
			return strings.TrimSuffix(strings.Join(words, " "), ",")
		}
	}
	return ""
}

func (fonts desktopFonts) pattern(slot int, generic string) string {
	family := fonts.sans
	if slot >= 2 {
		family = fonts.mono
	}
	if family == "" {
		return generic
	}
	// Fontconfig patterns have their own escaping, distinct from Pango names.
	family = strings.NewReplacer(`\`, `\\`, "-", `\-`, ":", `\:`).Replace(family)
	fallback, attributes, _ := strings.Cut(generic, ":")
	return family + "," + fallback + ":" + attributes
}
