// Package icons resolves XDG icon names to local raster or SVG files.
package icons

import (
	"bufio"
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Options configures a Resolver.
type Options struct {
	Roots        []string
	Themes       []string
	SVGSupported *bool
}

type candidate struct {
	path  string
	score int
}

// Resolver maps XDG icon references to supported local files.
type Resolver struct {
	// scanned closes once exact and folded hold every icon found.
	scanned chan struct{}
	exact   map[string]candidate
	folded  map[string]candidate
	svg     bool
}

// New returns a Resolver built from options. The icon directories are walked
// on another goroutine, so a caller that is starting up does not wait for
// them; the first name resolved does.
func New(options Options) *Resolver {
	if len(options.Roots) == 0 {
		options.Roots = defaultRoots()
	}
	if len(options.Themes) == 0 {
		options.Themes = defaultThemes()
	}
	svgSupported := options.SVGSupported != nil && *options.SVGSupported
	if options.SVGSupported == nil {
		_, err := exec.LookPath("rsvg-convert")
		svgSupported = err == nil
	}
	resolver := &Resolver{
		scanned: make(chan struct{}),
		exact:   make(map[string]candidate), folded: make(map[string]candidate), svg: svgSupported,
	}
	themeRanks := make(map[string]int, len(options.Themes))
	for index, theme := range options.Themes {
		themeRanks[strings.ToLower(theme)] = index
	}
	go func() {
		defer close(resolver.scanned)
		for rootIndex, root := range uniquePaths(options.Roots) {
			resolver.scan(root, rootIndex, themeRanks)
		}
	}()
	return resolver
}

// Resolve returns the local file for reference, or an empty string when none exists.
func (r *Resolver) Resolve(reference string) string {
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return ""
	}
	if filepath.IsAbs(reference) {
		path := filepath.Clean(reference)
		if r.supported(path) && regularFile(path) {
			return path
		}
		return ""
	}
	name := reference
	if supported(reference) {
		name = strings.TrimSuffix(reference, filepath.Ext(reference))
	}
	<-r.scanned
	if found, ok := r.exact[name]; ok {
		return found.path
	}
	if found, ok := r.folded[strings.ToLower(name)]; ok {
		return found.path
	}
	return ""
}

func (r *Resolver) scan(root string, rootIndex int, themeRanks map[string]int) {
	root = filepath.Clean(root)
	_ = filepath.WalkDir(root, func(path string, item os.DirEntry, err error) error {
		if err != nil {
			if item != nil && item.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if item.IsDir() {
			return nil
		}
		if !r.supported(path) {
			return nil
		}
		if item.Type()&os.ModeSymlink != 0 && !regularFile(path) {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		parts := strings.Split(filepath.ToSlash(relative), "/")
		name := strings.TrimSuffix(item.Name(), filepath.Ext(item.Name()))
		next := candidate{path: path, score: candidateScore(parts, filepath.Ext(path), rootIndex, themeRanks)}
		if existing, ok := r.exact[name]; !ok || betterCandidate(next, existing) {
			r.exact[name] = next
		}
		folded := strings.ToLower(name)
		if existing, ok := r.folded[folded]; !ok || betterCandidate(next, existing) {
			r.folded[folded] = next
		}
		return nil
	})
}

func (r *Resolver) supported(path string) bool {
	extension := strings.ToLower(filepath.Ext(path))
	return extension == ".png" || (extension == ".svg" && r.svg)
}

func candidateScore(parts []string, extension string, rootIndex int, themeRanks map[string]int) int {
	score := 100_000 - rootIndex*10_000
	if len(parts) > 1 {
		if rank, ok := themeRanks[strings.ToLower(parts[0])]; ok {
			score += 4_000 - rank*250
		}
	}
	for _, part := range parts {
		switch strings.ToLower(part) {
		case "apps":
			score += 1_000
		case "mimetypes", "actions", "status", "devices", "places":
			score += 100
		case "symbolic":
			score -= 100
		case "scalable":
			score += 550
		default:
			if size, ok := iconSize(part); ok {
				distance := size - 96
				if distance < 0 {
					distance = -distance
				}
				score += 700 - min(distance, 700)
			}
		}
	}
	if strings.EqualFold(extension, ".png") {
		score += 80
	}
	return score
}

func iconSize(component string) (int, bool) {
	base, _, _ := strings.Cut(component, "@")
	width, height, ok := strings.Cut(strings.ToLower(base), "x")
	if !ok {
		return 0, false
	}
	w, err := strconv.Atoi(width)
	if err != nil {
		return 0, false
	}
	h, err := strconv.Atoi(height)
	if err != nil || w <= 0 || h <= 0 {
		return 0, false
	}
	return min(w, h), true
}

func betterCandidate(left, right candidate) bool {
	return left.score > right.score || (left.score == right.score && left.path < right.path)
}

func supported(path string) bool {
	extension := strings.ToLower(filepath.Ext(path))
	return extension == ".png" || extension == ".svg"
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func defaultRoots() []string {
	home, _ := os.UserHomeDir()
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" && home != "" {
		dataHome = filepath.Join(home, ".local", "share")
	}
	roots := make([]string, 0, 8)
	if home != "" {
		roots = append(roots, filepath.Join(home, ".icons"))
	}
	if dataHome != "" {
		roots = append(roots, filepath.Join(dataHome, "icons"))
	}
	dataDirs := cmp.Or(os.Getenv("XDG_DATA_DIRS"), "/usr/local/share:/usr/share")
	for _, directory := range filepath.SplitList(dataDirs) {
		if directory != "" {
			roots = append(roots, filepath.Join(directory, "icons"))
		}
	}
	for _, directory := range filepath.SplitList(dataDirs) {
		if directory != "" {
			roots = append(roots, filepath.Join(directory, "pixmaps"))
		}
	}
	return roots
}

func defaultThemes() []string {
	themes := []string{strings.TrimSpace(os.Getenv("CLAYGO_UI_ICON_THEME"))}
	if configured := gtkIconTheme(); configured != "" {
		themes = append(themes, configured)
	}
	themes = append(themes, "Adwaita", "hicolor", "AdwaitaLegacy", "locolor")
	return uniqueStrings(themes)
}

func gtkIconTheme() string {
	config, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	for _, version := range []string{"gtk-4.0", "gtk-3.0"} {
		file, err := os.Open(filepath.Join(config, version, "settings.ini"))
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			key, value, ok := strings.Cut(strings.TrimSpace(scanner.Text()), "=")
			if ok && strings.EqualFold(strings.TrimSpace(key), "gtk-icon-theme-name") {
				file.Close()
				return strings.Trim(strings.TrimSpace(value), "\"'")
			}
		}
		if scanner.Err() != nil {
			file.Close()
			continue
		}
		file.Close()
	}
	return ""
}

func uniquePaths(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	result := make([]string, 0, len(paths))
	for _, path := range paths {
		if path = filepath.Clean(strings.TrimSpace(path)); path != "." && !seen[path] {
			seen[path] = true
			result = append(result, path)
		}
	}
	return result
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		key := strings.ToLower(value)
		if value != "" && !seen[key] {
			seen[key] = true
			result = append(result, value)
		}
	}
	return result
}
