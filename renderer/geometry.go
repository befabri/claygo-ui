package renderer

import (
	"fmt"
	"math"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
)

// Mesh is a triangle mesh, and paths drawn over it, with positions
// normalized to its Clay element's bounding box.
type Mesh struct {
	// Revision enables geometry reuse when non-zero; increment it after
	// changing Vertices, Indices or Paths.
	Revision uint64
	Vertices []MeshVertex
	Indices  []int32
	// Paths are lines and shapes drawn over the triangles, in order. The
	// renderer builds them at the pixel density it draws at, with their
	// edges blended over a device pixel, where a triangle's edge is not
	// blended at all. Triangles are placed in the element's box rounded to
	// whole pixels, paths in its exact box, so they keep their places to a
	// fraction of a pixel.
	Paths []MeshPath
}

// MeshVertex is a normalized mesh position and color.
type MeshVertex struct {
	Position claygo.Vector2
	Color    claygo.Color
}

// MeshPath is a line through Points, normalized as a mesh's vertices are,
// Width layout units wide, or with Fill the convex shape they enclose, so a
// curve or a circle flattened into its points stays smooth. A line ends
// square at its first and last points, where a line that carries on, in
// the next row's mesh say, meets it without a seam; Closed joins the last
// point to the first instead.
type MeshPath struct {
	Points []claygo.Vector2
	Width  float32
	Color  claygo.Color
	Closed bool
	Fill   bool
}

// strokeMiterLimit caps how far a join's corner reaches, in half widths,
// so a sharp turn does not spike.
const strokeMiterLimit float32 = 4

// Reuse the storage of a moving or recoloured mesh. Matching capacity
// exactly lets a smaller replacement shed a large mesh's buffers.
func meshBuffer[T any](old []T, size, extra int) []T {
	if cap(old) == size+extra {
		return old[:size]
	}
	return make([]T, size, size+extra)
}

// geometry returns mesh's triangles in box, the element's box rounded
// to whole pixels, and its paths in exact, the element's box in pixels.
// Validate the input before overwriting any of the previous geometry.
func (entry *meshEntry) geometry(mesh Mesh, box, exact claygo.BoundingBox, density float32) ([]sdl.Vertex, []int32, error) {
	if len(mesh.Vertices) == 0 && len(mesh.Paths) == 0 {
		return nil, nil, nil
	}
	if len(mesh.Indices) == 0 && len(mesh.Vertices)%3 != 0 {
		return nil, nil, fmt.Errorf("unindexed mesh has %d vertices; want triangle triples", len(mesh.Vertices))
	}
	for _, index := range mesh.Indices {
		if index < 0 || int(index) >= len(mesh.Vertices) {
			return nil, nil, fmt.Errorf("mesh index %d is outside %d vertices", index, len(mesh.Vertices))
		}
	}
	if len(mesh.Indices)%3 != 0 {
		return nil, nil, fmt.Errorf("mesh has %d indices; want triangle triples", len(mesh.Indices))
	}
	extraVertices, extraIndices, longest := pathCapacity(mesh.Paths, density)
	vertices := meshBuffer(entry.vertices, len(mesh.Vertices), extraVertices)
	for index, vertex := range mesh.Vertices {
		vertices[index] = sdl.Vertex{
			Position: sdl.FPoint{
				X: box.X + vertex.Position.X*box.Width,
				Y: box.Y + vertex.Position.Y*box.Height,
			},
			Color: fColor(vertex.Color, 1),
		}
	}
	if len(mesh.Paths) == 0 {
		return vertices, mesh.Indices, nil
	}
	// A triangle-only entry borrows its indices from the caller. Only a
	// mesh with paths owns an index buffer that we can overwrite.
	var indices []int32
	if len(entry.sourcePaths) != 0 {
		indices = entry.indices
	}
	if len(mesh.Indices) == 0 {
		indices = meshBuffer(indices, len(vertices), extraIndices)
		for index := range indices {
			indices[index] = int32(index)
		}
	} else {
		indices = meshBuffer(indices, len(mesh.Indices), extraIndices)
		copy(indices, mesh.Indices)
	}
	var local [64]sdl.FPoint
	scratch := local[:0]
	if longest > len(local) {
		scratch = make([]sdl.FPoint, 0, longest)
	}
	for _, path := range mesh.Paths {
		points := pathPoints(scratch, path, exact)
		if path.Fill {
			vertices, indices = appendFill(vertices, indices, points, path.Color)
		} else {
			vertices, indices = appendStroke(vertices, indices, points, path, density)
		}
	}
	return vertices, indices, nil
}

// pathCapacity counts the triangles and their edge fades before pathPoints
// removes repeated points. All paths share the longest path's scratch space.
func pathCapacity(paths []MeshPath, density float32) (vertices, indices, longest int) {
	for _, path := range paths {
		n := len(path.Points)
		longest = max(longest, n)
		if path.Fill {
			if n >= 3 {
				vertices += 2 * n
				indices += 6*n + 3*(n-2) // fringe and triangle fan
			}
			continue
		}
		width := path.Width * density
		if n < 2 || width <= 0 {
			continue
		}
		vertices += 4 * n
		segments := n - 1
		if path.Closed && n > 2 {
			segments++
		}
		indices += 12 * segments // two fades
		if width > 1 {
			indices += 6 * segments // solid core
		}
	}
	return vertices, indices, longest
}

// pathPoints returns path's points in the pixels of box, without repeats,
// nor a last point back on the first of a closed or filled path.
func pathPoints(points []sdl.FPoint, path MeshPath, box claygo.BoundingBox) []sdl.FPoint {
	for _, point := range path.Points {
		next := sdl.FPoint{X: box.X + point.X*box.Width, Y: box.Y + point.Y*box.Height}
		if count := len(points); count == 0 || !samePoint(points[count-1], next) {
			points = append(points, next)
		}
	}
	if (path.Closed || path.Fill) && len(points) > 1 && samePoint(points[0], points[len(points)-1]) {
		points = points[:len(points)-1]
	}
	return points
}

// appendFill adds the triangles of the convex shape through points. Its
// inside is opaque and its edge fades to nothing over a pixel centred on
// it, which is how much of each pixel the edge covers.
func appendFill(vertices []sdl.Vertex, indices []int32, points []sdl.FPoint, color claygo.Color) ([]sdl.Vertex, []int32) {
	count := len(points)
	if count < 3 {
		return vertices, indices
	}
	// Normals point out of the shape whichever way its points run.
	area := float32(0)
	for i, point := range points {
		next := points[(i+1)%count]
		area += point.X*next.Y - next.X*point.Y
	}
	outward := float32(1)
	if area > 0 {
		outward = -1
	}
	normal := func(i int) (float32, float32) {
		from, to := points[i], points[(i+1)%count]
		dx, dy := to.X-from.X, to.Y-from.Y
		length := float32(math.Hypot(float64(dx), float64(dy)))
		return outward * -dy / length, outward * dx / length
	}
	solid, faded := fColor(color, 1), fColor(color, 0)
	base := int32(len(vertices))
	for i, point := range points {
		ax, ay := normal((i - 1 + count) % count)
		bx, by := normal(i)
		nx, ny := joinNormal(ax, ay, bx, by)
		vertices = append(vertices,
			sdl.Vertex{Position: sdl.FPoint{X: point.X - nx/2, Y: point.Y - ny/2}, Color: solid},
			sdl.Vertex{Position: sdl.FPoint{X: point.X + nx/2, Y: point.Y + ny/2}, Color: faded},
		)
	}
	for i := range count {
		inner, outer := base+int32(2*i), base+int32(2*i+1)
		nextInner, nextOuter := base+int32(2*((i+1)%count)), base+int32(2*((i+1)%count)+1)
		indices = append(indices, inner, outer, nextOuter, inner, nextOuter, nextInner)
		if i > 0 && i < count-1 {
			indices = append(indices, base, inner, nextInner)
		}
	}
	return vertices, indices
}

// joinNormal returns the normal at a join of the segments whose normals
// are a and b: their mean, lengthened so an outline keeps its width
// through the turn.
func joinNormal(ax, ay, bx, by float32) (float32, float32) {
	mx, my := ax+bx, ay+by
	length := float32(math.Hypot(float64(mx), float64(my)))
	if length < 1e-6 {
		return bx, by
	}
	mx, my = mx/length, my/length
	reach := 1 / max(mx*bx+my*by, 1/strokeMiterLimit)
	return mx * reach, my * reach
}

// appendStroke adds the triangles of the line through points, path's
// width at density. Its core is opaque and each side fades to nothing over
// a pixel centred on the line's edge, which is how much of each pixel the
// edge covers. A line narrower than a pixel is the fade alone, as faint as
// it is thin.
func appendStroke(vertices []sdl.Vertex, indices []int32, points []sdl.FPoint, path MeshPath, density float32) ([]sdl.Vertex, []int32) {
	width := path.Width * density
	closed := path.Closed && len(points) > 2
	if width <= 0 || len(points) < 2 {
		return vertices, indices
	}
	segments := len(points) - 1
	if closed {
		segments = len(points)
	}
	// normal is the unit normal of the segment from point i to the next.
	normal := func(i int) (float32, float32) {
		from, to := points[i], points[(i+1)%len(points)]
		dx, dy := to.X-from.X, to.Y-from.Y
		length := float32(math.Hypot(float64(dx), float64(dy)))
		return -dy / length, dx / length
	}
	core := max(width-1, 0) / 2
	solid, faded := fColor(path.Color, min(width, 1)), fColor(path.Color, 0)
	base := int32(len(vertices))
	for i, point := range points {
		var nx, ny float32
		switch {
		case !closed && i == 0:
			nx, ny = normal(0)
		case !closed && i == len(points)-1:
			nx, ny = normal(segments - 1)
		default:
			ax, ay := normal((i - 1 + len(points)) % len(points))
			bx, by := normal(i)
			nx, ny = joinNormal(ax, ay, bx, by)
		}
		vertices = append(vertices,
			sdl.Vertex{Position: sdl.FPoint{X: point.X + nx*(core+1), Y: point.Y + ny*(core+1)}, Color: faded},
			sdl.Vertex{Position: sdl.FPoint{X: point.X + nx*core, Y: point.Y + ny*core}, Color: solid},
			sdl.Vertex{Position: sdl.FPoint{X: point.X - nx*core, Y: point.Y - ny*core}, Color: solid},
			sdl.Vertex{Position: sdl.FPoint{X: point.X - nx*(core+1), Y: point.Y - ny*(core+1)}, Color: faded},
		)
	}
	for i := range segments {
		from := base + int32(4*i)
		to := base + int32(4*((i+1)%len(points)))
		// The fade on each side, and the core between them when it has width.
		for band := int32(0); band < 3; band++ {
			if band == 1 && core == 0 {
				continue
			}
			indices = append(indices, from+band, from+band+1, to+band+1, from+band, to+band+1, to+band)
		}
	}
	return vertices, indices
}

func samePoint(a, b sdl.FPoint) bool {
	return math.Abs(float64(a.X-b.X)) < 1e-3 && math.Abs(float64(a.Y-b.Y)) < 1e-3
}

// fColor is color as SDL takes it, its alpha scaled by coverage.
func fColor(color claygo.Color, coverage float32) sdl.FColor {
	return sdl.FColor{R: color.R / 255, G: color.G / 255, B: color.B / 255, A: color.A / 255 * coverage}
}

type meshEntry struct {
	revision       uint64
	box, exact     claygo.BoundingBox
	density        float32
	sourceVertices []MeshVertex
	sourceIndices  []int32
	sourcePaths    []MeshPath
	vertices       []sdl.Vertex
	indices        []int32
	// bounds holds the vertices, which may reach outside the box.
	bounds   pixelBounds
	lastUsed uint64
}

// matches reports whether entry holds mesh's geometry for box and exact at
// density; paths are built for a density, so a change of density rebuilds
// them, and placed in exact, which only a mesh with paths compares.
func (entry *meshEntry) matches(mesh Mesh, box, exact claygo.BoundingBox, density float32) bool {
	if entry == nil || mesh.Revision == 0 || entry.revision != mesh.Revision || entry.box != box || entry.density != density ||
		len(mesh.Paths) != 0 && entry.exact != exact ||
		len(entry.sourceVertices) != len(mesh.Vertices) || len(entry.sourceIndices) != len(mesh.Indices) ||
		len(entry.sourcePaths) != len(mesh.Paths) {
		return false
	}
	if len(mesh.Vertices) != 0 && &entry.sourceVertices[0] != &mesh.Vertices[0] {
		return false
	}
	if len(mesh.Paths) != 0 && &entry.sourcePaths[0] != &mesh.Paths[0] {
		return false
	}
	return len(mesh.Indices) == 0 || &entry.sourceIndices[0] == &mesh.Indices[0]
}

func (r *Renderer) drawMesh(command claygo.RenderCommand, mesh Mesh) error {
	box := r.scale.boundingBox(command.BoundingBox)
	logical := command.BoundingBox
	exact := claygo.BoundingBox{X: logical.X * r.scale.x, Y: logical.Y * r.scale.y, Width: logical.Width * r.scale.x, Height: logical.Height * r.scale.y}
	density := r.scale.density
	entry := r.meshes[command.ID]
	if !entry.matches(mesh, box, exact, density) {
		if entry == nil {
			entry = new(meshEntry)
		}
		vertices, indices, err := entry.geometry(mesh, box, exact, density)
		if err != nil {
			return err
		}
		*entry = meshEntry{
			revision: mesh.Revision, box: box, exact: exact, density: density,
			sourceVertices: mesh.Vertices, sourceIndices: mesh.Indices, sourcePaths: mesh.Paths,
			vertices: vertices, indices: indices, bounds: verticesBounds(vertices),
		}
		if mesh.Revision != 0 {
			r.meshes[command.ID] = entry
		} else {
			delete(r.meshes, command.ID)
		}
	}
	entry.lastUsed = r.frame
	if len(entry.vertices) == 0 {
		return nil
	}
	r.touchLayer(entry.bounds)
	vertices := entry.vertices
	if r.faded < 1 {
		r.fadedVertices = append(r.fadedVertices[:0], vertices...)
		for i := range r.fadedVertices {
			r.fadedVertices[i].Color.A *= r.faded
		}
		vertices = r.fadedVertices
	}
	if err := r.sdl.RenderGeometry(nil, vertices, entry.indices); err != nil {
		return fmt.Errorf("render custom mesh: %w", err)
	}
	return nil
}

// verticesBounds bounds the pixels triangles through vertices can touch.
func verticesBounds(vertices []sdl.Vertex) pixelBounds {
	if len(vertices) == 0 {
		return pixelBounds{}
	}
	bounds := pixelBounds{vertices[0].Position.X, vertices[0].Position.Y, vertices[0].Position.X, vertices[0].Position.Y}
	for _, vertex := range vertices[1:] {
		bounds.left, bounds.right = min(bounds.left, vertex.Position.X), max(bounds.right, vertex.Position.X)
		bounds.top, bounds.bottom = min(bounds.top, vertex.Position.Y), max(bounds.bottom, vertex.Position.Y)
	}
	return pixelBounds{bounds.left - 1, bounds.top - 1, bounds.right + 1, bounds.bottom + 1}
}
