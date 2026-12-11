package runtime

import (
	"image"
	"math"
)

// cursorPicture is one image of a cursor, in straight alpha, and its hotspot.
type cursorPicture struct {
	image      *image.NRGBA
	hotX, hotY int
	// size is the nominal size a cursor theme files the image under.
	size int
}

func (p cursorPicture) width() int  { return p.image.Rect.Dx() }
func (p cursorPicture) height() int { return p.image.Rect.Dy() }

// defaultCursorSize is the cursor size in window units when XCURSOR_SIZE is
// unset, as SDL's Wayland driver assumes.
const defaultCursorSize = 24

// maxCursorSize bounds a cursor's size, nominal or scaled, so that a stray
// XCURSOR_SIZE cannot ask for gigabytes.
const maxCursorSize = 1024

// cursorSizing decides the sizes of a cursor's images from SDL's video
// driver, the window's display scale, and XCURSOR_SIZE, zero when unset.
type cursorSizing struct {
	driver string
	scale  float32
	size   int
}

// pictures returns the images to make a cursor from, the one that sets its
// size first: themed's nearest in size where there are some, else draw's.
//
// Wayland and macOS take the first image's size in window units and show
// the image that suits the display. Wayland's SDL shows the smallest image
// whose area is at least the first's times the scale, not its square, so
// it is given only the one that fits. X11 and Windows show one image as it
// is, in pixels.
func (s cursorSizing) pictures(themed []cursorPicture, draw func(size int) cursorPicture) []cursorPicture {
	nominal := s.size
	if nominal <= 0 {
		nominal = defaultCursorSize
	}
	nominal = min(nominal, maxCursorSize)
	scale := float64(s.scale)
	if !(scale > 0) {
		scale = 1
	}
	scaled := int(min(max(1, math.Round(float64(nominal)*scale)), maxCursorSize))
	pick := func(size int) cursorPicture {
		if len(themed) == 0 {
			return draw(size)
		}
		return nearestPicture(themed, size)
	}
	switch s.driver {
	case "wayland":
		if scaled <= nominal {
			return []cursorPicture{pick(nominal)}
		}
		full := pick(scaled)
		width := max(1, int(math.Round(float64(full.width())/scale)))
		height := max(1, int(math.Round(float64(full.height())/scale)))
		if len(themed) == 0 {
			return []cursorPicture{draw(width), full}
		}
		return []cursorPicture{resizePicture(full, width, height), full}
	case "cocoa":
		pictures := []cursorPicture{draw(nominal), draw(2 * nominal)}
		if scaled != nominal && scaled != 2*nominal {
			pictures = append(pictures, draw(scaled))
		}
		return pictures
	case "x11":
		// libXcursor takes XCURSOR_SIZE in pixels, unscaled.
		if s.size > 0 {
			scaled = nominal
		}
	}
	return []cursorPicture{pick(scaled)}
}

// nearestPicture returns the picture whose nominal size is nearest size,
// the first of a tie, as libXcursor picks it.
func nearestPicture(pictures []cursorPicture, size int) cursorPicture {
	best := pictures[0]
	for _, picture := range pictures[1:] {
		if distance(picture.size, size) < distance(best.size, size) {
			best = picture
		}
	}
	return best
}

func distance(a, b int) int {
	if a > b {
		return a - b
	}
	return b - a
}

// resizePicture scales picture to width by height, each new pixel the
// average of the old ones it covers.
func resizePicture(picture cursorPicture, width, height int) cursorPicture {
	source := picture.image
	sourceWidth, sourceHeight := picture.width(), picture.height()
	if sourceWidth == width && sourceHeight == height {
		return picture
	}
	resized := image.NewNRGBA(image.Rect(0, 0, width, height))
	stepX, stepY := float64(sourceWidth)/float64(width), float64(sourceHeight)/float64(height)
	for y := range height {
		top, bottom := float64(y)*stepY, float64(y+1)*stepY
		for x := range width {
			left, right := float64(x)*stepX, float64(x+1)*stepX
			var red, green, blue, alpha, area float64
			for sy := int(top); sy < sourceHeight && float64(sy) < bottom; sy++ {
				coverY := min(bottom, float64(sy+1)) - max(top, float64(sy))
				for sx := int(left); sx < sourceWidth && float64(sx) < right; sx++ {
					cover := coverY * (min(right, float64(sx+1)) - max(left, float64(sx)))
					pixel := source.NRGBAAt(source.Rect.Min.X+sx, source.Rect.Min.Y+sy)
					weight := cover * float64(pixel.A)
					red += weight * float64(pixel.R)
					green += weight * float64(pixel.G)
					blue += weight * float64(pixel.B)
					alpha += weight
					area += cover
				}
			}
			if alpha == 0 {
				continue
			}
			at := resized.PixOffset(x, y)
			resized.Pix[at] = uint8(math.Round(red / alpha))
			resized.Pix[at+1] = uint8(math.Round(green / alpha))
			resized.Pix[at+2] = uint8(math.Round(blue / alpha))
			resized.Pix[at+3] = uint8(math.Round(alpha / area))
		}
	}
	return cursorPicture{
		image: resized,
		hotX:  min(int(math.Round(float64(picture.hotX)/stepX)), width-1),
		hotY:  min(int(math.Round(float64(picture.hotY)/stepY)), height-1),
		size:  picture.size,
	}
}

// drawMagnifier draws a magnifying glass size pixels square, a plus in its
// lens to zoom in or a minus to zoom out, black edged in white. The hotspot
// is the lens's center, and the proportions are a 24-pixel cursor's.
func drawMagnifier(size int, zoomIn bool) cursorPicture {
	unit := float64(size) / 24
	stroke := max(1, math.Round(2*unit))
	// An even stroke is centered on a pixel's corner and an odd one on a
	// pixel's center, so the sign's edges fall on pixel edges.
	hot := int(11 * unit)
	center, arm := float64(hot), math.Round(4*unit)
	if int(stroke)%2 == 1 {
		center, arm = center+0.5, math.Round(4*unit-0.5)+0.5
	}
	half := stroke / 2
	handleStart, handleEnd := 6.5*unit/math.Sqrt2, 11*unit/math.Sqrt2

	picture := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			dx, dy := float64(x)+0.5-center, float64(y)+0.5-center
			radius := math.Hypot(dx, dy)
			along := min(max((dx+dy)/2, handleStart), handleEnd)
			handle := math.Hypot(dx-along, dy-along)
			sign := boxDistance(dx, dy, arm, half)
			if zoomIn {
				sign = min(sign, boxDistance(dx, dy, half, arm))
			}
			// Halo, rim and handle, lens, then sign, each painted over the
			// last by how much of the pixel it covers.
			var light, alpha float64
			for _, layer := range [...]struct{ distance, light float64 }{
				{min(radius-8*unit, handle-2.5*unit), 1},
				{min(radius-7*unit, handle-1.5*unit), 0},
				{radius - 5*unit, 1},
				{sign, 0},
			} {
				cover := min(max(0.5-layer.distance, 0), 1)
				light = layer.light*cover + light*(1-cover)
				alpha = cover + alpha*(1-cover)
			}
			if alpha == 0 {
				continue
			}
			gray := uint8(math.Round(255 * light / alpha))
			at := picture.PixOffset(x, y)
			picture.Pix[at], picture.Pix[at+1], picture.Pix[at+2] = gray, gray, gray
			picture.Pix[at+3] = uint8(math.Round(255 * alpha))
		}
	}
	hot = min(hot, size-1)
	return cursorPicture{image: picture, hotX: hot, hotY: hot, size: size}
}

// boxDistance is the signed distance from a point to a box around the
// origin halfX by halfY, negative inside.
func boxDistance(x, y, halfX, halfY float64) float64 {
	outX, outY := math.Abs(x)-halfX, math.Abs(y)-halfY
	return math.Hypot(max(outX, 0), max(outY, 0)) + min(max(outX, outY), 0)
}
