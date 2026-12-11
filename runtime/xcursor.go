package runtime

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"unicode"
)

const (
	xcursorMagic        = 0x72756358 // "Xcur"
	xcursorImageType    = 0xfffd0002
	xcursorImageHeader  = 36
	xcursorMaxImageSize = 0x7fff
	// xcursorMaxEntries is libXcursor's limit on a file's table of contents.
	xcursorMaxEntries = 0x10000
	// xcursorMaxFile and indexThemeMaxFile bound what is read of a theme.
	xcursorMaxFile    = 32 << 20
	indexThemeMaxFile = 1 << 20
)

// themeCursor loads cursor name from the Xcursor theme, as libXcursor finds
// it: theme, else the default theme, and the themes they inherit, in the
// folders of XCURSOR_PATH. It returns nil when no theme has the cursor.
func themeCursor(getenv func(string) string, theme, name string) ([]cursorPicture, error) {
	file := findThemeCursor(xcursorPath(getenv), theme, name)
	if file == "" {
		return nil, nil
	}
	data, err := readRegularFile(file, xcursorMaxFile)
	if err != nil {
		return nil, err
	}
	pictures, err := parseXcursor(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return pictures, nil
}

// readRegularFile reads file, which must be a regular file of at most limit
// bytes, so that a fifo or a device in a theme cannot block or exhaust the
// reader. It opens without blocking, as opening a fifo would, and checks
// what it opened.
func readRegularFile(file string, limit int64) ([]byte, error) {
	f, err := openNonBlocking(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", file)
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("%s: larger than %d bytes", file, limit)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: larger than %d bytes", file, limit)
	}
	return data, nil
}

// xcursorPath lists the folders themes are looked up in: XCURSOR_PATH,
// else the user's icon folders and the system's. As in libXcursor, a
// leading ~ stands for HOME, so ~x is HOME/x, and a relative folder is taken
// from the root. Xcursor paths are Unix paths on every system.
func xcursorPath(getenv func(string) string) []string {
	home := getenv("HOME")
	var folders []string
	if list := getenv("XCURSOR_PATH"); list != "" {
		folders = strings.Split(list, ":")
	} else {
		dataHome := getenv("XDG_DATA_HOME")
		if !path.IsAbs(dataHome) {
			dataHome = "~/.local/share"
		}
		folders = []string{dataHome + "/icons", "~/.icons", "/usr/share/icons", "/usr/share/pixmaps"}
	}
	expanded := folders[:0]
	for _, folder := range folders {
		if folder == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(folder, "~"); ok {
			if home == "" {
				continue
			}
			folder = path.Join(home, rest)
		}
		expanded = append(expanded, path.Join("/", folder))
	}
	return expanded
}

// findThemeCursor returns the file of cursor name in theme or a theme it
// inherits, else in the default theme, or "" when none has it.
func findThemeCursor(folders []string, theme, name string) string {
	scanned := make(map[string]bool)
	if theme != "" {
		if file := scanTheme(folders, theme, name, scanned); file != "" {
			return file
		}
	}
	return scanTheme(folders, "default", name, scanned)
}

// scanTheme looks for name in the first folder holding the theme that has
// it, then in the themes the first index.theme found names, depth first.
func scanTheme(folders []string, theme, name string, scanned map[string]bool) string {
	if scanned[theme] {
		return ""
	}
	scanned[theme] = true
	var inherits []string
	for _, folder := range folders {
		dir := path.Join(folder, theme)
		file := path.Join(dir, "cursors", name)
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
			return file
		}
		if inherits == nil {
			inherits = themeInherits(path.Join(dir, "index.theme"))
		}
	}
	for _, parent := range inherits {
		if file := scanTheme(folders, parent, name, scanned); file != "" {
			return file
		}
	}
	return ""
}

// themeInherits reads the Inherits key of an index.theme, as libXcursor
// does: the first line that sets it, its themes split at commas,
// semicolons and spaces.
func themeInherits(file string) []string {
	data, err := readRegularFile(file, indexThemeMaxFile)
	if err != nil {
		return nil
	}
	for line := range strings.Lines(string(data)) {
		value, ok := strings.CutPrefix(line, "Inherits")
		if !ok {
			continue
		}
		if value, ok = strings.CutPrefix(strings.TrimLeft(value, " "), "="); ok {
			return strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) })
		}
	}
	return nil
}

// parseXcursor reads the images of an Xcursor file, the first frame of each
// nominal size, smallest first. Images may not share a chunk, and all of
// them together may hold no more pixels than the file has room for, so what
// is decoded is never larger than the file.
func parseXcursor(data []byte) ([]cursorPicture, error) {
	le := binary.LittleEndian
	if len(data) < 16 || le.Uint32(data) != xcursorMagic {
		return nil, errors.New("not an Xcursor file")
	}
	header, count := uint64(le.Uint32(data[4:])), uint64(le.Uint32(data[12:]))
	if count > xcursorMaxEntries {
		return nil, fmt.Errorf("%d Xcursor table entries, more than %d", count, xcursorMaxEntries)
	}
	if header < 16 || header+count*12 > uint64(len(data)) {
		return nil, errors.New("truncated Xcursor table of contents")
	}
	var pictures []cursorPicture
	sizes := make(map[uint32]bool)
	positions := make(map[uint32]bool)
	budget := uint64(len(data))
	for i := range count {
		entry := data[header+12*i:]
		if le.Uint32(entry) != xcursorImageType {
			continue
		}
		size, position := le.Uint32(entry[4:]), le.Uint32(entry[8:])
		if positions[position] {
			return nil, fmt.Errorf("Xcursor images share the chunk at %d", position)
		}
		positions[position] = true
		if sizes[size] {
			continue
		}
		sizes[size] = true
		picture, err := parseXcursorImage(data, uint64(position), budget)
		if err != nil {
			return nil, err
		}
		budget -= uint64(len(picture.image.Pix))
		picture.size = int(min(size, xcursorMaxImageSize))
		pictures = append(pictures, picture)
	}
	if len(pictures) == 0 {
		return nil, errors.New("no images in Xcursor file")
	}
	slices.SortStableFunc(pictures, func(a, b cursorPicture) int { return a.size - b.size })
	return pictures, nil
}

// parseXcursorImage reads the image chunk at position, whose pixels are
// premultiplied ARGB, if it decodes to at most budget bytes.
func parseXcursorImage(data []byte, position, budget uint64) (cursorPicture, error) {
	le := binary.LittleEndian
	if position+xcursorImageHeader > uint64(len(data)) {
		return cursorPicture{}, errors.New("truncated Xcursor image")
	}
	chunk := data[position:]
	header := uint64(le.Uint32(chunk))
	width, height := le.Uint32(chunk[16:]), le.Uint32(chunk[20:])
	hotX, hotY := le.Uint32(chunk[24:]), le.Uint32(chunk[28:])
	if header < xcursorImageHeader || le.Uint32(chunk[4:]) != xcursorImageType {
		return cursorPicture{}, errors.New("bad Xcursor image header")
	}
	if width == 0 || height == 0 || width > xcursorMaxImageSize || height > xcursorMaxImageSize || hotX > width || hotY > height {
		return cursorPicture{}, fmt.Errorf("bad Xcursor image %dx%d with hotspot %d,%d", width, height, hotX, hotY)
	}
	if position+header+uint64(width)*uint64(height)*4 > uint64(len(data)) {
		return cursorPicture{}, errors.New("truncated Xcursor image")
	}
	if uint64(width)*uint64(height)*4 > budget {
		return cursorPicture{}, errors.New("Xcursor images overlap")
	}
	pixels := chunk[header:]
	picture := image.NewNRGBA(image.Rect(0, 0, int(width), int(height)))
	for i := range int(width * height) {
		argb := le.Uint32(pixels[4*i:])
		picture.Pix[4*i], picture.Pix[4*i+1], picture.Pix[4*i+2], picture.Pix[4*i+3] = unpremultiply(argb)
	}
	return cursorPicture{
		image: picture,
		hotX:  min(int(hotX), int(width)-1),
		hotY:  min(int(hotY), int(height)-1),
	}, nil
}

// unpremultiply splits a premultiplied ARGB pixel into straight RGBA.
func unpremultiply(argb uint32) (r, g, b, a uint8) {
	alpha := argb >> 24
	if alpha == 0 {
		return 0, 0, 0, 0
	}
	channel := func(shift uint) uint8 {
		return uint8(min(((argb>>shift&0xff)*255+alpha/2)/alpha, 255))
	}
	return channel(16), channel(8), channel(0), uint8(alpha)
}
