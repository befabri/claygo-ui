package renderer

import (
	"math"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
)

// imageGeometry returns aspect-preserving image vertices and indices with
// optional cropping and a one-pixel fringe around rounded corners.
func imageGeometry(box claygo.BoundingBox, width, height int, corners claygo.CornerRadius, density float32, cover bool, opacity float32) ([]sdl.Vertex, []int32) {
	if box.Width <= 0 || box.Height <= 0 || width <= 0 || height <= 0 {
		return nil, nil
	}
	factor := min(box.Width/float32(width), box.Height/float32(height))
	if cover {
		factor = max(box.Width/float32(width), box.Height/float32(height))
	}
	imageWidth, imageHeight := float32(width)*factor, float32(height)*factor
	imageX, imageY := box.X+(box.Width-imageWidth)/2, box.Y+(box.Height-imageHeight)/2
	if !cover {
		box = claygo.BoundingBox{X: imageX, Y: imageY, Width: imageWidth, Height: imageHeight}
	}
	// The texture is premultiplied, so alpha scales its colors too.
	vertex := func(x, y, alpha float32) sdl.Vertex {
		return sdl.Vertex{
			Position: sdl.FPoint{X: x, Y: y},
			TexCoord: sdl.FPoint{X: (x - imageX) / imageWidth, Y: (y - imageY) / imageHeight},
			Color:    sdl.FColor{R: alpha, G: alpha, B: alpha, A: alpha},
		}
	}
	opacity = max(0, min(1, opacity))
	if corners == (claygo.CornerRadius{}) {
		return []sdl.Vertex{
			vertex(box.X, box.Y, opacity), vertex(box.X+box.Width, box.Y, opacity),
			vertex(box.X+box.Width, box.Y+box.Height, opacity), vertex(box.X, box.Y+box.Height, opacity),
		}, []int32{0, 1, 2, 0, 2, 3}
	}
	const steps = 12
	vertices := make([]sdl.Vertex, 1, 1+8*(steps+1))
	vertices[0] = vertex(box.X+box.Width/2, box.Y+box.Height/2, opacity)
	for corner, radius := range []float32{corners.TopRight, corners.BottomRight, corners.BottomLeft, corners.TopLeft} {
		radius = max(0, min(radius*density, min(box.Width, box.Height)/2))
		cx, cy := box.X+radius, box.Y+radius
		if corner < 2 {
			cx = box.X + box.Width - radius
		}
		if corner == 1 || corner == 2 {
			cy = box.Y + box.Height - radius
		}
		for step := range steps + 1 {
			angle := (float64(corner-1) + float64(step)/steps) * math.Pi / 2
			dx, dy := float32(math.Cos(angle)), float32(math.Sin(angle))
			inner := max(0, radius-0.5)
			outer := radius + 0.5
			vertices = append(vertices, vertex(cx+dx*inner, cy+dy*inner, opacity), vertex(cx+dx*outer, cy+dy*outer, 0))
		}
	}
	count := int32((len(vertices) - 1) / 2)
	indices := make([]int32, 0, count*9)
	for i := range count {
		current, next := 1+i*2, 1+((i+1)%count)*2
		indices = append(indices, 0, current, next, current, current+1, next+1, current, next+1, next)
	}
	return vertices, indices
}
