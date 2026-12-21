package renderer

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/Zyko0/go-sdl3/ttf"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/assets"
	"github.com/befabri/claygo-ui/textutil"
)

const shapeScale = 4

// Keep room for a supersampled circle up to 128 physical pixels across.
// Larger shapes use a temporary buffer for the duration of their upload.
const maxShapeBytes = 1 << 20

const (
	maxIconFileSize   = 16 << 20
	maxIconDimension  = 4096
	iconTextureSize   = 128
	iconLoaderWorkers = 2
	iconQueueSize     = 64
)

type fontKey struct {
	id   uint16
	size uint16
	// measure marks the face opened measureScale times larger that
	// measures subpixel text; see Renderer.measureKey.
	measure bool
}

// fallbackFace shares a font face at a requested size across font slots.
type fallbackFace struct {
	source  fontSource
	size    uint16
	measure bool
}

// measureScale is how much larger the faces that measure subpixel text are
// opened: widths come out to a sixteenth of a pixel.
const measureScale = 16

type textEntry struct {
	text     *ttf.Text
	font     fontKey
	value    string
	lastUsed uint64
	// clusters is the text split for letter spacing, made the first time
	// the text is drawn spaced; nil until then.
	clusters []textCluster
}

// textCluster is one cluster of a letter-spaced text: its own text, where
// the whole string placed it in pixels, and the characters before it, each
// of which adds one spacing.
type textCluster struct {
	text  *ttf.Text
	x     float32
	runes int
}

func (e *textEntry) destroyClusters() {
	for _, cluster := range e.clusters {
		cluster.text.Destroy()
	}
	e.clusters = nil
}

func (e *textEntry) destroy() {
	e.destroyClusters()
	e.text.Destroy()
}

type cornerKey struct {
	diameter   int
	r, g, b, a uint8
}

type cornerEntry struct {
	texture  *sdl.Texture
	lastUsed uint64
}

type borderStyle struct {
	width, height            int
	topLeft, topRight        float32
	bottomLeft, bottomRight  float32
	left, right, top, bottom float32
	r, g, b, a               uint8
}

type borderEntry struct {
	texture  *sdl.Texture
	lastUsed uint64
}

// borderKitKey identifies a stretchable uniform border texture.
type borderKitKey struct {
	radius, width float32
	r, g, b, a    uint8
	// columns and rows are non-zero when that axis must remain unstretched.
	columns, rows int
}

type borderKitEntry struct {
	texture  *sdl.Texture
	lastUsed uint64
}

type maskEntry struct {
	texture        *sdl.Texture
	width          int
	height         int
	stripHeight    int
	radius         float32
	destinationOut bool
	pixels         []byte
}

// SurfaceMask applies a rounded mask after other commands so content cannot repaint window corners.
type SurfaceMask struct {
	Radius float32
}

type imageEntry struct {
	texture  *sdl.Texture
	width    int
	height   int
	lastUsed uint64
	failed   bool
	queued   bool
	// pixelated is the texture's scale mode. SDL records the mode with each
	// queued draw, so one texture serves both modes even within a frame.
	pixelated bool
}

type imageKey struct {
	path   string
	pixels *image.NRGBA
}

type decodedImage struct {
	path   string
	pixels *image.NRGBA
	err    error
}

type pixelScale struct {
	x       float32
	y       float32
	density float32
}

// Renderer draws logical Clay commands in physical pixels with SDL3 and SDL3_ttf.
// It draws each claygo opacity group into an offscreen layer and composites
// the layer at the group's opacity.
type Renderer struct {
	sdl          *sdl.Renderer
	engine       *ttf.TextEngine
	diagnostics  io.Writer
	maskReported bool
	clearColor   claygo.Color
	fontSets     [4]fontSet
	hinting      ttf.HintingFlags
	fonts        map[fontKey]*ttf.Font
	fallbacks    map[fallbackFace]*ttf.Font
	// backed holds the fonts whose fallbacks have joined them, which waits
	// for the first text their primary face cannot draw alone.
	backed map[fontKey]bool
	// primaryGlyphs remembers, by slot, which characters the primary face has.
	primaryGlyphs [4]map[rune]bool
	texts         map[uint32]*textEntry
	// transientTexts must outlive the frame whose queued draws reference them.
	transientTexts []*ttf.Text
	corners        map[cornerKey]*cornerEntry
	borders        map[borderStyle]*borderEntry
	borderKits     map[borderKitKey]*borderKitEntry
	meshes         map[uint32]*meshEntry
	mask           *maskEntry
	images         map[imageKey]*imageEntry
	imageJobs      chan string
	imageResults   chan decodedImage
	imageContext   context.Context
	cancelImages   context.CancelFunc
	imageWorkers   sync.WaitGroup
	decodeImage    func(context.Context, string) (image.Image, error)
	wakeMu         sync.RWMutex
	wake           func()
	scale          pixelScale
	// SDL consumes these rectangles and texture uploads synchronously.
	centerFills        [3]sdl.FRect
	cornerSources      [4]sdl.FRect
	cornerDestinations [4]sdl.FRect
	shapePixels        []byte
	// clip is the scissor in force while commands are drawn; pieces that
	// stretch a texel are trimmed to it here rather than left to SDL.
	clip        sdl.Rect
	clipped     bool
	pixelWidth  int32
	pixelHeight int32
	frame       uint64
	// layers are the opacity groups open while commands are drawn, and
	// layerPool their targets by nesting depth.
	layers        []openLayer
	layerPool     []layerTarget
	layerRect     sdl.FRect
	layerFailed   bool
	layerReported bool
	// faded is the product of the opacities of the open groups that draw
	// directly, for want of a layer; each color they draw is faded by it.
	faded         float32
	fadedVertices []sdl.Vertex
	// frameTime is when the frame being drawn began, by clock, nil for
	// time.Now.
	frameTime time.Time
	clock     func() time.Time
}

// Options configures a Renderer.
type Options struct {
	Transparent bool
	// Diagnostics receives one-time backend, mask and opacity-layer capability messages; nil disables them.
	Diagnostics io.Writer
	// Fonts is a discovery started before the window existed; nil discovers now.
	Fonts *FontDiscovery
	// SubpixelText lays text out at its glyphs' true advances, as a browser
	// does, with FreeType's light hinting and glyphs drawn at fractions of a
	// pixel. By default every advance is rounded to a whole pixel, which
	// keeps stems sharp but lets a long run of text drift from where a
	// browser would put it: a pixel every few characters at small sizes.
	SubpixelText bool
}

// textHinting is FreeType's hinting for the SubpixelText option: light
// hinting keeps advances' fractions, which normal hinting rounds away.
func textHinting(subpixel bool) ttf.HintingFlags {
	if subpixel {
		return ttf.HINTING_LIGHT_SUBPIXEL
	}
	return ttf.HINTING_NORMAL
}

// New creates a Renderer backed by sdlRenderer.
func New(sdlRenderer *sdl.Renderer, options Options) (*Renderer, error) {
	discover := discoverSystemFonts
	if options.Fonts != nil {
		discover = options.Fonts.wait
	}
	fontSets, err := discover()
	if err != nil {
		return nil, err
	}
	engine, err := ttf.CreateRendererTextEngine(sdlRenderer)
	if err != nil {
		return nil, fmt.Errorf("create SDL3_ttf renderer: %w", err)
	}
	imageContext, cancelImages := context.WithCancel(context.Background())
	clearColor := claygo.RGBA(18, 21, 31, 255)
	if options.Transparent {
		clearColor = claygo.Color{}
	}
	renderer := &Renderer{
		sdl:          sdlRenderer,
		engine:       engine,
		diagnostics:  options.Diagnostics,
		clearColor:   clearColor,
		fontSets:     fontSets,
		hinting:      textHinting(options.SubpixelText),
		fonts:        make(map[fontKey]*ttf.Font),
		fallbacks:    make(map[fallbackFace]*ttf.Font),
		backed:       make(map[fontKey]bool),
		texts:        make(map[uint32]*textEntry),
		corners:      make(map[cornerKey]*cornerEntry),
		borders:      make(map[borderStyle]*borderEntry),
		borderKits:   make(map[borderKitKey]*borderKitEntry),
		meshes:       make(map[uint32]*meshEntry),
		images:       make(map[imageKey]*imageEntry),
		imageJobs:    make(chan string, iconQueueSize),
		imageResults: make(chan decodedImage, iconQueueSize),
		imageContext: imageContext,
		cancelImages: cancelImages,
		decodeImage:  decodeIconContext,
		scale:        pixelScale{x: 1, y: 1, density: 1},
	}
	if options.Diagnostics != nil {
		name, nameErr := sdlRenderer.Name()
		if nameErr != nil {
			fmt.Fprintf(options.Diagnostics, "claygo-ui renderer: backend=unknown error=%q\n", nameErr)
		} else {
			fmt.Fprintf(options.Diagnostics, "claygo-ui renderer: backend=%s transparent=%t\n", name, options.Transparent)
		}
	}
	renderer.startImageWorkers()
	return renderer, nil
}

// SetWake installs the thread-safe event-loop wakeup used after an icon is decoded.
func (r *Renderer) SetWake(wake func()) {
	r.wakeMu.Lock()
	r.wake = wake
	r.wakeMu.Unlock()
}

func (r *Renderer) Configure(logicalWidth, logicalHeight, pixelWidth, pixelHeight int32) {
	next := newPixelScale(logicalWidth, logicalHeight, pixelWidth, pixelHeight)
	if math.Abs(float64(r.scale.density-next.density)) >= 0.001 {
		r.destroyTexts()
		r.destroyFonts()
		r.destroyCorners()
		r.destroyBorders()
		r.destroyBorderKits()
		r.destroyMask()
	}
	if pixelWidth != r.pixelWidth || pixelHeight != r.pixelHeight {
		// Layers keep their headroom, and may be tried again.
		r.layerFailed = false
	}
	r.scale = next
	r.pixelWidth = pixelWidth
	r.pixelHeight = pixelHeight
}

func (r *Renderer) MeasureText(text claygo.StringSlice, config *claygo.TextElementConfig, _ any) claygo.Dimensions {
	key := r.measureKey(*config)
	font, err := r.fontFor(key, text.Text)
	if err != nil {
		return estimatedTextSize(text.Text, *config)
	}
	width, height, err := font.StringSize(text.Text)
	if err != nil {
		return estimatedTextSize(text.Text, *config)
	}
	pixels := r.pixelsPerUnit(key)
	return claygo.Dimensions{
		Width:  float32(width)/pixels + letterSpacing(text.Text, *config),
		Height: float32(height) / pixels,
	}
}

// measureKey is the face config's text is measured with. SDL_ttf measures
// in whole pixels, and Clay adds a text's words up, so with SubpixelText
// each word would lose its fraction and a line of them be laid out narrower
// than it draws. Light hinting leaves advances as the font designs them,
// in proportion to the size, so a face opened measureScale times larger
// measures to a sixteenth of a pixel. Normal hinting rounds every advance
// to a whole pixel, which words add up exactly.
func (r *Renderer) measureKey(config claygo.TextElementConfig) fontKey {
	return fontKey{id: config.FontID, size: config.FontSize, measure: r.hinting != ttf.HINTING_NORMAL}
}

// pixelsPerUnit is how many of key's pixels make a layout unit.
func (r *Renderer) pixelsPerUnit(key fontKey) float32 {
	if key.measure {
		return r.scale.density * measureScale
	}
	return r.scale.density
}

// estimatedTextSize stands in for a measure when no font can be opened.
func estimatedTextSize(text string, config claygo.TextElementConfig) claygo.Dimensions {
	return claygo.Dimensions{
		Width:  float32(len(text))*float32(config.FontSize)*0.55 + letterSpacing(text, config),
		Height: float32(config.FontSize),
	}
}

// letterSpacing is the room config's letter spacing adds to text: one
// spacing after every character, the last included, as CSS adds it and as
// claygo asks of a measure, so the words and spaces Clay measures one at a
// time add up to the whole string. claygo takes the last one off every
// line, wrapped or not, which leaves the spacing between characters that
// drawText puts there.
func letterSpacing(text string, config claygo.TextElementConfig) float32 {
	if config.LetterSpacing == 0 {
		return 0
	}
	return float32(config.LetterSpacing) * float32(utf8.RuneCountInString(text))
}

// TextSize is MeasureText for a caller outside Clay's layout pass.
func (r *Renderer) TextSize(text string, config claygo.TextElementConfig) claygo.Dimensions {
	return r.MeasureText(claygo.StringSlice{Text: text}, &config, nil)
}

// TextFit returns the length in bytes of the longest beginning of text that
// fits width when drawn with config, ending on a character boundary, and
// that beginning's width as TextSize measures it, letter spacing after its
// last character included. SDL_ttf finds it in one shaping, where searching
// by measuring beginnings would shape each.
func (r *Renderer) TextFit(text string, config claygo.TextElementConfig, width float32) (length int, fitted float32) {
	if text == "" || !(width > 0) {
		return 0, 0
	}
	measure := func(prefix string) float32 { return r.TextSize(prefix, config).Width }
	key := r.measureKey(config)
	font, err := r.fontFor(key, text)
	if err != nil {
		return textutil.LongestFit(text, width, measure)
	}
	pixels := int32(min(math.Floor(float64(width*r.pixelsPerUnit(key))), math.MaxInt32))
	_, fits, err := font.MeasureString(text, pixels)
	if err != nil {
		return textutil.LongestFit(text, width, measure)
	}
	// SDL_ttf's own fit can differ from a measure of the beginning by a
	// pixel of kerning either way, and letter spacing is not SDL_ttf's: the
	// beginning is measured as TextSize measures it, gives back characters
	// until that fits, and takes more while the next one fits too.
	length = int(fits)
	fitted = measure(text[:length])
	for length > 0 && fitted > width {
		_, size := utf8.DecodeLastRuneInString(text[:length])
		length -= size
		fitted = measure(text[:length])
	}
	for length < len(text) {
		_, size := utf8.DecodeRuneInString(text[length:])
		next := measure(text[:length+size])
		if next > width {
			break
		}
		length, fitted = length+size, next
	}
	return length, fitted
}

// Render draws commands and presents them.
func (r *Renderer) Render(commands claygo.RenderCommandArray) error {
	if err := r.draw(commands); err != nil {
		return err
	}
	return r.sdl.Present()
}

func (r *Renderer) now() time.Time {
	if r.clock != nil {
		return r.clock()
	}
	return time.Now()
}

// draw draws commands onto the window, leaving them to be presented.
func (r *Renderer) draw(commands claygo.RenderCommandArray) (renderErr error) {
	r.frame++
	r.frameTime = r.now()
	r.faded = 1
	// A frame that failed to leave a layer must not draw into it.
	if r.sdl.RenderTarget() != nil {
		if err := r.sdl.SetRenderTarget(nil); err != nil {
			return fmt.Errorf("restore render target: %w", err)
		}
	}
	// Collision texts must survive presentation but no longer than the following frame.
	r.destroyTransientTexts()
	r.consumeDecodedImages()
	// Clearing replaces the target; source-over blending preserves later translucent colors.
	if err := r.sdl.SetDrawBlendMode(sdl.BLENDMODE_NONE); err != nil {
		return fmt.Errorf("set clear blend mode: %w", err)
	}
	if err := r.sdl.SetClipRect(nil); err != nil {
		return fmt.Errorf("reset render clip: %w", err)
	}
	defer func() {
		if err := r.abandonLayers(); renderErr == nil && err != nil {
			renderErr = err
		}
		if err := r.sdl.SetClipRect(nil); renderErr == nil && err != nil {
			renderErr = fmt.Errorf("reset render clip: %w", err)
		}
	}()
	if err := r.setColor(r.clearColor); err != nil {
		return err
	}
	if err := r.sdl.Clear(); err != nil {
		return err
	}
	if err := r.sdl.SetDrawBlendMode(sdl.BLENDMODE_BLEND); err != nil {
		return fmt.Errorf("set drawing blend mode: %w", err)
	}

	clipStack := make([]sdl.Rect, 0, 4)
	r.clipped = false
	var surfaceMaskBox claygo.BoundingBox
	var surfaceMaskRadius float32
	// previous is the command before this one, for an element with both an
	// image and custom data, whose background comes in both commands.
	var previous claygo.RenderCommand
	for index, command := range commands.Commands {
		if index > 0 {
			previous = commands.Commands[index-1]
		}
		switch command.CommandType {
		case claygo.RenderCommandTypeScissorStart:
			clip := renderClipRect(command, r.scale, r.pixelWidth, r.pixelHeight)
			if len(clipStack) != 0 {
				clip = intersectRects(clipStack[len(clipStack)-1], clip)
			}
			clipStack = append(clipStack, clip)
			continue
		case claygo.RenderCommandTypeScissorEnd:
			if len(clipStack) == 0 {
				return fmt.Errorf("unbalanced render clip end")
			}
			clipStack = clipStack[:len(clipStack)-1]
			continue
		}
		clip, clipped := sdl.Rect{W: r.pixelWidth, H: r.pixelHeight}, len(clipStack) != 0
		if clipped {
			clip = clipStack[len(clipStack)-1]
		}

		if err := r.setRenderClip(clip, clipped); err != nil {
			return err
		}
		switch command.CommandType {
		case claygo.RenderCommandTypeRectangle, claygo.RenderCommandTypeBorder, claygo.RenderCommandTypeText,
			claygo.RenderCommandTypeImage, claygo.RenderCommandTypeCustom:
			r.touchBox(command.BoundingBox)
		}
		switch command.CommandType {
		case claygo.RenderCommandTypeRectangle:
			data := command.RenderData.Rectangle
			if err := r.roundedRect(command.BoundingBox, data.CornerRadius, data.BackgroundColor); err != nil {
				return err
			}
		case claygo.RenderCommandTypeBorder:
			if err := r.drawBorder(command); err != nil {
				return err
			}
		case claygo.RenderCommandTypeText:
			if err := r.drawText(command); err != nil {
				return err
			}
		case claygo.RenderCommandTypeImage:
			data := command.RenderData.Image
			if err := r.drawBackground(command.BoundingBox, data.CornerRadius, data.BackgroundColor); err != nil {
				return err
			}
			if err := r.drawImage(command); err != nil {
				return err
			}
		case claygo.RenderCommandTypeCustom:
			data := command.RenderData.Custom
			drawn := previous.CommandType == claygo.RenderCommandTypeImage && previous.ID == command.ID
			if !drawn {
				if err := r.drawBackground(command.BoundingBox, data.CornerRadius, data.BackgroundColor); err != nil {
					return err
				}
			}
			switch custom := data.CustomData.(type) {
			case SurfaceMask:
				if custom.Radius > 0 {
					surfaceMaskBox = command.BoundingBox
					surfaceMaskRadius = custom.Radius
				}
			case Mesh:
				if err := r.drawMesh(command, custom); err != nil {
					return err
				}
			}
		case claygo.RenderCommandTypeOpacityStart:
			direct := drawsOnce(commands.Commands[index+1:])
			if err := r.beginLayer(command.RenderData.Opacity.Opacity, clip, clipped, direct); err != nil {
				return err
			}
		case claygo.RenderCommandTypeOpacityEnd:
			if err := r.endLayer(); err != nil {
				return err
			}
		}
	}
	// A truncated list leaves groups and scissors open: the groups are
	// composited and the scissors closed.
	if err := r.endLayers(); err != nil {
		return err
	}
	if err := r.setRenderClip(sdl.Rect{}, false); err != nil {
		return err
	}
	if surfaceMaskRadius > 0 {
		if err := r.applySurfaceMask(surfaceMaskBox, surfaceMaskRadius); err != nil {
			return err
		}
	}
	r.pruneTextCache()
	r.pruneCornerCache()
	r.pruneBorderCache()
	r.pruneBorderKitCache()
	r.pruneMeshCache()
	r.pruneImageCache()
	r.TrimLayers()
	return nil
}

func renderClipRect(command claygo.RenderCommand, scale pixelScale, pixelWidth, pixelHeight int32) sdl.Rect {
	full := sdl.Rect{W: max(0, pixelWidth), H: max(0, pixelHeight)}
	box := scale.boundingBox(command.BoundingBox)
	clip := command.RenderData.Clip
	// A flagless inherited clip constrains both axes.
	both := !clip.Horizontal && !clip.Vertical
	if clip.Horizontal || both {
		full.X = int32(box.X)
		full.W = max(0, int32(box.Width))
	}
	if clip.Vertical || both {
		full.Y = int32(box.Y)
		full.H = max(0, int32(box.Height))
	}
	return full
}

func intersectRects(left, right sdl.Rect) sdl.Rect {
	x1 := max(left.X, right.X)
	y1 := max(left.Y, right.Y)
	x2 := min(left.X+left.W, right.X+right.W)
	y2 := min(left.Y+left.H, right.Y+right.H)
	return sdl.Rect{X: x1, Y: y1, W: max(0, x2-x1), H: max(0, y2-y1)}
}

func (r *Renderer) drawImage(command claygo.RenderCommand) error {
	handle, ok := command.RenderData.Image.ImageData.(assets.Image)
	if !ok || handle.Path == "" && handle.Pixels == nil || handle.Opacity <= 0 {
		return nil
	}
	key := imageKey{path: handle.Path}
	if handle.Pixels != nil {
		key = imageKey{pixels: handle.Pixels}
	}
	entry := r.images[key]
	if entry == nil {
		entry = &imageEntry{}
		if handle.Pixels != nil {
			var err error
			entry, err = r.uploadImage(handle.Pixels)
			if err != nil {
				return err
			}
		}
		r.images[key] = entry
	}
	entry.lastUsed = r.frame
	if entry.texture == nil || entry.width <= 0 || entry.height <= 0 {
		if !entry.failed && !entry.queued {
			select {
			case r.imageJobs <- handle.Path:
				entry.queued = true
			default:
			}
		}
		if command.RenderData.Image.BackgroundColor.A > 0 {
			return nil
		}
		return r.roundedRect(command.BoundingBox, claygo.UniformCornerRadius(8), claygo.RGBA(53, 61, 91, 180))
	}
	if entry.pixelated != handle.Pixelated {
		mode := sdl.SCALEMODE_LINEAR
		if handle.Pixelated {
			mode = sdl.SCALEMODE_NEAREST
		}
		if err := entry.texture.SetScaleMode(mode); err != nil {
			return err
		}
		entry.pixelated = handle.Pixelated
	}

	box := r.scale.boundingBox(command.BoundingBox)
	vertices, indices := imageGeometry(box, entry.width, entry.height, command.RenderData.Image.CornerRadius, r.scale.density, handle.Cover, handle.Opacity*r.faded)
	return r.sdl.RenderGeometry(entry.texture, vertices, indices)
}

// uploadImage makes a texture of pixels, premultiplied, so that linear
// filtering does not darken an edge with the color of the clear pixels past
// it. The pixels go up as they are and the renderer premultiplies them, so
// a large image costs the render thread no more than its upload.
func (r *Renderer) uploadImage(pixels *image.NRGBA) (*imageEntry, error) {
	width, height := pixels.Bounds().Dx(), pixels.Bounds().Dy()
	// SDL's software renderer run-length encodes a static texture, and its
	// encoded blit leaves every pixel it touches opaque; a streaming one it
	// leaves alone.
	straight, err := r.sdl.CreateTexture(sdl.PIXELFORMAT_RGBA32, sdl.TEXTUREACCESS_STREAMING, width, height)
	if err != nil {
		return nil, err
	}
	defer straight.Destroy()
	start := pixels.PixOffset(pixels.Rect.Min.X, pixels.Rect.Min.Y)
	if err := straight.Update(nil, pixels.Pix[start:], int32(pixels.Stride)); err != nil {
		return nil, err
	}
	if err := straight.SetBlendMode(sdl.BLENDMODE_BLEND); err != nil {
		return nil, err
	}
	if err := straight.SetScaleMode(sdl.SCALEMODE_NEAREST); err != nil {
		return nil, err
	}
	texture, err := r.sdl.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, width, height)
	if err != nil {
		return nil, err
	}
	err = r.premultiplyInto(texture, straight)
	if err == nil {
		err = texture.SetBlendMode(sdl.BLENDMODE_BLEND_PREMULTIPLIED)
	}
	if err == nil {
		err = texture.SetScaleMode(sdl.SCALEMODE_LINEAR)
	}
	if err != nil {
		texture.Destroy()
		return nil, err
	}
	return &imageEntry{texture: texture, width: width, height: height}, nil
}

// premultiplyInto draws straight onto target, cleared, blending with
// straight alpha, which leaves target holding its colors premultiplied by
// their alpha. Drawing then goes back to the target and clip it was on.
func (r *Renderer) premultiplyInto(target, straight *sdl.Texture) error {
	previous, clip, clipped := r.sdl.RenderTarget(), r.clip, r.clipped
	if err := r.switchTarget(target, sdl.Rect{}, false); err != nil {
		return err
	}
	err := r.sdl.SetDrawColor(0, 0, 0, 0)
	if err == nil {
		err = r.sdl.Clear()
	}
	if err == nil {
		err = r.sdl.RenderTexture(straight, nil, nil)
	}
	if restore := r.switchTarget(previous, clip, clipped); err == nil {
		err = restore
	}
	return err
}

// TargetsReset drops what lives in render targets after SDL reports that
// their contents are lost, as Direct3D 9 does: the images, which are drawn
// again from their pixels or files.
func (r *Renderer) TargetsReset() {
	r.destroyImages()
}

func (r *Renderer) startImageWorkers() {
	for range iconLoaderWorkers {
		r.imageWorkers.Go(func() {
			for {
				select {
				case <-r.imageContext.Done():
					return
				case path := <-r.imageJobs:
					decoded, err := r.decodeImage(r.imageContext, path)
					var pixels *image.NRGBA
					if err == nil {
						pixels = scaleIcon(decoded, iconTextureSize)
					}
					result := decodedImage{path: path, pixels: pixels, err: err}
					select {
					case r.imageResults <- result:
						r.wakeMu.RLock()
						wake := r.wake
						r.wakeMu.RUnlock()
						if wake != nil {
							wake()
						}
					case <-r.imageContext.Done():
						return
					}
				}
			}
		})
	}
}

func (r *Renderer) consumeDecodedImages() {
	for {
		select {
		case result := <-r.imageResults:
			key := imageKey{path: result.path}
			entry := r.images[key]
			if entry == nil {
				continue
			}
			entry.queued = false
			if result.err != nil || result.pixels == nil {
				entry.failed = true
				continue
			}
			loaded, err := r.uploadImage(result.pixels)
			if err != nil {
				entry.failed = true
				continue
			}
			loaded.lastUsed = entry.lastUsed
			r.images[key] = loaded
		default:
			return
		}
	}
}

func decodeIcon(path string) (image.Image, error) {
	return decodeIconContext(context.Background(), path)
}

func decodeIconContext(ctx context.Context, path string) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxIconFileSize {
		file.Close()
		return nil, fmt.Errorf("unsupported icon file size")
	}
	if stringsEqualFold(filepath.Ext(path), ".svg") {
		if err := file.Close(); err != nil {
			return nil, err
		}
		return decodeSVG(ctx, path)
	}
	defer file.Close()
	reader := &contextReader{ctx: ctx, reader: io.LimitReader(file, maxIconFileSize+1)}
	configuration, _, err := image.DecodeConfig(reader)
	if err != nil {
		return nil, err
	}
	if configuration.Width <= 0 || configuration.Height <= 0 || configuration.Width > maxIconDimension || configuration.Height > maxIconDimension {
		return nil, fmt.Errorf("unsupported icon dimensions")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	decoded, _, err := image.Decode(&contextReader{ctx: ctx, reader: io.LimitReader(file, maxIconFileSize+1)})
	return decoded, err
}

func decodeSVG(parent context.Context, path string) (image.Image, error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "rsvg-convert", "--width", "128", "--height", "128", "--keep-aspect-ratio", "--", path)
	command.Stdin = nil
	command.Stderr = nil
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := command.Start(); err != nil {
		return nil, err
	}
	output, readErr := io.ReadAll(io.LimitReader(stdout, maxIconFileSize+1))
	waitErr := command.Wait()
	if readErr != nil {
		return nil, readErr
	}
	if waitErr != nil {
		return nil, waitErr
	}
	if len(output) == 0 || len(output) > maxIconFileSize {
		return nil, fmt.Errorf("invalid converted SVG size")
	}
	configuration, err := png.DecodeConfig(bytes.NewReader(output))
	if err != nil {
		return nil, err
	}
	if configuration.Width <= 0 || configuration.Height <= 0 || configuration.Width > iconTextureSize || configuration.Height > iconTextureSize {
		return nil, fmt.Errorf("unsupported converted SVG dimensions")
	}
	return png.Decode(bytes.NewReader(output))
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

func scaleIcon(source image.Image, maximum int) *image.NRGBA {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}
	if width > maximum || height > maximum {
		factor := min(float64(maximum)/float64(width), float64(maximum)/float64(height))
		width = max(1, int(math.Round(float64(width)*factor)))
		height = max(1, int(math.Round(float64(height)*factor)))
	}
	destination := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		sourceY := bounds.Min.Y + y*bounds.Dy()/height
		for x := range width {
			sourceX := bounds.Min.X + x*bounds.Dx()/width
			destination.SetNRGBA(x, y, color.NRGBAModel.Convert(source.At(sourceX, sourceY)).(color.NRGBA))
		}
	}
	return destination
}

func stringsEqualFold(left, right string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range len(left) {
		l, r := left[index], right[index]
		if l >= 'A' && l <= 'Z' {
			l += 'a' - 'A'
		}
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if l != r {
			return false
		}
	}
	return true
}

// slotFor is the font set key draws from; an unknown id draws as regular sans.
func (r *Renderer) slotFor(key fontKey) uint16 {
	if key.id >= uint16(len(r.fontSets)) {
		return 0
	}
	return key.id
}

// font returns key's primary face alone. Text goes through fontFor, which
// adds the fallbacks a string needs.
func (r *Renderer) font(key fontKey) (*ttf.Font, error) {
	if font := r.fonts[key]; font != nil {
		return font, nil
	}
	source := r.fontSets[r.slotFor(key)].primary
	font, err := openFont(source, float32(key.size)*r.pixelsPerUnit(key), r.hinting)
	if err != nil {
		return nil, fmt.Errorf("open font %s at %dpx: %w", source.path, key.size, err)
	}
	r.fonts[key] = font
	return font, nil
}

// fontFor returns key's font able to draw text. The fallback faces join the
// font when text first holds a character its primary face lacks: opening a
// dozen of them for every size costs more than the rest of a first frame,
// and most text never needs one.
func (r *Renderer) fontFor(key fontKey, text string) (*ttf.Font, error) {
	font, err := r.font(key)
	if err != nil {
		return nil, err
	}
	slot := r.slotFor(key)
	if r.backed[key] || r.primaryDraws(slot, font, text) {
		return font, nil
	}
	for _, fallback := range r.fallbackFonts(key, slot) {
		if err := font.AddFallback(fallback); err != nil {
			font.ClearFallbacks()
			return nil, fmt.Errorf("add fallback to font %s at %dpx: %w", r.fontSets[slot].primary.path, key.size, err)
		}
	}
	r.backed[key] = true
	return font, nil
}

// primaryDraws reports whether slot's primary face, opened as font, has a
// glyph for every character of text that draws one.
func (r *Renderer) primaryDraws(slot uint16, font *ttf.Font, text string) bool {
	glyphs := r.primaryGlyphs[slot]
	if glyphs == nil {
		glyphs = make(map[rune]bool)
		r.primaryGlyphs[slot] = glyphs
	}
	for _, character := range text {
		if unicode.IsSpace(character) || unicode.IsControl(character) {
			continue
		}
		has, known := glyphs[character]
		if !known {
			has = font.HasGlyph(uint32(character))
			glyphs[character] = has
		}
		if !has {
			return false
		}
	}
	return true
}

// fallbackFonts shares opened faces by size while omitting the primary's own file.
func (r *Renderer) fallbackFonts(key fontKey, slot uint16) []*ttf.Font {
	set := &r.fontSets[slot]
	var fonts []*ttf.Font
	kept := set.fallbacks[:0]
	for _, source := range set.fallbacks {
		if source == set.primary {
			continue
		}
		face := fallbackFace{source: source, size: key.size, measure: key.measure}
		font, ok := r.fallbacks[face]
		if !ok {
			var err error
			font, err = openFont(source, float32(key.size)*r.pixelsPerUnit(key), r.hinting)
			if err != nil {
				if r.diagnostics != nil {
					fmt.Fprintf(r.diagnostics, "claygo-ui renderer: fallback font %s dropped: %v\n", source.path, err)
				}
				continue
			}
			r.fallbacks[face] = font
		}
		kept = append(kept, source)
		fonts = append(fonts, font)
	}
	set.fallbacks = kept
	return fonts
}

func (r *Renderer) drawText(command claygo.RenderCommand) error {
	data := command.RenderData.Text
	key := fontKey{id: data.FontID, size: data.FontSize}
	value := data.StringContents.Text
	entry := r.texts[command.ID]
	transient := false
	// Mutating a same-frame ID collision would release glyph-atlas slots used by queued draws.
	// Keep a separate text alive until the frame presents.
	if entry != nil && entry.lastUsed == r.frame && (entry.font != key || entry.value != value) {
		font, err := r.fontFor(key, value)
		if err != nil {
			return err
		}
		text, err := r.engine.CreateText(font, value)
		if err != nil {
			return fmt.Errorf("create collision text %q: %w", value, err)
		}
		r.transientTexts = append(r.transientTexts, text)
		entry = &textEntry{text: text, font: key, value: value}
		transient = true
	} else if entry == nil || entry.font != key {
		if entry != nil {
			entry.destroy()
		}
		font, err := r.fontFor(key, value)
		if err != nil {
			return err
		}
		text, err := r.engine.CreateText(font, value)
		if err != nil {
			return fmt.Errorf("create text %q: %w", value, err)
		}
		entry = &textEntry{text: text, font: key, value: value}
		r.texts[command.ID] = entry
	} else if entry.value != value {
		if _, err := r.fontFor(key, value); err != nil {
			return err
		}
		if err := entry.text.SetString(value); err != nil {
			return fmt.Errorf("update text %q: %w", value, err)
		}
		entry.value = value
		entry.destroyClusters()
	}
	entry.lastUsed = r.frame

	spacing := float32(data.LetterSpacing) * r.scale.density
	if spacing > 0 && entry.clusters == nil {
		if err := r.splitClusters(entry); err != nil {
			return err
		}
		if transient {
			for _, cluster := range entry.clusters {
				r.transientTexts = append(r.transientTexts, cluster.text)
			}
		}
	}
	color := r.fade(data.TextColor)
	width, height, err := entry.text.Size()
	if err != nil {
		return err
	}
	box := r.scale.boundingBox(command.BoundingBox)
	// Text starts at its box's left edge, as a browser draws it. Clay adds up
	// a text's words measured one by one, which kerning across the spaces
	// makes a little wider or narrower than the whole string drawn here, so
	// centering in that box would move the text sideways as it changes.
	x := box.X
	y := float32(math.Round(float64(box.Y + (box.Height-float32(height))/2)))
	// The text can outgrow a box Clay squeezed, and glyphs reach past their
	// advances; a line's height around the text bounds them.
	reach, line := float32(width), float32(height)
	if spacing > 0 && len(entry.clusters) != 0 {
		reach += float32(entry.clusters[len(entry.clusters)-1].runes) * spacing
	}
	r.touchLayer(pixelBounds{x - line, y - line, x + reach + line, y + 2*line})
	if spacing <= 0 {
		if err := entry.text.SetColor(channel(color.R), channel(color.G), channel(color.B), channel(color.A)); err != nil {
			return err
		}
		return entry.text.DrawRenderer(float32(math.Round(float64(x))), y)
	}
	for _, cluster := range entry.clusters {
		if err := cluster.text.SetColor(channel(color.R), channel(color.G), channel(color.B), channel(color.A)); err != nil {
			return err
		}
		left := x + cluster.x + float32(cluster.runes)*spacing
		if err := cluster.text.DrawRenderer(float32(math.Round(float64(left))), y); err != nil {
			return err
		}
	}
	return nil
}

// splitClusters gives a letter-spaced entry one text per cluster, placed
// where the whole string shaped it, so kerning and shaping hold while the
// spacing goes between characters.
func (r *Renderer) splitClusters(entry *textEntry) error {
	font, err := r.fontFor(entry.font, entry.value)
	if err != nil {
		return err
	}
	clusters := []textCluster{}
	fail := func(err error) error {
		for _, cluster := range clusters {
			cluster.text.Destroy()
		}
		return err
	}
	runes := 0
	sub, err := entry.text.SubString(0)
	for ; err == nil && sub.Length > 0 && int(sub.Offset) < len(entry.value); sub, err = entry.text.NextSubString(sub) {
		part := entry.value[sub.Offset : sub.Offset+sub.Length]
		if strings.TrimSpace(part) != "" {
			text, err := r.engine.CreateText(font, part)
			if err != nil {
				return fail(fmt.Errorf("create text cluster %q: %w", part, err))
			}
			// The whole string's rectangle for the cluster starts where its
			// ink starts, and a text of the cluster alone draws that ink
			// its own bearing in from where it is put.
			own, err := text.SubString(0)
			if err != nil {
				text.Destroy()
				return fail(fmt.Errorf("place text cluster %q: %w", part, err))
			}
			clusters = append(clusters, textCluster{text: text, x: float32(sub.Rect.X - own.Rect.X), runes: runes})
		}
		runes += utf8.RuneCountInString(part)
	}
	if err != nil {
		return fail(fmt.Errorf("split %q into clusters: %w", entry.value, err))
	}
	entry.clusters = clusters
	return nil
}

// drawBackground draws an image or custom element's background, which
// claygo passes in the element's command instead of a rectangle, under
// what the element draws.
func (r *Renderer) drawBackground(box claygo.BoundingBox, corners claygo.CornerRadius, color claygo.Color) error {
	if color.A <= 0 {
		return nil
	}
	return r.roundedRect(box, corners, color)
}

func (r *Renderer) roundedRect(logicalBox claygo.BoundingBox, corners claygo.CornerRadius, color claygo.Color) error {
	color = r.fade(color)
	box := r.scale.boundingBox(logicalBox)
	radius := minFloat(corners.TopLeft, corners.TopRight, corners.BottomLeft, corners.BottomRight) * r.scale.density
	radius = min(radius, box.Width/2, box.Height/2)
	if radius <= 0 {
		if err := r.setColor(color); err != nil {
			return err
		}
		return r.sdl.RenderFillRect(&sdl.FRect{X: box.X, Y: box.Y, W: box.Width, H: box.Height})
	}

	if err := r.setColor(color); err != nil {
		return err
	}
	physicalBox := sdl.FRect{X: box.X, Y: box.Y, W: box.Width, H: box.Height}
	if fills := r.roundedRectCenterFills(physicalBox, radius); len(fills) > 0 {
		if err := r.sdl.RenderFillRects(fills); err != nil {
			return err
		}
	}

	diameter := int(math.Ceil(float64(radius * 2)))
	key := cornerKey{diameter: diameter, r: channel(color.R), g: channel(color.G), b: channel(color.B), a: channel(color.A)}
	entry := r.corners[key]
	if entry == nil {
		texture, err := r.createCircleTexture(key)
		if err != nil {
			return err
		}
		entry = &cornerEntry{texture: texture}
		r.corners[key] = entry
	}
	entry.lastUsed = r.frame

	halfSource := float32(diameter*shapeScale) / 2
	r.cornerSources = [4]sdl.FRect{
		{X: 0, Y: 0, W: halfSource, H: halfSource},
		{X: halfSource, Y: 0, W: halfSource, H: halfSource},
		{X: 0, Y: halfSource, W: halfSource, H: halfSource},
		{X: halfSource, Y: halfSource, W: halfSource, H: halfSource},
	}
	r.cornerDestinations = [4]sdl.FRect{
		{X: box.X, Y: box.Y, W: radius, H: radius},
		{X: box.X + box.Width - radius, Y: box.Y, W: radius, H: radius},
		{X: box.X, Y: box.Y + box.Height - radius, W: radius, H: radius},
		{X: box.X + box.Width - radius, Y: box.Y + box.Height - radius, W: radius, H: radius},
	}
	for i := range r.cornerSources {
		if err := r.sdl.RenderTexture(entry.texture, &r.cornerSources[i], &r.cornerDestinations[i]); err != nil {
			return err
		}
	}
	return nil
}

// roundedRectCenterFills avoids overlapping translucent fills, which would darken intersections.
func (r *Renderer) roundedRectCenterFills(box sdl.FRect, radius float32) []sdl.FRect {
	middleWidth := max(float32(0), box.W-2*radius)
	middleHeight := max(float32(0), box.H-2*radius)
	fills := r.centerFills[:0]
	if middleHeight > 0 {
		fills = append(fills, sdl.FRect{X: box.X, Y: box.Y + radius, W: box.W, H: middleHeight})
	}
	if middleWidth > 0 {
		fills = append(fills,
			sdl.FRect{X: box.X + radius, Y: box.Y, W: middleWidth, H: radius},
			sdl.FRect{X: box.X + radius, Y: box.Y + box.H - radius, W: middleWidth, H: radius},
		)
	}
	return fills
}

func (r *Renderer) drawBorder(command claygo.RenderCommand) error {
	data := command.RenderData.Border
	data.Color = r.fade(data.Color)
	if data.Color.A <= 0 || (data.Width.Left == 0 && data.Width.Right == 0 && data.Width.Top == 0 && data.Width.Bottom == 0) {
		return nil
	}
	box := r.scale.boundingBox(command.BoundingBox)
	if data.CornerRadius == (claygo.CornerRadius{}) {
		rects, count := squareBorderRects(
			box,
			float32(data.Width.Left)*r.scale.x,
			float32(data.Width.Right)*r.scale.x,
			float32(data.Width.Top)*r.scale.y,
			float32(data.Width.Bottom)*r.scale.y,
		)
		if count == 0 {
			return nil
		}
		if err := r.setColor(data.Color); err != nil {
			return err
		}
		return r.sdl.RenderFillRects(rects[:count])
	}
	style := borderStyle{
		width:       max(0, int(box.Width)),
		height:      max(0, int(box.Height)),
		topLeft:     data.CornerRadius.TopLeft * r.scale.density,
		topRight:    data.CornerRadius.TopRight * r.scale.density,
		bottomLeft:  data.CornerRadius.BottomLeft * r.scale.density,
		bottomRight: data.CornerRadius.BottomRight * r.scale.density,
		left:        float32(data.Width.Left) * r.scale.x,
		right:       float32(data.Width.Right) * r.scale.x,
		top:         float32(data.Width.Top) * r.scale.y,
		bottom:      float32(data.Width.Bottom) * r.scale.y,
		r:           channel(data.Color.R),
		g:           channel(data.Color.G),
		b:           channel(data.Color.B),
		a:           channel(data.Color.A),
	}
	if style.width == 0 || style.height == 0 {
		return nil
	}
	if key, corner, ok := uniformBorder(style); ok {
		return r.drawBorderKit(box, key, corner)
	}
	entry := r.borders[style]
	if entry == nil {
		texture, err := r.createBorderTexture(style)
		if err != nil {
			return err
		}
		entry = &borderEntry{texture: texture}
		r.borders[style] = entry
	}
	entry.lastUsed = r.frame
	return r.sdl.RenderTexture(entry.texture, nil, &sdl.FRect{X: box.X, Y: box.Y, W: box.Width, H: box.Height})
}

// squareBorderRects avoids per-tile textures by returning non-overlapping edge fills.
func squareBorderRects(box claygo.BoundingBox, left, right, top, bottom float32) ([4]sdl.FRect, int) {
	var result [4]sdl.FRect
	if box.Width <= 0 || box.Height <= 0 {
		return result, 0
	}
	left = min(max(left, 0), box.Width)
	right = min(max(right, 0), box.Width-left)
	top = min(max(top, 0), box.Height)
	bottom = min(max(bottom, 0), box.Height-top)
	count := 0
	add := func(rect sdl.FRect) {
		if rect.W > 0 && rect.H > 0 {
			result[count] = rect
			count++
		}
	}
	add(sdl.FRect{X: box.X, Y: box.Y, W: box.Width, H: top})
	add(sdl.FRect{X: box.X, Y: box.Y + box.Height - bottom, W: box.Width, H: bottom})
	middleHeight := box.Height - top - bottom
	add(sdl.FRect{X: box.X, Y: box.Y + top, W: left, H: middleHeight})
	add(sdl.FRect{X: box.X + box.Width - right, Y: box.Y + top, W: right, H: middleHeight})
	return result, count
}

// borderKitRun is three texels so linear sampling keeps the middle texel between straight neighbors.
const borderKitRun = 3

// uniformBorder returns a reusable kit for an equal-width, equal-radius border with a stretchable axis.
func uniformBorder(style borderStyle) (borderKitKey, int, bool) {
	radii := normalizeRadii(float32(style.width), float32(style.height), [4]float32{
		style.topLeft, style.topRight, style.bottomLeft, style.bottomRight,
	})
	if radii[0] != radii[1] || radii[0] != radii[2] || radii[0] != radii[3] {
		return borderKitKey{}, 0, false
	}
	if style.left != style.right || style.left != style.top || style.left != style.bottom {
		return borderKitKey{}, 0, false
	}
	corner := int(math.Ceil(float64(max(radii[0], style.left))))
	if corner <= 0 {
		return borderKitKey{}, 0, false
	}
	key := borderKitKey{radius: radii[0], width: style.left, r: style.r, g: style.g, b: style.b, a: style.a}
	if style.width < 2*corner+borderKitRun {
		key.columns = style.width
	}
	if style.height < 2*corner+borderKitRun {
		key.rows = style.height
	}
	if key.columns != 0 && key.rows != 0 {
		return borderKitKey{}, 0, false
	}
	return key, corner, true
}

func borderKitStyle(key borderKitKey, corner int) borderStyle {
	side := 2*corner + borderKitRun
	width := cmp.Or(key.columns, side)
	height := cmp.Or(key.rows, side)
	return borderStyle{
		width: width, height: height,
		topLeft: key.radius, topRight: key.radius, bottomLeft: key.radius, bottomRight: key.radius,
		left: key.width, right: key.width, top: key.width, bottom: key.width,
		r: key.r, g: key.g, b: key.b, a: key.a,
	}
}

func (r *Renderer) drawBorderKit(box claygo.BoundingBox, key borderKitKey, corner int) error {
	entry := r.borderKits[key]
	if entry == nil {
		texture, err := r.createBorderTexture(borderKitStyle(key, corner))
		if err != nil {
			return err
		}
		entry = &borderKitEntry{texture: texture}
		r.borderKits[key] = entry
	}
	entry.lastUsed = r.frame
	pieces, count := borderKitPieces(box, key, corner)
	for _, piece := range pieces[:count] {
		if r.clipped {
			trimmed, visible := clipBorderPiece(piece, r.clip)
			if !visible {
				continue
			}
			piece = trimmed
		}
		if err := r.sdl.RenderTexture(entry.texture, &piece.source, &piece.destination); err != nil {
			return err
		}
	}
	return nil
}

// clipBorderPiece trims a piece to the scissor before SDL sees it. SDL
// rescales a clipped source itself, and a stretched edge's one-texel source
// then rounds away to nothing, at which point the whole kit is drawn in its
// place and a corner arc smears down the edge. A stretched axis keeps its
// source, since every destination row reads the same texel; a one-to-one
// axis crops the source by the same amount as the destination.
func clipBorderPiece(piece borderKitPiece, clip sdl.Rect) (borderKitPiece, bool) {
	if !trimBorderAxis(&piece.source.X, &piece.source.W, &piece.destination.X, &piece.destination.W, float32(clip.X), float32(clip.W)) {
		return piece, false
	}
	if !trimBorderAxis(&piece.source.Y, &piece.source.H, &piece.destination.Y, &piece.destination.H, float32(clip.Y), float32(clip.H)) {
		return piece, false
	}
	return piece, true
}

func trimBorderAxis(source, count, start, extent *float32, clipStart, clipExtent float32) bool {
	low := max(*start, clipStart)
	high := min(*start+*extent, clipStart+clipExtent)
	if high <= low {
		return false
	}
	if math.Abs(float64(*count-*extent)) < 1 {
		*source += low - *start
		*count = high - low
	}
	*start, *extent = low, high-low
	return true
}

type borderKitPiece struct {
	source, destination sdl.FRect
}

// borderKitSpan maps count source texels to extent destination pixels.
type borderKitSpan struct {
	source, count float32
	start, extent float32
}

func borderKitSpans(start, extent float32, corner, whole int) ([3]borderKitSpan, int) {
	if whole != 0 {
		return [3]borderKitSpan{{source: 0, count: float32(whole), start: start, extent: extent}}, 1
	}
	c := float32(corner)
	return [3]borderKitSpan{
		{source: 0, count: c, start: start, extent: c},
		{source: c + borderKitRun/2, count: 1, start: start + c, extent: extent - 2*c},
		{source: c + borderKitRun, count: c, start: start + extent - c, extent: c},
	}, 3
}

// borderKitPieces maps a kit onto a box without emitting its transparent center.
func borderKitPieces(box claygo.BoundingBox, key borderKitKey, corner int) ([9]borderKitPiece, int) {
	columns, columnCount := borderKitSpans(box.X, box.Width, corner, key.columns)
	rows, rowCount := borderKitSpans(box.Y, box.Height, corner, key.rows)
	var pieces [9]borderKitPiece
	count := 0
	for y := range rowCount {
		for x := range columnCount {
			if columnCount == 3 && rowCount == 3 && x == 1 && y == 1 {
				continue
			}
			pieces[count] = borderKitPiece{
				source:      sdl.FRect{X: columns[x].source, Y: rows[y].source, W: columns[x].count, H: rows[y].count},
				destination: sdl.FRect{X: columns[x].start, Y: rows[y].start, W: columns[x].extent, H: rows[y].extent},
			}
			count++
		}
	}
	return pieces, count
}

func (r *Renderer) createBorderTexture(style borderStyle) (*sdl.Texture, error) {
	pixels := r.rasterizeBorder(style)
	surface, err := sdl.CreateSurfaceFrom(style.width, style.height, sdl.PIXELFORMAT_RGBA32, pixels, style.width*4)
	if err != nil {
		return nil, fmt.Errorf("create border surface: %w", err)
	}
	texture, err := r.sdl.CreateTextureFromSurface(surface)
	surface.Destroy()
	runtime.KeepAlive(pixels)
	if err != nil {
		return nil, fmt.Errorf("create border texture: %w", err)
	}
	// SDL's software renderer run-length encodes a straight-alpha texture,
	// and its encoded blit leaves every pixel it touches opaque, which
	// darkens the antialiased edge in a transparent window or opacity layer.
	// It never encodes a premultiplied one.
	if err := texture.SetBlendMode(sdl.BLENDMODE_BLEND_PREMULTIPLIED); err != nil {
		texture.Destroy()
		return nil, err
	}
	return texture, nil
}

// shapeBuffer lends the next shape its upload buffer until the next call.
// Callers must overwrite every pixel or clear the buffer before painting.
func (r *Renderer) shapeBuffer(size int) []byte {
	if size > maxShapeBytes {
		return make([]byte, size)
	}
	if cap(r.shapePixels) < size {
		r.shapePixels = make([]byte, size)
	}
	return r.shapePixels[:size]
}

// rasterizeBorder returns style's border in premultiplied RGBA.
func (r *Renderer) rasterizeBorder(style borderStyle) []byte {
	pixels := r.shapeBuffer(style.width * style.height * 4)
	clear(pixels) // The hollow interior and transparent corners are skipped below.
	shape := newBorderShape(style)
	paint := func(x, y int) {
		coverage := shape.coverage(x, y)
		if coverage == 0 {
			return
		}
		offset := (y*style.width + x) * 4
		alpha := math.Round(float64(style.a) * float64(coverage))
		pixels[offset] = uint8(math.Round(float64(style.r) * alpha / 255))
		pixels[offset+1] = uint8(math.Round(float64(style.g) * alpha / 255))
		pixels[offset+2] = uint8(math.Round(float64(style.b) * alpha / 255))
		pixels[offset+3] = uint8(alpha)
	}
	for y := range style.height {
		from, to := shape.interior(y)
		for x := range from {
			paint(x, y)
		}
		for x := to; x < style.width; x++ {
			paint(x, y)
		}
	}
	return pixels
}

// borderShape is a border as the ring between two rounded rectangles.
type borderShape struct {
	style       borderStyle
	outerRadii  [4]float32
	innerRadii  [4]float32
	innerWidth  float32
	innerHeight float32
	// reach is the largest corner radius, rounded up.
	reach float32
}

func newBorderShape(style borderStyle) borderShape {
	shape := borderShape{style: style}
	shape.outerRadii = normalizeRadii(float32(style.width), float32(style.height), [4]float32{
		style.topLeft, style.topRight, style.bottomLeft, style.bottomRight,
	})
	shape.innerWidth = float32(style.width) - style.left - style.right
	shape.innerHeight = float32(style.height) - style.top - style.bottom
	shape.innerRadii = normalizeRadii(max(0, shape.innerWidth), max(0, shape.innerHeight), [4]float32{
		max(0, shape.outerRadii[0]-max(style.left, style.top)),
		max(0, shape.outerRadii[1]-max(style.right, style.top)),
		max(0, shape.outerRadii[2]-max(style.left, style.bottom)),
		max(0, shape.outerRadii[3]-max(style.right, style.bottom)),
	})
	shape.reach = float32(math.Ceil(float64(slices.Max(shape.outerRadii[:]))))
	return shape
}

// coverage is how much of the pixel at x, y the border covers, from 0 to 1.
func (s borderShape) coverage(x, y int) float32 {
	px, py := float32(x)+0.5, float32(y)+0.5
	outer := roundedRectCoverage(px, py, float32(s.style.width), float32(s.style.height), s.outerRadii)
	inner := float32(0)
	if s.innerWidth > 0 && s.innerHeight > 0 {
		inner = roundedRectCoverage(px-s.style.left, py-s.style.top, s.innerWidth, s.innerHeight, s.innerRadii)
	}
	return max(0, min(1, outer-inner))
}

// interior returns the columns [from, to) of row y that lie within the
// border's inner edge and clear of every corner, where coverage is zero.
// That is nearly all of a large box, whose border is a thin frame; a row
// with no such run returns the row's end twice. Each bound keeps a pixel of
// margin, so the columns left to paint decide their own coverage.
func (s borderShape) interior(y int) (from, to int) {
	none := s.style.width
	if s.innerWidth <= 0 || s.innerHeight <= 0 {
		return none, none
	}
	outerY := float32(y) + 0.5
	innerY := outerY - s.style.top
	if innerY < 1 || innerY > s.innerHeight-1 {
		return none, none
	}
	// A row that crosses the corners keeps clear of them sideways as well.
	inset := s.reach
	if innerY >= s.reach+1 && innerY <= s.innerHeight-s.reach-1 &&
		outerY >= s.reach+1 && outerY <= float32(s.style.height)-s.reach-1 {
		inset = 0
	}
	from = int(math.Ceil(float64(s.style.left+inset))) + 1
	to = int(math.Floor(float64(s.style.left+s.innerWidth-inset))) - 1
	if from >= to {
		return none, none
	}
	return from, to
}

// Radii are ordered top-left, top-right, bottom-left, bottom-right.
func normalizeRadii(width, height float32, radii [4]float32) [4]float32 {
	for index := range radii {
		radii[index] = max(0, radii[index])
	}
	if width <= 0 || height <= 0 {
		return [4]float32{}
	}
	scale := float32(1)
	limit := func(available, requested float32) {
		if requested > 0 {
			scale = min(scale, available/requested)
		}
	}
	limit(width, radii[0]+radii[1])
	limit(width, radii[2]+radii[3])
	limit(height, radii[0]+radii[2])
	limit(height, radii[1]+radii[3])
	if scale < 1 {
		for index := range radii {
			radii[index] *= scale
		}
	}
	return radii
}

func roundedRectCoverage(x, y, width, height float32, radii [4]float32) float32 {
	if x < 0 || y < 0 || x > width || y > height {
		return 0
	}
	cornerCoverage := func(centerX, centerY, radius float32) float32 {
		if radius <= 0 {
			return 1
		}
		distance := float32(math.Hypot(float64(x-centerX), float64(y-centerY)))
		return max(0, min(1, radius+0.5-distance))
	}
	if radius := radii[0]; x < radius && y < radius {
		return cornerCoverage(radius, radius, radius)
	}
	if radius := radii[1]; x > width-radius && y < radius {
		return cornerCoverage(width-radius, radius, radius)
	}
	if radius := radii[2]; x < radius && y > height-radius {
		return cornerCoverage(radius, height-radius, radius)
	}
	if radius := radii[3]; x > width-radius && y > height-radius {
		return cornerCoverage(width-radius, height-radius, radius)
	}
	return 1
}

func (r *Renderer) applySurfaceMask(logicalBox claygo.BoundingBox, logicalRadius float32) error {
	box := r.scale.boundingBox(logicalBox)
	radius := min(logicalRadius*r.scale.density, box.Width/2, box.Height/2)
	if radius <= 0 {
		return nil
	}
	// Trim first so the readback buffer cannot include nonexistent pixels.
	full := clampToOutput(sdl.Rect{
		X: int32(box.X), Y: int32(box.Y), W: int32(box.Width), H: int32(box.Height),
	}, r.pixelWidth, r.pixelHeight)
	width, height := int(full.W), int(full.H)
	stripHeight := min(int(math.Ceil(float64(radius))), height/2)
	if width <= 0 || stripHeight <= 0 {
		return nil
	}
	entry, err := r.surfaceMaskEntry(width, height, stripHeight, radius)
	if err != nil {
		return err
	}
	stripBytes := width * stripHeight * 4
	if !entry.destinationOut {
		top := sdl.Rect{X: full.X, Y: full.Y, W: int32(width), H: int32(stripHeight)}
		bottom := sdl.Rect{X: full.X, Y: full.Y + int32(height-stripHeight), W: int32(width), H: int32(stripHeight)}
		if err := r.readPixelsInto(top, entry.pixels[:stripBytes]); err != nil {
			return fmt.Errorf("read top surface-mask strip: %w", err)
		}
		if err := r.readPixelsInto(bottom, entry.pixels[stripBytes:]); err != nil {
			return fmt.Errorf("read bottom surface-mask strip: %w", err)
		}
		maskSurfaceStrips(entry.pixels, width, height, stripHeight, radius)
		if err := entry.texture.Update(nil, entry.pixels, int32(width*4)); err != nil {
			return fmt.Errorf("upload surface-mask strips: %w", err)
		}
	}
	if err := r.sdl.SetClipRect(nil); err != nil {
		return fmt.Errorf("reset clip before surface mask: %w", err)
	}
	topSource := new(sdl.FRect{W: float32(width), H: float32(stripHeight)})
	topDestination := new(sdl.FRect{X: float32(full.X), Y: float32(full.Y), W: float32(width), H: float32(stripHeight)})
	if err := r.sdl.RenderTexture(entry.texture, topSource, topDestination); err != nil {
		return fmt.Errorf("apply top rounded surface mask: %w", err)
	}
	bottomSource := new(sdl.FRect{Y: float32(stripHeight), W: float32(width), H: float32(stripHeight)})
	bottomDestination := new(sdl.FRect{
		X: float32(full.X), Y: float32(full.Y+full.H) - float32(stripHeight),
		W: float32(width), H: float32(stripHeight),
	})
	if err := r.sdl.RenderTexture(entry.texture, bottomSource, bottomDestination); err != nil {
		return fmt.Errorf("apply bottom rounded surface mask: %w", err)
	}
	return nil
}

func (r *Renderer) surfaceMaskEntry(width, height, stripHeight int, radius float32) (*maskEntry, error) {
	if r.mask != nil && (r.mask.width != width || r.mask.height != height ||
		r.mask.stripHeight != stripHeight || r.mask.radius != radius) {
		r.destroyMask()
	}
	if r.mask != nil {
		return r.mask, nil
	}
	texture, err := r.sdl.CreateTexture(sdl.PIXELFORMAT_RGBA32, sdl.TEXTUREACCESS_STREAMING, width, stripHeight*2)
	if err != nil {
		return nil, fmt.Errorf("create surface-mask texture: %w", err)
	}
	pixels := make([]byte, width*stripHeight*2*4)
	destinationOut := false
	var destinationOutErr error
	eraseMode := sdl.ComposeCustomBlendMode(
		sdl.BLENDFACTOR_ZERO, sdl.BLENDFACTOR_ONE_MINUS_SRC_ALPHA, sdl.BLENDOPERATION_ADD,
		sdl.BLENDFACTOR_ZERO, sdl.BLENDFACTOR_ONE_MINUS_SRC_ALPHA, sdl.BLENDOPERATION_ADD,
	)
	if eraseMode == sdl.BLENDMODE_INVALID {
		destinationOutErr = fmt.Errorf("SDL returned an invalid custom blend mode")
	} else if err := texture.SetBlendMode(eraseMode); err == nil {
		buildSurfaceMaskAlpha(pixels, width, height, stripHeight, radius)
		if err := texture.Update(nil, pixels, int32(width*4)); err != nil {
			texture.Destroy()
			return nil, fmt.Errorf("upload destination-out surface mask: %w", err)
		}
		destinationOut = true
		pixels = nil
	} else {
		destinationOutErr = err
	}
	if !destinationOut {
		if err := texture.SetBlendMode(sdl.BLENDMODE_NONE); err != nil {
			texture.Destroy()
			return nil, fmt.Errorf("set fallback surface-mask blend mode: %w", err)
		}
	}
	r.reportSurfaceMaskMode(destinationOut, destinationOutErr)
	r.mask = &maskEntry{
		texture: texture, width: width, height: height, stripHeight: stripHeight,
		radius: radius, destinationOut: destinationOut, pixels: pixels,
	}
	return r.mask, nil
}

func (r *Renderer) reportSurfaceMaskMode(destinationOut bool, fallbackReason error) {
	if r.diagnostics == nil || r.maskReported {
		return
	}
	r.maskReported = true
	if destinationOut {
		fmt.Fprintln(r.diagnostics, "claygo-ui renderer: surface-mask=destination-out")
		return
	}
	fmt.Fprintf(r.diagnostics, "claygo-ui renderer: surface-mask=cpu-readback reason=%q\n", fallbackReason)
}

// buildSurfaceMaskAlpha writes the static destination-out mask used instead of GPU readback.
func buildSurfaceMaskAlpha(pixels []byte, width, height, stripHeight int, radius float32) {
	clear(pixels)
	radii := [4]float32{radius, radius, radius, radius}
	stripBytes := width * stripHeight * 4
	writeRow := func(destination []byte, y float32) {
		for x := range width {
			coverage := roundedRectCoverage(float32(x)+0.5, y, float32(width), float32(height), radii)
			destination[x*4+3] = uint8(math.Round(255 * float64(1-coverage)))
		}
	}
	for row := range stripHeight {
		writeRow(pixels[row*width*4:(row+1)*width*4], float32(row)+0.5)
		bottomOffset := stripBytes + row*width*4
		writeRow(pixels[bottomOffset:bottomOffset+width*4], float32(height-stripHeight+row)+0.5)
	}
}

// readPixelsInto copies rect into tightly packed RGBA rows. Callers must clamp
// rect to the render target first.
func (r *Renderer) readPixelsInto(rect sdl.Rect, destination []byte) error {
	if rect.W <= 0 || rect.H <= 0 {
		return nil
	}
	surface, err := r.sdl.ReadPixels(&rect)
	if err != nil {
		return err
	}
	defer surface.Destroy()
	if surface.Format != sdl.PIXELFORMAT_RGBA32 {
		converted, err := surface.Convert(sdl.PIXELFORMAT_RGBA32)
		if err != nil {
			return err
		}
		defer converted.Destroy()
		surface = converted
	}
	rowBytes := int(rect.W) * 4
	if len(destination) != rowBytes*int(rect.H) {
		return fmt.Errorf("surface-mask destination has %d bytes, want %d", len(destination), rowBytes*int(rect.H))
	}
	source := surface.Pixels()
	pitch := int(surface.Pitch)
	if pitch < rowBytes {
		return fmt.Errorf("surface-mask source pitch %d is narrower than %d bytes", pitch, rowBytes)
	}
	for row := range int(rect.H) {
		target := destination[row*rowBytes : (row+1)*rowBytes]
		start := row * pitch
		if start+rowBytes > len(source) {
			// Prevent a short read from replaying cached pixels from the previous frame.
			clear(target)
			continue
		}
		copy(target, source[start:start+rowBytes])
	}
	return nil
}

// clampToOutput prevents rounded layout coordinates from requesting nonexistent pixels.
func clampToOutput(rect sdl.Rect, outputWidth, outputHeight int32) sdl.Rect {
	if rect.X < 0 {
		rect.W += rect.X
		rect.X = 0
	}
	if rect.Y < 0 {
		rect.H += rect.Y
		rect.Y = 0
	}
	rect.W = min(rect.W, outputWidth-rect.X)
	rect.H = min(rect.H, outputHeight-rect.Y)
	return rect
}

func maskSurfaceStrips(pixels []byte, width, height, stripHeight int, radius float32) {
	radii := [4]float32{radius, radius, radius, radius}
	stripBytes := width * stripHeight * 4
	maskRow := func(destination []byte, y float32) {
		for x := range width {
			coverage := roundedRectCoverage(float32(x)+0.5, y, float32(width), float32(height), radii)
			if coverage >= 1 {
				continue
			}
			offset := x * 4
			for channelIndex := range 4 {
				destination[offset+channelIndex] = uint8(math.Round(float64(destination[offset+channelIndex]) * float64(coverage)))
			}
		}
	}
	for row := range stripHeight {
		maskRow(pixels[row*width*4:(row+1)*width*4], float32(row)+0.5)
		bottomOffset := stripBytes + row*width*4
		maskRow(pixels[bottomOffset:bottomOffset+width*4], float32(height-stripHeight+row)+0.5)
	}
}

// circlePixels rasterizes the filled circle a rounded rectangle's corners
// are cut from, at shapeScale times its diameter.
func (r *Renderer) circlePixels(key cornerKey) []byte {
	size := key.diameter * shapeScale
	pixels := r.shapeBuffer(size * size * 4)
	radius := float64(size) / 2
	// Only the pixels within one of the edge are partly covered; the rest
	// are decided by their squared distance, without the square root.
	inside, outside := max(0, radius-1), radius+1
	inside, outside = inside*inside, outside*outside
	// Reflect one quadrant about the pixel centre of the supersampled disc.
	stride := size * 4
	for y := range (size + 1) / 2 {
		row := pixels[y*stride : (y+1)*stride]
		dy := float64(y) + 0.5 - radius
		for x := range (size + 1) / 2 {
			dx := float64(x) + 0.5 - radius
			var alpha uint8
			switch squared := dx*dx + dy*dy; {
			case squared <= inside:
				alpha = key.a
			case squared >= outside:
			default:
				coverage := math.Max(0, math.Min(1, 0.5-(math.Hypot(dx, dy)-radius)))
				alpha = uint8(math.Round(float64(key.a) * coverage))
			}
			pixel := [4]byte{key.r, key.g, key.b, alpha}
			copy(row[x*4:], pixel[:])
			copy(row[(size-1-x)*4:], pixel[:])
		}
		copy(pixels[(size-1-y)*stride:], row)
	}
	return pixels
}

func (r *Renderer) createCircleTexture(key cornerKey) (*sdl.Texture, error) {
	size := key.diameter * shapeScale
	pixels := r.circlePixels(key)
	surface, err := sdl.CreateSurfaceFrom(size, size, sdl.PIXELFORMAT_RGBA32, pixels, size*4)
	if err != nil {
		return nil, fmt.Errorf("create rounded-corner surface: %w", err)
	}
	texture, err := r.sdl.CreateTextureFromSurface(surface)
	surface.Destroy()
	runtime.KeepAlive(pixels)
	if err != nil {
		return nil, fmt.Errorf("create rounded-corner texture: %w", err)
	}
	if err := texture.SetBlendMode(sdl.BLENDMODE_BLEND); err != nil {
		texture.Destroy()
		return nil, err
	}
	if err := texture.SetScaleMode(sdl.SCALEMODE_LINEAR); err != nil {
		texture.Destroy()
		return nil, err
	}
	return texture, nil
}

func (r *Renderer) setColor(color claygo.Color) error {
	return r.sdl.SetDrawColor(channel(color.R), channel(color.G), channel(color.B), channel(color.A))
}

func (r *Renderer) pruneTextCache() {
	maps.DeleteFunc(r.texts, func(_ uint32, entry *textEntry) bool {
		if entry.lastUsed == r.frame {
			return false
		}
		entry.destroy()
		return true
	})
}

func (r *Renderer) pruneCornerCache() {
	maps.DeleteFunc(r.corners, func(_ cornerKey, entry *cornerEntry) bool {
		if r.frame-entry.lastUsed <= 8 {
			return false
		}
		entry.texture.Destroy()
		return true
	})
}

func (r *Renderer) pruneBorderCache() {
	maps.DeleteFunc(r.borders, func(_ borderStyle, entry *borderEntry) bool {
		if r.frame-entry.lastUsed <= 8 {
			return false
		}
		entry.texture.Destroy()
		return true
	})
}

func (r *Renderer) pruneBorderKitCache() {
	maps.DeleteFunc(r.borderKits, func(_ borderKitKey, entry *borderKitEntry) bool {
		if r.frame-entry.lastUsed <= 8 {
			return false
		}
		entry.texture.Destroy()
		return true
	})
}

func (r *Renderer) pruneMeshCache() {
	maps.DeleteFunc(r.meshes, func(_ uint32, entry *meshEntry) bool {
		return r.frame-entry.lastUsed > 8
	})
}

func (r *Renderer) pruneImageCache() {
	maps.DeleteFunc(r.images, func(_ imageKey, entry *imageEntry) bool {
		if entry.queued || r.frame-entry.lastUsed <= 8 {
			return false
		}
		if entry.texture != nil {
			entry.texture.Destroy()
		}
		return true
	})
}

func (r *Renderer) destroyTexts() {
	for _, entry := range r.texts {
		entry.destroy()
	}
	clear(r.texts)
	r.destroyTransientTexts()
}

func (r *Renderer) destroyTransientTexts() {
	for _, text := range r.transientTexts {
		text.Destroy()
	}
	r.transientTexts = r.transientTexts[:0]
}

func (r *Renderer) destroyFonts() {
	// Primaries hold their fallbacks by pointer, so they close first.
	for _, font := range r.fonts {
		font.Close()
	}
	clear(r.fonts)
	clear(r.backed)
	for _, font := range r.fallbacks {
		font.Close()
	}
	clear(r.fallbacks)
}

func (r *Renderer) destroyCorners() {
	for _, entry := range r.corners {
		entry.texture.Destroy()
	}
	clear(r.corners)
}

func (r *Renderer) destroyBorders() {
	for _, entry := range r.borders {
		entry.texture.Destroy()
	}
	clear(r.borders)
}

func (r *Renderer) destroyBorderKits() {
	for _, entry := range r.borderKits {
		entry.texture.Destroy()
	}
	clear(r.borderKits)
}

func (r *Renderer) destroyMask() {
	if r.mask != nil {
		r.mask.texture.Destroy()
		r.mask = nil
	}
}

func (r *Renderer) destroyImages() {
	for _, entry := range r.images {
		if entry.texture != nil {
			entry.texture.Destroy()
		}
	}
	clear(r.images)
}

func (r *Renderer) Close() {
	r.SetWake(nil)
	r.cancelImages()
	r.imageWorkers.Wait()
	r.destroyTexts()
	r.destroyCorners()
	r.shapePixels = nil
	r.destroyBorders()
	r.destroyBorderKits()
	r.destroyMask()
	r.destroyImages()
	r.destroyLayers()
	if r.engine != nil {
		r.engine.DestroyRenderer()
	}
	r.destroyFonts()
}

func newPixelScale(logicalWidth, logicalHeight, pixelWidth, pixelHeight int32) pixelScale {
	if logicalWidth <= 0 || logicalHeight <= 0 || pixelWidth <= 0 || pixelHeight <= 0 {
		return pixelScale{x: 1, y: 1, density: 1}
	}
	x := float32(pixelWidth) / float32(logicalWidth)
	y := float32(pixelHeight) / float32(logicalHeight)
	return pixelScale{x: x, y: y, density: min(x, y)}
}

func (s pixelScale) boundingBox(box claygo.BoundingBox) claygo.BoundingBox {
	left := float32(math.Round(float64(box.X * s.x)))
	top := float32(math.Round(float64(box.Y * s.y)))
	right := float32(math.Round(float64((box.X + box.Width) * s.x)))
	bottom := float32(math.Round(float64((box.Y + box.Height) * s.y)))
	return claygo.BoundingBox{X: left, Y: top, Width: right - left, Height: bottom - top}
}

// fallbackFontPaths returns existing fallback paths from the colon-separated override or candidates.
func fallbackFontPaths(override string, candidates ...string) []string {
	var paths []string
	if override != "" {
		for candidate := range strings.SplitSeq(override, ":") {
			if firstFontPath(candidate) != "" && !slices.Contains(paths, candidate) {
				paths = append(paths, candidate)
			}
		}
		return paths
	}
	for _, candidate := range candidates {
		if firstFontPath(candidate) != "" && !slices.Contains(paths, candidate) {
			paths = append(paths, candidate)
		}
	}
	return paths
}

func firstFontPath(candidates ...string) string {
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func minFloat(values ...float32) float32 {
	return slices.Min(values)
}

func channel(value float32) uint8 {
	return uint8(max(0, min(255, value)))
}

// ImagesPending reports whether a file-backed image is still being decoded.
// Like Render, it must be called on the renderer's owning thread.
func (r *Renderer) ImagesPending() bool {
	for _, entry := range r.images {
		if entry.queued {
			return true
		}
	}
	return false
}
