//go:build unix

package runtime

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

// xcursorFixture is one image chunk of an Xcursor file: a square of one
// premultiplied ARGB color.
type xcursorFixture struct {
	nominal, width, height, hotX, hotY uint32
	argb                               uint32
}

// encodeXcursor writes an Xcursor file of images, with a comment chunk
// listed first that readers skip.
func encodeXcursor(images []xcursorFixture) []byte {
	le := binary.LittleEndian
	count := uint32(len(images) + 1)
	data := le.AppendUint32(nil, xcursorMagic)
	data = le.AppendUint32(data, 16)
	data = le.AppendUint32(data, 0x10000)
	data = le.AppendUint32(data, count)
	position := 16 + 12*count
	comment := []byte("fixture")
	data = le.AppendUint32(data, 0xfffe0001)
	data = le.AppendUint32(data, 1)
	data = le.AppendUint32(data, position)
	position += 20 + uint32(len(comment))
	for _, image := range images {
		data = le.AppendUint32(data, xcursorImageType)
		data = le.AppendUint32(data, image.nominal)
		data = le.AppendUint32(data, position)
		position += xcursorImageHeader + 4*image.width*image.height
	}
	for _, field := range []uint32{20, 0xfffe0001, 1, 1, uint32(len(comment))} {
		data = le.AppendUint32(data, field)
	}
	data = append(data, comment...)
	for _, image := range images {
		for _, field := range []uint32{xcursorImageHeader, xcursorImageType, image.nominal, 1, image.width, image.height, image.hotX, image.hotY, 50} {
			data = le.AppendUint32(data, field)
		}
		for range image.width * image.height {
			data = le.AppendUint32(data, image.argb)
		}
	}
	return data
}

func writeXcursor(t *testing.T, file string, images []xcursorFixture) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, encodeXcursor(images), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeIndexTheme(t *testing.T, dir, inherits string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	index := "[Icon Theme]\nName=Fixture\nComment=Inherits nothing here\n" + inherits + "\n"
	if err := os.WriteFile(filepath.Join(dir, "index.theme"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The parser keeps the first frame of each nominal size, smallest first,
// with straight alpha and its hotspot, and skips other chunks.
func TestParseXcursorReadsEachSizesFirstFrame(t *testing.T) {
	data := encodeXcursor([]xcursorFixture{
		{nominal: 32, width: 32, height: 32, hotX: 14, hotY: 13, argb: 0x80400000},
		{nominal: 24, width: 24, height: 24, hotX: 11, hotY: 10, argb: 0xff102030},
		{nominal: 24, width: 24, height: 24, hotX: 1, hotY: 1, argb: 0xffffffff},
		{nominal: 48, width: 48, height: 48, hotX: 48, hotY: 0, argb: 0},
	})
	pictures, err := parseXcursor(data)
	if err != nil {
		t.Fatal(err)
	}
	var sizes []int
	for _, picture := range pictures {
		sizes = append(sizes, picture.size)
	}
	if !slices.Equal(sizes, []int{24, 32, 48}) {
		t.Fatalf("sizes %v, want 24, 32 and 48", sizes)
	}
	first := pictures[0]
	if first.width() != 24 || first.hotX != 11 || first.hotY != 10 {
		t.Fatalf("24 is %dx%d hot at %d,%d, want the first frame's 24x24 at 11,10", first.width(), first.height(), first.hotX, first.hotY)
	}
	if got := first.image.NRGBAAt(5, 5); got != (color.NRGBA{R: 0x10, G: 0x20, B: 0x30, A: 0xff}) {
		t.Fatalf("opaque pixel %v", got)
	}
	if got := pictures[1].image.NRGBAAt(0, 0); got != (color.NRGBA{R: 0x80, A: 0x80}) {
		t.Fatalf("half-transparent pixel %v, want its color unpremultiplied", got)
	}
	if last := pictures[2]; last.hotX != 47 || last.image.NRGBAAt(0, 0) != (color.NRGBA{}) {
		t.Fatalf("48 is hot at %d and %v, want the hotspot inside and a clear pixel", last.hotX, last.image.NRGBAAt(0, 0))
	}
}

func TestParseXcursorRejectsBrokenFiles(t *testing.T) {
	good := encodeXcursor([]xcursorFixture{{nominal: 24, width: 24, height: 24, argb: 0xff000000}})
	bigHotspot := encodeXcursor([]xcursorFixture{{nominal: 24, width: 24, height: 24, hotX: 25}})
	huge := encodeXcursor([]xcursorFixture{{nominal: 24, width: 0x8000, height: 1}})
	chunk := len(good) - xcursorImageHeader - 24*24*4
	shortHeader := append([]byte(nil), good...)
	binary.LittleEndian.PutUint32(shortHeader[chunk:], 20)
	wrongType := append([]byte(nil), good...)
	binary.LittleEndian.PutUint32(wrongType[chunk+4:], 0xfffe0001)
	for name, data := range map[string][]byte{
		"empty":              nil,
		"not an Xcursor":     append([]byte("PNG\x00"), good[4:]...),
		"truncated table":    good[:20],
		"truncated pixels":   good[:len(good)-1],
		"hotspot outside":    bigHotspot,
		"oversized image":    huge,
		"short image header": shortHeader,
		"wrong chunk type":   wrongType,
		"no image chunks":    encodeXcursor(nil),
		"table past the end": append(good[:12:12], 0xff, 0xff, 0, 0),
		"too many entries":   tooManyEntries(),
		"shared chunk":       sharedChunk(),
		"overlapping images": overlappingImages(),
	} {
		if _, err := parseXcursor(data); err == nil {
			t.Errorf("%s: parsed, want an error", name)
		}
	}
}

// tooManyEntries is a file whose table of contents is longer than
// libXcursor's limit, all of it present.
func tooManyEntries() []byte {
	data := encodeXcursor([]xcursorFixture{{nominal: 24, width: 1, height: 1}})
	binary.LittleEndian.PutUint32(data[12:], xcursorMaxEntries+1)
	return append(data, make([]byte, 12*xcursorMaxEntries)...)
}

// sharedChunk is a file whose two sizes point at the same image.
func sharedChunk() []byte {
	data := encodeXcursor([]xcursorFixture{{nominal: 24, width: 4, height: 4}, {nominal: 32, width: 4, height: 4}})
	first := binary.LittleEndian.Uint32(data[16+12+8:])
	binary.LittleEndian.PutUint32(data[16+24+8:], first)
	return data
}

// overlappingImages is a file whose second image starts four bytes into
// the first's pixels, so that the two would decode to twice what the file
// holds.
func overlappingImages() []byte {
	le := binary.LittleEndian
	data := make([]byte, 80+xcursorImageHeader+64*64*4)
	for i, value := range []uint32{xcursorMagic, 16, 0x10000, 2, xcursorImageType, 24, 40, xcursorImageType, 32, 80} {
		le.PutUint32(data[4*i:], value)
	}
	for _, at := range []int{40, 80} {
		for i, value := range []uint32{xcursorImageHeader, xcursorImageType, 24, 1, 64, 64, 0, 0, 50} {
			le.PutUint32(data[at+4*i:], value)
		}
	}
	return data
}

func TestXcursorPathDefaultsToTheUsersAndSystemsIconFolders(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}
	got := xcursorPath(env(map[string]string{"HOME": "/home/user"}))
	want := []string{"/home/user/.local/share/icons", "/home/user/.icons", "/usr/share/icons", "/usr/share/pixmaps"}
	if !slices.Equal(got, want) {
		t.Fatalf("default path %q, want %q", got, want)
	}
	got = xcursorPath(env(map[string]string{"HOME": "/home/user", "XDG_DATA_HOME": "/data"}))
	if got[0] != "/data/icons" {
		t.Fatalf("path with XDG_DATA_HOME starts at %q, want /data/icons", got[0])
	}
	got = xcursorPath(env(map[string]string{"HOME": "/home/user", "XDG_DATA_HOME": "relative/data"}))
	if got[0] != "/home/user/.local/share/icons" {
		t.Fatalf("path with a relative XDG_DATA_HOME starts at %q, want the default", got[0])
	}
	got = xcursorPath(env(map[string]string{"HOME": "/home/user", "XCURSOR_PATH": "~/cursors::/opt/cursors:~x:relative/icons:~"}))
	if want := []string{"/home/user/cursors", "/opt/cursors", "/home/user/x", "/relative/icons", "/home/user"}; !slices.Equal(got, want) {
		t.Fatalf("XCURSOR_PATH gave %q, want %q", got, want)
	}
	got = xcursorPath(env(map[string]string{"XCURSOR_PATH": "~/cursors:/opt/cursors"}))
	if want := []string{"/opt/cursors"}; !slices.Equal(got, want) {
		t.Fatalf("XCURSOR_PATH without HOME gave %q, want %q", got, want)
	}
}

// A theme's files are read only when they are regular and small enough, so
// that a fifo, a device or a huge file cannot block or exhaust the reader.
func TestReadRegularFileRefusesOthers(t *testing.T) {
	dir := t.TempDir()
	if _, err := readRegularFile(dir, 1<<20); err == nil {
		t.Error("read a folder")
	}
	file := filepath.Join(dir, "five")
	if err := os.WriteFile(file, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readRegularFile(file, 4); err == nil {
		t.Error("read a file past the limit")
	}
	if data, err := readRegularFile(file, 5); err != nil || string(data) != "12345" {
		t.Errorf("read %q, %v", data, err)
	}
	theme := filepath.Join(dir, "Theme")
	if err := os.MkdirAll(filepath.Join(theme, "index.theme"), 0o755); err != nil {
		t.Fatal(err)
	}
	if inherits := themeInherits(filepath.Join(theme, "index.theme")); inherits != nil {
		t.Errorf("a folder named index.theme inherits %q", inherits)
	}
}

// A theme without the cursor passes the lookup to the themes it inherits,
// as the first index.theme along the path names them, and the default
// theme answers last.
func TestThemeCursorFollowsInheritance(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	writeIndexTheme(t, filepath.Join(first, "Child"), "Inherits = Missing, Loop;Parent")
	writeIndexTheme(t, filepath.Join(second, "Child"), "Inherits=Decoy")
	writeIndexTheme(t, filepath.Join(second, "Loop"), "Inherits=Child")
	writeXcursor(t, filepath.Join(second, "Decoy", "cursors", "zoom-in"), []xcursorFixture{{nominal: 16, width: 16, height: 16}})
	writeXcursor(t, filepath.Join(second, "Parent", "cursors", "zoom-in"), []xcursorFixture{{nominal: 30, width: 30, height: 30, hotX: 13, hotY: 12}})
	writeIndexTheme(t, filepath.Join(first, "default"), "Inherits=Base")
	writeXcursor(t, filepath.Join(first, "Base", "cursors", "zoom-out"), []xcursorFixture{{nominal: 36, width: 36, height: 36}})
	writeXcursor(t, filepath.Join(second, "Base", "cursors", "zoom-out"), []xcursorFixture{{nominal: 72, width: 72, height: 72}})

	env := map[string]string{"XCURSOR_PATH": first + ":" + second, "HOME": t.TempDir()}
	getenv := func(key string) string { return env[key] }
	pictures, err := themeCursor(getenv, "Child", "zoom-in")
	if err != nil {
		t.Fatal(err)
	}
	if len(pictures) != 1 || pictures[0].size != 30 || pictures[0].hotX != 13 {
		t.Fatalf("zoom-in %+v, want the parent theme's 30-pixel image", pictures)
	}
	pictures, err = themeCursor(getenv, "Child", "zoom-out")
	if err != nil {
		t.Fatal(err)
	}
	if len(pictures) != 1 || pictures[0].size != 36 {
		t.Fatalf("zoom-out %+v, want the default theme's parent's, from the first folder", pictures)
	}
	if pictures, _ = themeCursor(getenv, "", "zoom-out"); len(pictures) != 1 || pictures[0].size != 36 {
		t.Fatalf("zoom-out without a theme %+v, want the default theme's", pictures)
	}
	if pictures, err = themeCursor(getenv, "", "zoom-in"); pictures != nil || err != nil {
		t.Fatalf("zoom-in from the default theme = %+v, %v; want none", pictures, err)
	}
}

func TestThemeCursorReportsABrokenFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "default", "cursors", "zoom-in")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("Xcur"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"XCURSOR_PATH": dir}
	if pictures, err := themeCursor(func(key string) string { return env[key] }, "", "zoom-in"); err == nil || pictures != nil {
		t.Fatalf("broken file gave %+v, %v; want an error", pictures, err)
	}
}

func TestSDLAtoi(t *testing.T) {
	for value, want := range map[string]int{"": 0, "24": 24, " \t32 ": 32, "+8": 8, "-8": -8, "48px": 48, "big": 0, "9999999999": 1 << 20} {
		if got := sdlAtoi(value); got != want {
			t.Errorf("sdlAtoi(%q) = %d, want %d", value, got, want)
		}
	}
}

// A fifo in a theme is refused without waiting for a writer, wherever it
// stands: as a cursor, as an index.theme, or read directly.
func TestThemeFifosDoNotBlock(t *testing.T) {
	dir := t.TempDir()
	for _, file := range []string{
		filepath.Join(dir, "Fifo", "index.theme"),
		filepath.Join(dir, "Fifo", "cursors", "zoom-in"),
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(file, 0o644); err != nil {
			t.Skipf("no fifos: %v", err)
		}
	}
	done := make(chan error, 1)
	go func() {
		_, err := readRegularFile(filepath.Join(dir, "Fifo", "index.theme"), 1<<20)
		if err == nil {
			done <- errors.New("read a fifo as a file")
			return
		}
		pictures, err := themeCursor(func(key string) string { return map[string]string{"XCURSOR_PATH": dir}[key] }, "Fifo", "zoom-in")
		if pictures != nil || err != nil {
			done <- fmt.Errorf("a fifo theme gave %v, %v", pictures, err)
			return
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a fifo in the theme blocked the reader")
	}
}
