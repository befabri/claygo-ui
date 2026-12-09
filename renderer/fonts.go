package renderer

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/Zyko0/go-sdl3/ttf"
)

// Fontconfig can select a particular face in a collection or variable font.
// Keep its index with the path through selection, caching, and SDL font opening.
type fontSource struct {
	path  string
	index int64
}

type fontSet struct {
	primary   fontSource
	fallbacks []fontSource
}

// fontSlot is one of the renderer's four faces: the Fontconfig pattern it asks
// for and the variables that name its file and its fallbacks instead.
type fontSlot struct{ pattern, override, fallback string }

var fontSlots = [4]fontSlot{
	{"sans-serif:weight=regular", "CLAYGO_UI_FONT", "CLAYGO_UI_FONT_FALLBACK"},
	{"sans-serif:weight=bold", "CLAYGO_UI_FONT_BOLD", "CLAYGO_UI_FONT_FALLBACK_BOLD"},
	{"monospace:weight=regular", "CLAYGO_UI_FONT_MONO", "CLAYGO_UI_FONT_FALLBACK"},
	{"monospace:weight=bold", "CLAYGO_UI_FONT_MONO_BOLD", "CLAYGO_UI_FONT_FALLBACK_BOLD"},
}

// asksSystem reports whether the slot needs Fontconfig: for its face, its
// fallbacks, or both.
func (slot fontSlot) asksSystem() bool {
	return firstFontPath(os.Getenv(slot.override)) == "" || os.Getenv(slot.fallback) == ""
}

// FontDiscovery is a search for the desktop's fonts begun ahead of the
// renderer that draws with them.
type FontDiscovery struct {
	done chan struct{}
	sets [4]fontSet
	err  error
}

// StartFontDiscovery begins finding the fonts a Renderer draws with. The
// search runs gsettings and fc-match, which takes tens of milliseconds, so a
// caller starts it before creating its window and hands it to New.
func StartFontDiscovery() *FontDiscovery {
	discovery := &FontDiscovery{done: make(chan struct{})}
	go func() {
		defer close(discovery.done)
		discovery.sets, discovery.err = discoverSystemFonts()
	}()
	return discovery
}

func (d *FontDiscovery) wait() ([4]fontSet, error) {
	<-d.done
	return d.sets, d.err
}

// discoverSystemFonts finds the user's fonts, asking Fontconfig for every
// slot at once: each answer is a program run of several milliseconds.
func discoverSystemFonts() ([4]fontSet, error) {
	desktop := userDesktopFonts()
	var patterns []string
	for slot, spec := range fontSlots {
		if spec.asksSystem() {
			patterns = append(patterns, desktop.pattern(slot, spec.pattern))
		}
	}
	return discoverFonts(desktop, ahead(patterns, matchSystemFonts))
}

// ahead starts fetch for every key at once and returns a lookup that waits
// for the answer to a key it started and fetches any other key itself.
func ahead[V any](keys []string, fetch func(string) V) func(string) V {
	type answer struct {
		done  chan struct{}
		value V
	}
	answers := make(map[string]*answer, len(keys))
	for _, key := range keys {
		if answers[key] != nil {
			continue
		}
		pending := &answer{done: make(chan struct{})}
		answers[key] = pending
		go func() {
			defer close(pending.done)
			pending.value = fetch(key)
		}()
	}
	return func(key string) V {
		pending := answers[key]
		if pending == nil {
			return fetch(key)
		}
		<-pending.done
		return pending.value
	}
}

func discoverFonts(desktop desktopFonts, match func(string) []fontSource) ([4]fontSet, error) {
	var sets [4]fontSet
	for slot, spec := range fontSlots {
		set := &sets[slot]
		set.primary.path = firstFontPath(os.Getenv(spec.override))
		fallbackOverride := os.Getenv(spec.fallback)
		var system []fontSource
		if spec.asksSystem() {
			system = match(desktop.pattern(slot, spec.pattern))
		}
		if set.primary.path == "" && len(system) > 0 {
			set.primary = system[0]
		}
		if set.primary.path == "" {
			set.primary.path = firstFontPath(legacyFontPaths[slot]...)
		}
		if set.primary.path == "" && slot > 0 {
			// Bold sans and regular mono can use regular sans; bold mono can
			// use regular mono when no separate face is installed.
			set.primary = sets[0].primary
			if slot == 3 {
				set.primary = sets[2].primary
			}
		}
		if set.primary.path == "" {
			return sets, fmt.Errorf("find a sans-serif font; install Fontconfig and a font, or set CLAYGO_UI_FONT to a TTF or OTF file")
		}
		if fallbackOverride != "" {
			for _, path := range fallbackFontPaths(fallbackOverride) {
				set.fallbacks = append(set.fallbacks, fontSource{path: path})
			}
		} else if len(system) > 0 {
			set.fallbacks = system
		} else {
			for _, path := range fallbackFontPaths("", legacyFallbackPaths[slot%2]...) {
				set.fallbacks = append(set.fallbacks, fontSource{path: path})
			}
		}
	}
	return sets, nil
}

// fc-match applies system and user Fontconfig configuration, including language
// preferences and fallback ordering. Run only during font discovery, with a
// deadline so unavailable/broken discovery still permits explicit or legacy paths.
func matchSystemFonts(pattern string) []fontSource {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "fc-match", "-s", "-f",
		"%{file}\t%{index}\t%{outline}\n", pattern+":outline=true").Output()
	if err != nil {
		return nil
	}
	return parseFontMatches(string(output))
}

func parseFontMatches(output string) []fontSource {
	var sources []fontSource
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Split(line, "\t")
		// Fontconfig's 'scalable' also includes bitmap color fonts. 'outline'
		// distinguishes fonts SDL_ttf can actually size to the requested pixels.
		if len(fields) != 3 || !strings.EqualFold(fields[2], "true") {
			continue
		}
		index, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || index < 0 || index > 0x7fffffff || firstFontPath(fields[0]) == "" {
			continue
		}
		source := fontSource{path: fields[0], index: index}
		if !slices.Contains(sources, source) {
			sources = append(sources, source)
		}
	}
	return sources
}

func openFont(source fontSource, size float32, hinting ttf.HintingFlags) (*ttf.Font, error) {
	props, err := sdl.CreateProperties()
	if err != nil {
		return nil, err
	}
	defer props.Destroy()
	if err := props.SetStringProperty(ttf.PROP_FONT_CREATE_FILENAME_STRING, source.path); err != nil {
		return nil, err
	}
	if err := props.SetNumberProperty(ttf.PROP_FONT_CREATE_FACE_NUMBER, source.index); err != nil {
		return nil, err
	}
	if err := props.SetFloatProperty(ttf.PROP_FONT_CREATE_SIZE_FLOAT, size); err != nil {
		return nil, err
	}
	font, err := ttf.OpenFontWithProperties(props)
	if err != nil {
		return nil, err
	}
	// Also validate explicit paths: a fixed bitmap strike would make ordinary
	// labels expand to the bitmap's native height (often over 100 pixels).
	if !font.IsScalable() {
		font.Close()
		return nil, fmt.Errorf("bitmap-only font cannot scale to %gpx", size)
	}
	font.SetHinting(hinting)
	return font, nil
}

var legacyFontPaths = [4][]string{
	{
		"/usr/share/fonts/liberation/LiberationSans-Regular.ttf",
		"/usr/share/fonts/TTF/DejaVuSans.ttf",
		"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
		"/usr/share/fonts/noto/NotoSans-Regular.ttf",
	},
	{
		"/usr/share/fonts/liberation/LiberationSans-Bold.ttf",
		"/usr/share/fonts/TTF/DejaVuSans-Bold.ttf",
		"/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf",
		"/usr/share/fonts/noto/NotoSans-Bold.ttf",
	},
	{
		"/usr/share/fonts/Adwaita/AdwaitaMono-Regular.ttf",
		"/usr/share/fonts/liberation/LiberationMono-Regular.ttf",
		"/usr/share/fonts/TTF/DejaVuSansMono.ttf",
		"/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf",
	},
	{
		"/usr/share/fonts/Adwaita/AdwaitaMono-Bold.ttf",
		"/usr/share/fonts/liberation/LiberationMono-Bold.ttf",
		"/usr/share/fonts/TTF/DejaVuSansMono-Bold.ttf",
		"/usr/share/fonts/truetype/dejavu/DejaVuSansMono-Bold.ttf",
	},
}

var legacyFallbackPaths = [2][]string{
	{
		"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/google-noto-sans-cjk-fonts/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/noto/NotoSansSymbols2-Regular.ttf",
		"/usr/share/fonts/truetype/noto/NotoSansSymbols2-Regular.ttf",
		"/usr/share/fonts/google-noto/NotoSansSymbols2-Regular.ttf",
		"/usr/share/fonts/TTF/DejaVuSans.ttf",
		"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
		"/usr/share/fonts/dejavu/DejaVuSans.ttf",
	},
	{
		"/usr/share/fonts/noto-cjk/NotoSansCJK-Bold.ttc",
		"/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc",
		"/usr/share/fonts/google-noto-sans-cjk-fonts/NotoSansCJK-Bold.ttc",
		"/usr/share/fonts/noto/NotoSansSymbols2-Regular.ttf",
		"/usr/share/fonts/truetype/noto/NotoSansSymbols2-Regular.ttf",
		"/usr/share/fonts/google-noto/NotoSansSymbols2-Regular.ttf",
		"/usr/share/fonts/TTF/DejaVuSans-Bold.ttf",
		"/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf",
		"/usr/share/fonts/dejavu/DejaVuSans-Bold.ttf",
	},
}
