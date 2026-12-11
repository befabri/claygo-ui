package runtime

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo-ui/input"
)

// themeCursorNames names, as cursor themes do, the shapes SDL has no system
// cursor for, which are made from images.
var themeCursorNames = [input.CursorCount]string{
	input.CursorZoomIn:  "zoom-in",
	input.CursorZoomOut: "zoom-out",
}

// cursorCache holds the cursors a window has shown, each made once.
type cursorCache struct {
	driver string
	// premultiply is set where SDL hands a color cursor's pixels to the
	// system as they are, which takes them premultiplied: X11 before SDL
	// 3.4.20.
	premultiply bool
	// settings returns the theme and size SDL shows its own cursors in,
	// for the cursors made from images to match them; nil where SDL takes
	// them from no theme. madeFor calls it once.
	settings func() (cursorSettings, error)
	getenv   func(string) string

	system map[sdl.SystemCursor]*sdl.Cursor
	// made holds the cursors made from images; nil marks one that could
	// not be made.
	made map[madeCursor]*sdl.Cursor
	// themed holds each shape's theme images once read, nil where the
	// theme has none.
	themed map[input.Cursor][]cursorPicture
}

type madeCursor struct {
	cursor input.Cursor
	scale  float32
}

// newCursorCache makes window's cursor cache. On Wayland it starts reading
// the settings portal, as SDL did when it started.
func newCursorCache(window *sdl.Window) *cursorCache {
	driver := sdl.GetCurrentVideoDriver()
	c := newCursorCacheFor(driver, sdl.GetVersion(), os.Getenv)
	switch driver {
	case "wayland":
		portal := make(chan cursorSettings, 1)
		deadline := time.Now().Add(portalTimeout)
		go func() {
			ctx, cancel := context.WithDeadline(context.Background(), deadline)
			defer cancel()
			portal <- portalCursorSettings(ctx, os.Getenv)
		}()
		c.settings = func() (cursorSettings, error) {
			return waylandCursorSettings(awaitPortal(portal, deadline), os.Getenv), nil
		}
	case "x11":
		c.settings = func() (cursorSettings, error) {
			settings, err := x11CursorSettings(window)
			if err != nil {
				return envCursorSettings(os.Getenv), fmt.Errorf("read the cursor theme from libXcursor: %w", err)
			}
			return settings, nil
		}
	}
	return c
}

// portalTimeout bounds the wait for the settings portal.
const portalTimeout = 2 * time.Second

func newCursorCacheFor(driver string, version sdl.Version, getenv func(string) string) *cursorCache {
	return &cursorCache{
		driver:      driver,
		premultiply: driver == "x11" && version < 3_004_020,
		getenv:      getenv,
		system:      make(map[sdl.SystemCursor]*sdl.Cursor),
		made:        make(map[madeCursor]*sdl.Cursor),
		themed:      make(map[input.Cursor][]cursorPicture),
	}
}

func (c *cursorCache) showSystem(shape sdl.SystemCursor) error {
	created := c.system[shape]
	if created == nil {
		var err error
		if created, err = sdl.CreateSystemCursor(shape); err != nil {
			return err
		}
		c.system[shape] = created
	}
	return sdl.SetCursor(created)
}

// madeFor returns cursor made from images for a display scale, nil when it
// cannot be made. Its errors, and the theme's, are returned the first time
// only.
func (c *cursorCache) madeFor(cursor input.Cursor, scale float32) (*sdl.Cursor, error) {
	key := madeCursor{cursor: cursor, scale: scale}
	if made, ok := c.made[key]; ok {
		return made, nil
	}
	sizing := cursorSizing{driver: c.driver, scale: scale}
	var themed []cursorPicture
	var themeErr error
	if c.settings != nil {
		var settings cursorSettings
		settings, themeErr = c.settings()
		c.settings = func() (cursorSettings, error) { return settings, nil }
		sizing.size = settings.size
		var err error
		themed, err = c.theme(cursor, settings.theme)
		themeErr = errors.Join(themeErr, err)
	}
	pictures := sizing.pictures(themed, func(size int) cursorPicture {
		return drawMagnifier(size, cursor == input.CursorZoomIn)
	})
	made, err := createColorCursor(pictures, c.premultiply)
	c.made[key] = made
	if err != nil {
		return nil, errors.Join(themeErr, fmt.Errorf("make the %s cursor: %w", themeCursorNames[cursor], err))
	}
	return made, themeErr
}

// theme returns the cursor theme's images of cursor, read once. A theme
// that cannot be read leaves the cursor to be drawn, and its error is
// returned that once.
func (c *cursorCache) theme(cursor input.Cursor, theme string) ([]cursorPicture, error) {
	if pictures, ok := c.themed[cursor]; ok {
		return pictures, nil
	}
	pictures, err := themeCursor(c.getenv, theme, themeCursorNames[cursor])
	c.themed[cursor] = pictures
	if err != nil {
		return nil, fmt.Errorf("read the %s cursor from the theme: %w", themeCursorNames[cursor], err)
	}
	return pictures, nil
}

func (c *cursorCache) destroy() {
	for shape, cursor := range c.system {
		cursor.Destroy()
		delete(c.system, shape)
	}
	for key, cursor := range c.made {
		if cursor != nil {
			cursor.Destroy()
		}
		delete(c.made, key)
	}
}

// createColorCursor makes a cursor of the first picture, with the others
// as its alternate images, their pixels premultiplied when asked.
func createColorCursor(pictures []cursorPicture, premultiply bool) (*sdl.Cursor, error) {
	surface, err := cursorSurfaces(pictures, premultiply)
	if err != nil {
		return nil, err
	}
	// SDL holds its own references to the surfaces.
	defer surface.Destroy()
	return surface.CreateColorCursor(int32(pictures[0].hotX), int32(pictures[0].hotY))
}

// cursorSurfaces returns the surface of the first picture, holding the
// others as its alternate images.
func cursorSurfaces(pictures []cursorPicture, premultiply bool) (*sdl.Surface, error) {
	surface, err := cursorSurface(pictures[0], premultiply)
	if err != nil {
		return nil, err
	}
	for _, picture := range pictures[1:] {
		alternate, err := cursorSurface(picture, premultiply)
		if err == nil {
			err = surface.AddAlternateImage(alternate)
			alternate.Destroy()
		}
		if err != nil {
			surface.Destroy()
			return nil, err
		}
	}
	return surface, nil
}

// cursorSurface copies picture into an ARGB8888 surface, the format SDL
// makes cursors from, which spares it a conversion.
func cursorSurface(picture cursorPicture, premultiply bool) (*sdl.Surface, error) {
	width, height := picture.width(), picture.height()
	surface, err := sdl.CreateSurface(width, height, sdl.PIXELFORMAT_ARGB8888)
	if err != nil {
		return nil, err
	}
	pixels := surface.Pixels()
	for y := range height {
		row := pixels[y*int(surface.Pitch):]
		for x := range width {
			c := picture.image.NRGBAAt(picture.image.Rect.Min.X+x, picture.image.Rect.Min.Y+y)
			if premultiply {
				c.R, c.G, c.B = premultiplied(c.R, c.A), premultiplied(c.G, c.A), premultiplied(c.B, c.A)
			}
			binary.NativeEndian.PutUint32(row[4*x:], uint32(c.A)<<24|uint32(c.R)<<16|uint32(c.G)<<8|uint32(c.B))
		}
	}
	return surface, nil
}

func premultiplied(channel, alpha uint8) uint8 {
	return uint8((uint32(channel)*uint32(alpha) + 127) / 255)
}
