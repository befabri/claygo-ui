package runtime

import (
	"math"
	"slices"

	"github.com/befabri/claygo"
)

// CanvasOptions configures a persistent output-sized shell surface. Reserved
// is the band kept clear for tiled windows, in layout units, along Edge.
type CanvasOptions struct {
	Edge     DockEdge
	Reserved int
}

// Rect is a half-open rectangle. CanvasRequest uses layout units; CanvasFrame
// uses surface units for Input and buffer pixels for Visible.
type Rect struct{ X, Y, Width, Height int }

// Contains reports whether the point lies inside the rectangle.
func (r Rect) Contains(x, y float32) bool {
	return x >= float32(r.X) && x < float32(r.X+r.Width) && y >= float32(r.Y) && y < float32(r.Y+r.Height)
}

// Region explicitly distinguishes an empty region from the entire surface.
type Region struct {
	Full  bool
	Rects []Rect
}

// Contains reports whether the point lies inside the region.
func (r Region) Contains(x, y float32) bool {
	return r.Full || slices.ContainsFunc(r.Rects, func(rect Rect) bool { return rect.Contains(x, y) })
}

// CanvasRequest describes interaction and coverage without changing surface
// geometry. Element IDs are resolved after this frame's Clay layout completes,
// so compositor regions and the rendered picture use the same boxes.
type CanvasRequest struct {
	Edge            DockEdge
	Reserved        int
	Keyboard        bool
	Input           Region
	Visible         Region
	InputElements   []string
	VisibleElements []string
}

// CanvasFrame is a surface's metadata for the buffer about to be submitted.
// Reserved and Input use surface coordinates; Visible uses buffer coordinates.
type CanvasFrame struct {
	Edge     DockEdge
	Reserved int
	Input    Region
	Visible  Region
}

// canvasSurface stages metadata without committing; SDL presentation carries
// it with the buffer. SetGrab changes desired ownership after submission;
// native release may wait until the compositor applies the staged input.
type canvasSurface interface {
	PlatformSurface
	StageCanvas(CanvasFrame) error
	SetGrab(bool) error
	// ForceReleaseGrab retires ownership and any pending input callback when
	// the runtime's acknowledgment deadline expires.
	ForceReleaseGrab()
	GrabActive() bool
	TakeGrabCanceled() bool
	TakeInputApplied() bool
}

// Clone copies the region's rectangles.
func (r Region) Clone() Region {
	r.Rects = slices.Clone(r.Rects)
	return r
}

// Within compares region unions, including a rectangle covered by several
// adjacent boundary rectangles. Subtracting each covered intersection avoids
// mistaking the boundary's transparent gaps for covered input.
func (region Region) Within(boundary Region) bool {
	if boundary.Full {
		return true
	}
	if region.Full {
		return false
	}
	for _, rect := range region.Rects {
		if rect.Width <= 0 || rect.Height <= 0 {
			continue
		}
		remaining := []Rect{rect}
		for _, cover := range boundary.Rects {
			var next []Rect
			for _, piece := range remaining {
				x0, y0 := max(piece.X, cover.X), max(piece.Y, cover.Y)
				x1, y1 := min(piece.X+piece.Width, cover.X+cover.Width), min(piece.Y+piece.Height, cover.Y+cover.Height)
				if x1 <= x0 || y1 <= y0 {
					next = append(next, piece)
					continue
				}
				for _, uncovered := range []Rect{
					{X: piece.X, Y: piece.Y, Width: x0 - piece.X, Height: piece.Height},
					{X: x1, Y: piece.Y, Width: piece.X + piece.Width - x1, Height: piece.Height},
					{X: x0, Y: piece.Y, Width: x1 - x0, Height: y0 - piece.Y},
					{X: x0, Y: y1, Width: x1 - x0, Height: piece.Y + piece.Height - y1},
				} {
					if uncovered.Width > 0 && uncovered.Height > 0 {
						next = append(next, uncovered)
					}
				}
			}
			remaining = next
			if len(remaining) == 0 {
				break
			}
		}
		if len(remaining) != 0 {
			return false
		}
	}
	return true
}

func cloneCanvas(request CanvasRequest) CanvasRequest {
	request.Input = request.Input.Clone()
	request.Visible = request.Visible.Clone()
	request.InputElements = slices.Clone(request.InputElements)
	request.VisibleElements = slices.Clone(request.VisibleElements)
	return request
}

// Clone copies the frame's regions.
func (f CanvasFrame) Clone() CanvasFrame {
	f.Input = f.Input.Clone()
	f.Visible = f.Visible.Clone()
	return f
}

// resolveRegion converts layout-unit rectangles and the boxes of the named
// elements to a region in the target space, clipped to the layout and
// rounded outward so it covers every requested layout unit.
func resolveRegion(region Region, ids []string, clay *claygo.Context, width, height, xScale, yScale float32) Region {
	if region.Full {
		return Region{Full: true}
	}
	resolved := Region{}
	add := func(box claygo.BoundingBox) {
		x0, y0 := max(box.X, 0), max(box.Y, 0)
		x1, y1 := min(box.X+box.Width, width), min(box.Y+box.Height, height)
		if x1 <= x0 || y1 <= y0 {
			return
		}
		x, y := int(math.Floor(float64(x0*xScale))), int(math.Floor(float64(y0*yScale)))
		right, bottom := int(math.Ceil(float64(x1*xScale))), int(math.Ceil(float64(y1*yScale)))
		resolved.Rects = append(resolved.Rects, Rect{X: x, Y: y, Width: right - x, Height: bottom - y})
	}
	for _, rect := range region.Rects {
		add(claygo.BoundingBox{X: float32(rect.X), Y: float32(rect.Y), Width: float32(rect.Width), Height: float32(rect.Height)})
	}
	for _, id := range ids {
		if data := clay.GetElementData(claygo.GetElementID(id)); data.Found {
			add(data.BoundingBox)
		}
	}
	return resolved
}

// ScaleDockRequest converts a strip placement to surface coordinates.
func ScaleDockRequest(request DockRequest, scale float32) DockRequest {
	return DockRequest{
		Height:    windowMargin(request.Height, scale),
		Width:     windowMargin(request.Width, scale),
		Margin:    windowMargin(request.Margin, scale),
		Inset:     windowMargin(request.Inset, scale),
		Exclusive: windowMargin(request.Exclusive, scale),
	}
}
