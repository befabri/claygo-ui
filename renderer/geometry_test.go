package renderer

import (
	"math"
	"runtime"
	"slices"
	"testing"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/internal/sdltest"
)

// A mesh can draw paths over both indexed triangles and triangle triples.
// Extending its indices must leave the caller's backing array untouched.
func TestMeshPathsOverTriangles(t *testing.T) {
	box := claygo.BoundingBox{Width: 40, Height: 20}
	paths := []MeshPath{
		{Points: []claygo.Vector2{{}, {X: 1}, {X: 1, Y: 1}, {}}, Fill: true},
		{Points: []claygo.Vector2{{}, {}, {Y: 1}}, Width: 1},
		{Points: []claygo.Vector2{{}, {X: 1}, {Y: 1}}, Width: 2, Closed: true},
	}
	for _, indexed := range []bool{false, true} {
		source := []int32{2, 1, 0, -1, -1, -1}
		mesh := Mesh{Vertices: make([]MeshVertex, 3), Paths: paths}
		want := []int32{0, 1, 2}
		if indexed {
			mesh.Indices = source[:3]
			want = slices.Clone(mesh.Indices)
		}
		vertices, indices, err := new(meshEntry).geometry(mesh, box, box, 1)
		if err != nil {
			t.Fatal(err)
		}
		// Triangle, filled triangle with fringe, hairline, closed stroke.
		if len(vertices) != 3+6+8+12 || len(indices) != 3+21+12+54 || !slices.Equal(indices[:3], want) {
			t.Fatalf("indexed=%v: %d vertices, indices %v", indexed, len(vertices), indices)
		}
		if !slices.Equal(source, []int32{2, 1, 0, -1, -1, -1}) {
			t.Fatalf("source indices changed to %v", source)
		}
		for _, index := range indices[3:] {
			if index < 3 || int(index) >= len(vertices) {
				t.Fatalf("path index %d outside path vertices", index)
			}
		}
	}
}

func TestMeshBuffersFollowPathChanges(t *testing.T) {
	box := claygo.BoundingBox{Width: 40, Height: 20}
	mesh := Mesh{Paths: []MeshPath{{
		Points: []claygo.Vector2{{}, {X: 1}}, Width: 1, Color: claygo.RGBA(255, 0, 0, 255),
	}}}
	// A triangle-only entry can have a borrowed buffer of exactly the
	// right capacity for the new path. It must still be left alone.
	borrowed := make([]int32, 12)
	entry := meshEntry{indices: borrowed}
	vertices, indices, err := entry.geometry(mesh, box, box, 1)
	if err != nil {
		t.Fatal(err)
	}
	if &indices[0] == &borrowed[0] || !slices.Equal(borrowed, make([]int32, 12)) {
		t.Fatal("path replaced caller-owned triangle indices")
	}
	entry.vertices, entry.indices, entry.sourcePaths = vertices, indices, mesh.Paths
	box.X = 3.5
	mesh.Paths[0].Color = claygo.RGBA(0, 0, 255, 128)
	moved, rebuilt, err := entry.geometry(mesh, box, box, 1)
	if err != nil {
		t.Fatal(err)
	}
	if &moved[0] != &vertices[0] || &rebuilt[0] != &indices[0] {
		t.Fatal("moving and recolouring a line replaced its buffers")
	}
	if moved[1].Position.X != box.X || moved[1].Color.B != 1 || moved[1].Color.R != 0 {
		t.Fatalf("reused buffer contains stale geometry: %+v", moved[1])
	}
	// A denser output adds a solid core. Compare a rebuild with a fresh mesh.
	got, gotIndices, err := entry.geometry(mesh, box, box, 2)
	if err != nil {
		t.Fatal(err)
	}
	want, wantIndices, err := new(meshEntry).geometry(mesh, box, box, 2)
	if err != nil || len(gotIndices) != 18 || !slices.Equal(got, want) || !slices.Equal(gotIndices, wantIndices) {
		t.Fatalf("rebuilt stroke at density 2 differs from a fresh one: %v", err)
	}
}

func TestMeshPathScratchHandlesLongAndCollapsedPaths(t *testing.T) {
	box := claygo.BoundingBox{Width: 80, Height: 20}
	points := make([]claygo.Vector2, 100)
	for i := range points {
		points[i].X = float32(i) / float32(len(points))
	}
	mesh := Mesh{Paths: []MeshPath{
		{Points: points, Width: 1},
		{Points: points[:1], Fill: true},
		{Points: points[:2]},
		{Points: []claygo.Vector2{{}, {}}, Width: 1},
		{Points: points[:2], Width: 1},
	}}
	vertices, indices, err := new(meshEntry).geometry(mesh, box, box, 1)
	if err != nil || len(vertices) != 4*102 || len(indices) != 12*100 {
		t.Fatalf("got %d vertices, %d indices, %v", len(vertices), len(indices), err)
	}
}

func TestMeshCacheSurvivesInvalidReplacement(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	sdltest.LoadSDL(t)
	t.Cleanup(func() { _ = sdl.CloseLibrary() })
	if err := sdl.Init(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sdl.Quit)
	target := newSoftwareTarget(t, 40, 20)
	command := claygo.RenderCommand{CommandType: claygo.RenderCommandTypeCustom, ID: 1,
		BoundingBox: claygo.BoundingBox{Width: 40, Height: 20}}
	red := claygo.RGBA(255, 0, 0, 255)
	mesh := Mesh{Revision: 1, Vertices: []MeshVertex{
		{Color: red}, {Position: claygo.Vector2{X: 1}, Color: red}, {Position: claygo.Vector2{Y: 1}, Color: red},
	}}
	command.RenderData.Custom.CustomData = mesh
	target.render(t, command)
	for _, invalid := range []Mesh{
		{Vertices: make([]MeshVertex, 2)},
		{Vertices: make([]MeshVertex, 3), Indices: []int32{0}},
		{Vertices: make([]MeshVertex, 3), Indices: []int32{0, 1, 3}},
	} {
		if err := target.renderer.drawMesh(command, invalid); err == nil {
			t.Fatal("invalid replacement accepted")
		}
	}
	target.render(t, command)
	if got := target.pixel(5, 5); got != [4]uint8{255, 0, 0, 255} {
		t.Fatalf("rejected mesh overwrote the cached triangle: %v", got)
	}
	if err := target.renderer.drawMesh(command, Mesh{}); err != nil || target.renderer.meshes[command.ID] != nil {
		t.Fatalf("empty mesh did not release its cache entry: %v", err)
	}
}

// Exercise both long outlines and the many short strokes of a dial.
func BenchmarkMeshPaths(b *testing.B) {
	box := claygo.BoundingBox{Width: 64, Height: 64}
	var arcs, ticks Mesh
	for i := range 3 {
		points := make([]claygo.Vector2, 33)
		for j := range points {
			y, x := math.Sincos(float64(j)/16 - 1)
			r := float32(i+1) / 6
			points[j] = claygo.Vector2{X: .5 + r*float32(x), Y: .5 + r*float32(y)}
		}
		arcs.Paths = append(arcs.Paths, MeshPath{Width: 1.5, Points: points})
	}
	for i := range 60 {
		x := float32(i) / 60
		ticks.Paths = append(ticks.Paths, MeshPath{Width: 1, Points: []claygo.Vector2{{X: x}, {X: x, Y: 1}}})
	}
	for name, mesh := range map[string]Mesh{"arcs": arcs, "ticks": ticks} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, _, err := new(meshEntry).geometry(mesh, box, box, 1); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
