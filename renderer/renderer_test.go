package renderer

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	goruntime "runtime"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/Zyko0/go-sdl3/ttf"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/internal/sdltest"
)

func TestSurfaceMaskDiagnosticsReportOnlyTheSelectedPathOnce(t *testing.T) {
	var output bytes.Buffer
	renderer := &Renderer{diagnostics: &output}
	renderer.reportSurfaceMaskMode(false, errors.New("unsupported"))
	renderer.reportSurfaceMaskMode(true, nil)
	if got, want := output.String(), "claygo-ui renderer: surface-mask=cpu-readback reason=\"unsupported\"\n"; got != want {
		t.Fatalf("diagnostics = %q, want %q", got, want)
	}
}

func TestPixelScaleMapsLogicalEdgesToPhysicalPixels(t *testing.T) {
	scale := newPixelScale(800, 600, 1600, 1200)
	if scale.density != 2 {
		t.Fatalf("density = %v, want 2", scale.density)
	}
	got := scale.boundingBox(claygo.BoundingBox{X: 10.25, Y: 20.25, Width: 30.5, Height: 40.5})
	want := claygo.BoundingBox{X: 21, Y: 41, Width: 61, Height: 81}
	if got != want {
		t.Fatalf("boundingBox() = %#v, want %#v", got, want)
	}
}

func TestRoundedRectCenterFillsDoNotOverlap(t *testing.T) {
	box := sdl.FRect{X: 11, Y: 17, W: 113, H: 71}
	fills := new(Renderer).roundedRectCenterFills(box, 13)
	if len(fills) != 3 {
		t.Fatalf("center fills = %#v", fills)
	}
	area := float32(0)
	for index, fill := range fills {
		area += fill.W * fill.H
		for other := index + 1; other < len(fills); other++ {
			intersectionWidth := min(fill.X+fill.W, fills[other].X+fills[other].W) - max(fill.X, fills[other].X)
			intersectionHeight := min(fill.Y+fill.H, fills[other].Y+fills[other].H) - max(fill.Y, fills[other].Y)
			if intersectionWidth > 0 && intersectionHeight > 0 {
				t.Fatalf("center fills overlap: %#v and %#v", fill, fills[other])
			}
		}
	}
	wantArea := box.W*box.H - 4*13*13
	if area != wantArea {
		t.Fatalf("center fill area = %v, want %v", area, wantArea)
	}
}

func TestSquareBorderRectsCoverOnlyTheBorder(t *testing.T) {
	box := claygo.BoundingBox{X: 10, Y: 20, Width: 100, Height: 60}
	rects, count := squareBorderRects(box, 2, 3, 4, 5)
	if count != 4 {
		t.Fatalf("square border has %d rects, want 4: %#v", count, rects)
	}
	area := float32(0)
	for index, rect := range rects[:count] {
		area += rect.W * rect.H
		for other := index + 1; other < count; other++ {
			candidate := rects[other]
			width := min(rect.X+rect.W, candidate.X+candidate.W) - max(rect.X, candidate.X)
			height := min(rect.Y+rect.H, candidate.Y+candidate.H) - max(rect.Y, candidate.Y)
			if width > 0 && height > 0 {
				t.Fatalf("square border rects overlap: %#v and %#v", rect, candidate)
			}
		}
	}
	want := box.Width*box.Height - (box.Width-2-3)*(box.Height-4-5)
	if area != want {
		t.Fatalf("square border area = %v, want %v", area, want)
	}
}

func TestMeshGeometryMapsNormalizedVerticesAndRejectsBadIndices(t *testing.T) {
	mesh := Mesh{
		Vertices: []MeshVertex{
			{Position: claygo.Vector2{}, Color: claygo.RGBA(255, 0, 0, 128)},
			{Position: claygo.Vector2{X: 1}, Color: claygo.RGBA(0, 255, 0, 255)},
			{Position: claygo.Vector2{X: 1, Y: 1}, Color: claygo.RGBA(0, 0, 255, 255)},
		},
		Indices: []int32{0, 1, 2},
	}
	box := claygo.BoundingBox{X: 10, Y: 20, Width: 80, Height: 40}
	vertices, indices, err := new(meshEntry).geometry(mesh, box, box, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(vertices) != 3 || len(indices) != 3 || vertices[2].Position != (sdl.FPoint{X: 90, Y: 60}) ||
		vertices[0].Color.R != 1 || vertices[0].Color.A != float32(128)/255 {
		t.Fatalf("mesh geometry = %#v, %#v", vertices, indices)
	}
	mesh.Indices[2] = 3
	if _, _, err := new(meshEntry).geometry(mesh, claygo.BoundingBox{}, claygo.BoundingBox{}, 1); err == nil {
		t.Fatal("out-of-range mesh index was accepted")
	}
}

func TestMeshCacheRequiresRevisionSourceAndDestinationMatch(t *testing.T) {
	mesh := Mesh{
		Revision: 7,
		Vertices: []MeshVertex{{Position: claygo.Vector2{}}, {Position: claygo.Vector2{X: 1}}, {Position: claygo.Vector2{Y: 1}}},
		Indices:  []int32{0, 1, 2},
	}
	box := claygo.BoundingBox{Width: 100, Height: 50}
	entry := &meshEntry{revision: mesh.Revision, box: box, exact: box, density: 1, sourceVertices: mesh.Vertices, sourceIndices: mesh.Indices}
	if !entry.matches(mesh, box, box, 1) {
		t.Fatal("unchanged immutable mesh missed its cache entry")
	}
	other := mesh
	other.Vertices = slices.Clone(mesh.Vertices)
	if entry.matches(other, box, box, 1) {
		t.Fatal("new geometry allocation reused an old revision cache entry")
	}
	paths := Mesh{Revision: 7, Paths: []MeshPath{{Points: []claygo.Vector2{{}, {X: 1}}, Width: 1}}}
	withPaths := &meshEntry{revision: 7, box: box, exact: box, density: 1, sourcePaths: paths.Paths}
	other = paths
	other.Paths = slices.Clone(paths.Paths)
	// Paths are placed in the exact box, so its moving by a fraction of a
	// pixel rebuilds them; triangles, placed in the rounded box, keep theirs.
	moved := claygo.BoundingBox{X: 0.25, Width: 100, Height: 50}
	if !withPaths.matches(paths, box, box, 1) || withPaths.matches(other, box, box, 1) || withPaths.matches(paths, box, moved, 1) {
		t.Fatal("paths matched their own entry or not, a new allocation or a moved box reused it")
	}
	if !entry.matches(mesh, box, moved, 1) {
		t.Fatal("triangles missed their entry when the exact box moved within its pixels")
	}
	other = mesh
	other.Revision++
	if entry.matches(other, box, box, 1) || entry.matches(mesh, claygo.BoundingBox{Width: 101, Height: 50}, box, 1) || entry.matches(mesh, box, box, 1.5) {
		t.Fatal("changed mesh revision, destination or density reused an old cache entry")
	}
}

// A path's edges fade out over one device pixel at any density, centred on
// the edge. Across a line, its alpha summed over the fades and the core
// between them is its width in pixels: a line thinner than a pixel makes
// up by being fainter. A filled shape's edge fades outward whichever way
// its points run.
func TestMeshPathsFadeOverAPixelAroundTheirEdges(t *testing.T) {
	box := claygo.BoundingBox{Width: 40, Height: 20}
	white := claygo.RGBA(255, 255, 255, 255)
	for _, test := range []struct{ width, density float32 }{{1, 1}, {1, 1.5}, {3, 2}, {0.5, 1}} {
		mesh := Mesh{Paths: []MeshPath{{Points: []claygo.Vector2{{X: 0.5}, {X: 0.5, Y: 1}}, Width: test.width, Color: white}}}
		vertices, indices, err := new(meshEntry).geometry(mesh, box, box, test.density)
		if err != nil || len(indices) == 0 {
			t.Fatalf("line geometry: %d indices, %v", len(indices), err)
		}
		// The first point's vertices run across the vertical line.
		across := slices.Clone(vertices[:4])
		slices.SortFunc(across, func(a, b sdl.Vertex) int { return cmp.Compare(a.Position.X, b.Position.X) })
		covered := float32(0)
		for i := range 3 {
			covered += (across[i+1].Position.X - across[i].Position.X) * (across[i].Color.A + across[i+1].Color.A) / 2
		}
		fade := across[1].Position.X - across[0].Position.X
		if want := test.width * test.density; math.Abs(float64(covered-want)) > 1e-4 || fade != 1 || across[0].Color.A != 0 || across[3].Color.A != 0 {
			t.Errorf("a %g-unit line at density %g covers %g pixels, want %g, fading over %g pixels: %+v", test.width, test.density, covered, want, fade, across)
		}
	}
	square := []claygo.Vector2{{X: 0.25, Y: 0.25}, {X: 0.75, Y: 0.25}, {X: 0.75, Y: 0.75}, {X: 0.25, Y: 0.75}}
	// A closed outline of four sides has two fades on each; a fill, a fade
	// along each and two triangles inside. A last point on the first adds
	// nothing.
	closed := append(slices.Clone(square), square[0])
	for _, path := range []MeshPath{{Points: closed, Width: 1, Color: white, Closed: true}, {Points: closed, Color: white, Fill: true}} {
		if _, indices, _ := new(meshEntry).geometry(Mesh{Paths: []MeshPath{path}}, box, box, 1); len(indices) != map[bool]int{false: 48, true: 30}[path.Fill] {
			t.Errorf("a square path, filled %v, has %d indices", path.Fill, len(indices))
		}
	}
	// A sharp turn's corner reaches no further than the miter limit allows.
	turn := []claygo.Vector2{{X: 0.2, Y: 0.5}, {X: 0.8, Y: 0.5}, {X: 0.4, Y: 0.51}}
	if vertices, _, err := new(meshEntry).geometry(Mesh{Paths: []MeshPath{{Points: turn, Width: 2, Color: white}}}, box, box, 1); err != nil {
		t.Fatal(err)
	} else {
		for _, vertex := range vertices[4:8] {
			if reach := math.Hypot(float64(vertex.Position.X-32), float64(vertex.Position.Y-10)); reach > float64(strokeMiterLimit)*1.5+1e-3 {
				t.Errorf("a sharp turn's corner reaches %g pixels from it", reach)
			}
		}
	}
	// Paths are placed in the exact box, not the one rounded to pixels.
	rounded := claygo.BoundingBox{X: 1, Y: 1, Width: 40, Height: 20}
	if vertices, _, err := new(meshEntry).geometry(Mesh{Paths: []MeshPath{{Points: square, Color: white, Fill: true}}}, rounded, box, 1); err != nil || vertices[0].Position != (sdl.FPoint{X: 10.5, Y: 5.5}) {
		t.Fatalf("a path was placed by the rounded box, or failed: %v", err)
	}
	for _, points := range [][]claygo.Vector2{square, {square[0], square[3], square[2], square[1]}} {
		vertices, _, err := new(meshEntry).geometry(Mesh{Paths: []MeshPath{{Points: points, Color: white, Fill: true}}}, box, box, 1)
		if err != nil {
			t.Fatal(err)
		}
		inner, outer := vertices[0], vertices[1]
		if inner.Position != (sdl.FPoint{X: 10.5, Y: 5.5}) || inner.Color.A != 1 || outer.Position != (sdl.FPoint{X: 9.5, Y: 4.5}) || outer.Color.A != 0 {
			t.Errorf("a filled square's corner at (10, 5) runs from %+v to %+v (%v)", inner, outer, err)
		}
	}
}

func TestDecodeAndBoundRasterIcon(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	source := image.NewNRGBA(image.Rect(0, 0, 256, 128))
	source.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	if err := png.Encode(file, source); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeIcon(path)
	if err != nil {
		t.Fatal(err)
	}
	bounded := scaleIcon(decoded, 128)
	if got := bounded.Bounds().Size(); got.X != 128 || got.Y != 64 {
		t.Fatalf("scaled icon = %v, want 128x64", got)
	}
}

func TestDecodeRejectsUnsafeRasterInputs(t *testing.T) {
	t.Run("file size", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "oversized.png")
		if err := os.WriteFile(path, []byte{0}, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, maxIconFileSize+1); err != nil {
			t.Fatal(err)
		}
		if _, err := decodeIcon(path); err == nil {
			t.Fatal("oversized icon was accepted")
		}
	})
	t.Run("SVG file size", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "oversized.svg")
		if err := os.WriteFile(path, []byte{0}, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, maxIconFileSize+1); err != nil {
			t.Fatal(err)
		}
		if _, err := decodeIcon(path); err == nil {
			t.Fatal("oversized SVG was accepted")
		}
	})
	t.Run("dimensions", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "too-wide.png")
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, image.NewNRGBA(image.Rect(0, 0, maxIconDimension+1, 1))); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := decodeIcon(path); err == nil {
			t.Fatal("oversized dimensions were accepted")
		}
	})
	for name, contents := range map[string][]byte{
		"empty.png":   nil,
		"corrupt.png": []byte("not a raster image"),
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(path, contents, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := decodeIcon(path); err == nil {
				t.Fatalf("%s was accepted", name)
			}
		})
	}
}

func TestDecodeHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := decodeIconContext(ctx, "/does/not/matter.png"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled decode error = %v", err)
	}
}

func TestImageWorkerDecodesOffThreadAndWakesRenderer(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	started := make(chan struct{})
	release := make(chan struct{})
	woken := make(chan struct{}, 1)
	renderer := &Renderer{
		imageJobs: make(chan string, 1), imageResults: make(chan decodedImage, 1),
		imageContext: ctx, cancelImages: cancel,
		decodeImage: func(ctx context.Context, _ string) (image.Image, error) {
			close(started)
			select {
			case <-release:
				return image.NewNRGBA(image.Rect(0, 0, 32, 16)), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}
	renderer.SetWake(func() {
		select {
		case woken <- struct{}{}:
		default:
		}
	})
	renderer.startImageWorkers()
	defer func() {
		cancel()
		renderer.imageWorkers.Wait()
	}()
	renderer.imageJobs <- "slow.svg"
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("decode worker did not start")
	}
	close(release)
	select {
	case result := <-renderer.imageResults:
		if result.err != nil || result.pixels.Bounds().Size() != image.Pt(32, 16) {
			t.Fatalf("decoded result = %#v", result)
		}
	case <-time.After(time.Second):
		t.Fatal("decode worker did not publish")
	}
	select {
	case <-woken:
	case <-time.After(time.Second):
		t.Fatal("decode completion did not wake the renderer")
	}
}

func TestDecodeSVGWhenRsvgConvertIsAvailable(t *testing.T) {
	if _, err := exec.LookPath("rsvg-convert"); err != nil {
		t.Skip("rsvg-convert is not installed")
	}
	path := filepath.Join(t.TempDir(), "icon.svg")
	document := `<svg xmlns="http://www.w3.org/2000/svg" width="32" height="16"><rect width="32" height="16" fill="#f00"/></svg>`
	if err := os.WriteFile(path, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeIcon(path)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() <= 0 || decoded.Bounds().Dy() <= 0 || decoded.Bounds().Dx() > iconTextureSize || decoded.Bounds().Dy() > iconTextureSize {
		t.Fatalf("invalid SVG bounds: %v", decoded.Bounds())
	}
}

func TestInvalidPixelScaleFallsBackToOne(t *testing.T) {
	got := newPixelScale(0, 600, 1600, 1200)
	if got.x != 1 || got.y != 1 || got.density != 1 {
		t.Fatalf("newPixelScale() = %#v, want 1x fallback", got)
	}
}

func TestRenderClipRectRespectsAxesAndPixelScale(t *testing.T) {
	scale := newPixelScale(800, 600, 1600, 1200)
	box := claygo.BoundingBox{X: 10, Y: 20, Width: 100, Height: 50}
	tests := []struct {
		name string
		clip claygo.ClipRenderData
		want sdl.Rect
	}{
		{name: "horizontal", clip: claygo.ClipRenderData{Horizontal: true}, want: sdl.Rect{X: 20, Y: 0, W: 200, H: 1200}},
		{name: "vertical", clip: claygo.ClipRenderData{Vertical: true}, want: sdl.Rect{X: 0, Y: 40, W: 1600, H: 100}},
		{name: "both", clip: claygo.ClipRenderData{Horizontal: true, Vertical: true}, want: sdl.Rect{X: 20, Y: 40, W: 200, H: 100}},
		{name: "inherited", want: sdl.Rect{X: 20, Y: 40, W: 200, H: 100}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			command := claygo.RenderCommand{BoundingBox: box}
			command.RenderData.Clip = test.clip
			if got := renderClipRect(command, scale, 1600, 1200); got != test.want {
				t.Fatalf("renderClipRect() = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestIntersectRectsHandlesNestedAndDisjointClips(t *testing.T) {
	if got, want := intersectRects(
		(sdl.Rect{X: 10, Y: 20, W: 100, H: 80}),
		(sdl.Rect{X: 50, Y: 0, W: 100, H: 60}),
	), (sdl.Rect{X: 50, Y: 20, W: 60, H: 40}); got != want {
		t.Fatalf("nested intersection = %#v, want %#v", got, want)
	}
	if got := intersectRects(
		(sdl.Rect{X: 0, Y: 0, W: 10, H: 10}),
		(sdl.Rect{X: 20, Y: 20, W: 5, H: 5}),
	); got.W != 0 || got.H != 0 {
		t.Fatalf("disjoint intersection = %#v, want empty", got)
	}
}

func TestRasterizeBorderProducesInsetRoundedRing(t *testing.T) {
	style := borderStyle{
		width: 24, height: 20,
		topLeft: 8, topRight: 8, bottomLeft: 8, bottomRight: 8,
		left: 1, right: 1, top: 1, bottom: 1,
		r: 130, g: 163, b: 235, a: 255,
	}
	pixels := new(Renderer).rasterizeBorder(style)
	alphaAt := func(x, y int) uint8 { return pixels[(y*style.width+x)*4+3] }
	if got := alphaAt(0, 0); got != 0 {
		t.Fatalf("outer corner alpha = %d, want transparent", got)
	}
	if got := alphaAt(style.width/2, 0); got != 255 {
		t.Fatalf("top edge alpha = %d, want opaque", got)
	}
	if got := alphaAt(style.width/2, style.height/2); got != 0 {
		t.Fatalf("border interior alpha = %d, want transparent", got)
	}
	if offset := (style.width / 2) * 4; pixels[offset] != style.r || pixels[offset+1] != style.g || pixels[offset+2] != style.b {
		t.Fatalf("top edge color = %v, want (%d,%d,%d)", pixels[offset:offset+3], style.r, style.g, style.b)
	}
}

func TestRasterizeBorderHonorsPerSideWidths(t *testing.T) {
	style := borderStyle{
		width: 10, height: 10,
		left: 2, right: 3, top: 1, bottom: 4,
		r: 10, g: 20, b: 30, a: 200,
	}
	pixels := new(Renderer).rasterizeBorder(style)
	alphaAt := func(x, y int) uint8 { return pixels[(y*style.width+x)*4+3] }
	for _, point := range [][2]int{{0, 5}, {1, 5}, {7, 5}, {8, 5}, {9, 5}, {5, 0}, {5, 6}, {5, 7}, {5, 8}, {5, 9}} {
		if got := alphaAt(point[0], point[1]); got != style.a {
			t.Errorf("border alpha at %v = %d, want %d", point, got, style.a)
		}
	}
	for _, point := range [][2]int{{2, 1}, {6, 5}, {5, 5}} {
		if got := alphaAt(point[0], point[1]); got != 0 {
			t.Errorf("interior alpha at %v = %d, want transparent", point, got)
		}
	}
}

func TestBorderInteriorSkipsOnlyUncoveredPixels(t *testing.T) {
	for _, style := range []borderStyle{
		{width: 1010, height: 885, topLeft: 21.6, topRight: 21.6, bottomLeft: 21.6, bottomRight: 21.6, left: 1.8, right: 1.8, top: 1.8, bottom: 1.8},
		{width: 966, height: 65, topLeft: 14, topRight: 14, bottom: 1.8},
		{width: 120, height: 90, topLeft: 30, topRight: 4, bottomLeft: 0, bottomRight: 45, left: 3, right: 7.5, top: 0, bottom: 12},
		{width: 40, height: 40, topLeft: 20, topRight: 20, bottomLeft: 20, bottomRight: 20, left: 2, right: 2, top: 2, bottom: 2},
		{width: 9, height: 7, topLeft: 3, left: 1, right: 1, top: 1, bottom: 1},
		{width: 30, height: 12, left: 20, right: 20, top: 2, bottom: 2},
	} {
		shape := newBorderShape(style)
		skipped := 0
		for y := range style.height {
			from, to := shape.interior(y)
			if from < 0 || from > to || to > style.width {
				t.Fatalf("%dx%d row %d interior = [%d, %d)", style.width, style.height, y, from, to)
			}
			skipped += to - from
			for x := from; x < to; x++ {
				if coverage := shape.coverage(x, y); coverage != 0 {
					t.Fatalf("%dx%d skips pixel %d,%d with coverage %g", style.width, style.height, x, y, coverage)
				}
			}
		}
		// The launcher's panel border is the case this exists for.
		if style.width == 1010 && skipped < style.width*style.height*9/10 {
			t.Fatalf("%dx%d border skips %d of %d pixels", style.width, style.height, skipped, style.width*style.height)
		}
	}
}

func TestNormalizeRadiiKeepsCornersInsideBox(t *testing.T) {
	got := normalizeRadii(20, 10, [4]float32{12, 12, 12, 12})
	want := [4]float32{5, 5, 5, 5}
	if got != want {
		t.Fatalf("normalizeRadii() = %v, want %v", got, want)
	}
}

func TestMaskSurfaceStripsClearsOnlyRoundedCorners(t *testing.T) {
	const width, height, stripHeight = 20, 16, 4
	pixels := make([]byte, width*stripHeight*2*4)
	for index := range pixels {
		pixels[index] = 200
	}
	maskSurfaceStrips(pixels, width, height, stripHeight, 4)
	pixel := func(strip, x, y int) []byte {
		offset := ((strip*stripHeight+y)*width + x) * 4
		return pixels[offset : offset+4]
	}
	for _, point := range [][3]int{{0, 0, 0}, {0, width - 1, 0}, {1, 0, stripHeight - 1}, {1, width - 1, stripHeight - 1}} {
		if got := pixel(point[0], point[1], point[2]); got[3] != 0 {
			t.Errorf("corner pixel %v = %v, want transparent", point, got)
		}
	}
	for _, point := range [][3]int{{0, width / 2, 0}, {0, width / 2, stripHeight - 1}, {1, width / 2, 0}, {1, width / 2, stripHeight - 1}} {
		if got := pixel(point[0], point[1], point[2]); got[0] != 200 || got[1] != 200 || got[2] != 200 || got[3] != 200 {
			t.Errorf("interior pixel %v = %v, want unchanged", point, got)
		}
	}
}

func TestBuildSurfaceMaskAlphaErasesOnlyRoundedCorners(t *testing.T) {
	const width, height, stripHeight = 20, 16, 4
	pixels := make([]byte, width*stripHeight*2*4)
	buildSurfaceMaskAlpha(pixels, width, height, stripHeight, 4)
	alpha := func(strip, x, y int) uint8 {
		return pixels[((strip*stripHeight+y)*width+x)*4+3]
	}
	if got := alpha(0, 0, 0); got == 0 {
		t.Fatal("top-left mask corner does not erase")
	}
	if got := alpha(0, width/2, 0); got != 0 {
		t.Fatalf("top edge mask alpha = %d, want 0", got)
	}
	if top, bottom := alpha(0, 0, 0), alpha(1, 0, stripHeight-1); top != bottom {
		t.Fatalf("mask corners are not vertically symmetric: top=%d bottom=%d", top, bottom)
	}
}

func TestClampToOutputKeepsReadsInsideTheSurface(t *testing.T) {
	tests := []struct {
		name string
		rect sdl.Rect
		want sdl.Rect
	}{
		{"inside", sdl.Rect{X: 2, Y: 4, W: 10, H: 6}, sdl.Rect{X: 2, Y: 4, W: 10, H: 6}},
		{"past the bottom", sdl.Rect{X: 0, Y: 90, W: 100, H: 20}, sdl.Rect{X: 0, Y: 90, W: 100, H: 10}},
		{"past the right", sdl.Rect{X: 95, Y: 0, W: 20, H: 5}, sdl.Rect{X: 95, Y: 0, W: 5, H: 5}},
		{"negative origin", sdl.Rect{X: -4, Y: -6, W: 20, H: 20}, sdl.Rect{X: 0, Y: 0, W: 16, H: 14}},
	}
	for _, test := range tests {
		if got := clampToOutput(test.rect, 100, 100); got != test.want {
			t.Errorf("%s: clampToOutput = %#v, want %#v", test.name, got, test.want)
		}
	}
}

func TestSameFrameTextIDCollisionRendersThroughTransient(t *testing.T) {
	sdltest.LoadSDL(t)
	if err := sdl.Init(0); err != nil {
		t.Fatalf("initialize SDL3: %v", err)
	}
	sdltest.LoadTTF(t)
	t.Cleanup(func() {
		ttf.Quit()
		_ = ttf.CloseLibrary()
		sdl.Quit()
		_ = sdl.CloseLibrary()
		goruntime.UnlockOSThread()
	})
	if err := ttf.Init(); err != nil {
		t.Fatalf("initialize SDL3_ttf: %v", err)
	}
	t.Setenv("CLAYGO_UI_FONT", "/usr/share/fonts/liberation/LiberationSans-Regular.ttf")

	const width, height = 240, 120
	surface, err := sdl.CreateSurface(width, height, sdl.PIXELFORMAT_RGBA32)
	if err != nil {
		t.Fatalf("create surface: %v", err)
	}
	defer surface.Destroy()
	sdlRenderer, err := surface.CreateSoftwareRenderer()
	if err != nil {
		t.Fatalf("create software renderer: %v", err)
	}
	defer sdlRenderer.Destroy()
	renderer, err := New(sdlRenderer, Options{Transparent: true})
	if err != nil {
		t.Fatalf("create renderer: %v", err)
	}
	defer renderer.Close()
	renderer.Configure(width, height, width, height)

	textCommand := func(value string, y float32) claygo.RenderCommand {
		return claygo.RenderCommand{
			CommandType: claygo.RenderCommandTypeText,
			ID:          7,
			BoundingBox: claygo.BoundingBox{X: 10, Y: y, Width: 220, Height: 40},
			RenderData: claygo.RenderData{Text: claygo.TextRenderData{
				StringContents: claygo.StringSlice{Text: value},
				TextColor:      claygo.RGBA(255, 255, 255, 255),
				FontID:         0, FontSize: 16,
			}},
		}
	}
	frame := claygo.RenderCommandArray{Commands: []claygo.RenderCommand{
		textCommand("first text", 10),
		textCommand("second text", 60),
	}}
	if err := renderer.Render(frame); err != nil {
		t.Fatalf("render collision frame: %v", err)
	}
	if entry := renderer.texts[7]; entry == nil || entry.value != "first text" {
		t.Fatalf("cached entry for the shared ID = %+v, want the first command's text retained", entry)
	}
	if got := len(renderer.transientTexts); got != 1 {
		t.Fatalf("transient texts alive after the collision frame = %d, want 1 until the next frame", got)
	}
	opaque := func(top, bottom int) (int, int) {
		pixels := surface.Pixels()
		topCount, bottomCount := 0, 0
		for y := range height {
			for x := range width {
				if pixels[y*int(surface.Pitch)+x*4+3] == 0 {
					continue
				}
				if y < 55 {
					topCount++
				} else {
					bottomCount++
				}
			}
		}
		return topCount, bottomCount
	}
	topCount, bottomCount := opaque(0, 0)
	if topCount == 0 || bottomCount == 0 {
		t.Fatalf("collision frame drew %d top and %d bottom pixels, want both texts visible", topCount, bottomCount)
	}
	if err := renderer.Render(claygo.RenderCommandArray{}); err != nil {
		t.Fatalf("render follow-up frame: %v", err)
	}
	if got := len(renderer.transientTexts); got != 0 {
		t.Fatalf("transient texts alive after the following frame = %d, want 0", got)
	}
}

func TestFallbackFontPathsKeepExistingFilesInOrder(t *testing.T) {
	directory := t.TempDir()
	first := filepath.Join(directory, "first.ttf")
	second := filepath.Join(directory, "second.ttf")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("font"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	missing := filepath.Join(directory, "missing.ttf")

	got := fallbackFontPaths("", missing, second, first, second)
	if want := []string{second, first}; !slices.Equal(got, want) {
		t.Fatalf("probed paths = %v, want %v", got, want)
	}
	got = fallbackFontPaths(first+":"+missing+":"+second, second)
	if want := []string{first, second}; !slices.Equal(got, want) {
		t.Fatalf("override paths = %v, want %v", got, want)
	}
	if got := fallbackFontPaths(missing, first); got != nil {
		t.Fatalf("override naming only a missing file = %v, want none", got)
	}
}

func TestBorderKitAssemblesTheFullRing(t *testing.T) {
	styles := []struct {
		style               borderStyle
		columns, rows       int
		kitWidth, kitHeight int
	}{
		{
			style:    borderStyle{width: 24, height: 20, topLeft: 8, topRight: 8, bottomLeft: 8, bottomRight: 8, left: 1, right: 1, top: 1, bottom: 1, r: 130, g: 163, b: 235, a: 255},
			kitWidth: 19, kitHeight: 19,
		},
		{
			// A pill keeps every row because its height cannot hold a run.
			style: borderStyle{width: 271, height: 45, topLeft: 22.5, topRight: 22.5, bottomLeft: 22.5, bottomRight: 22.5, left: 1.5, right: 1.5, top: 1.5, bottom: 1.5, r: 20, g: 30, b: 40, a: 200},
			rows:  45, kitWidth: 49, kitHeight: 45,
		},
		{
			// A radius the width cannot hold is fitted to 20, and the width kept.
			style:   borderStyle{width: 40, height: 80, topLeft: 30, topRight: 30, bottomLeft: 30, bottomRight: 30, left: 2, right: 2, top: 2, bottom: 2, r: 1, g: 2, b: 3, a: 255},
			columns: 40, kitWidth: 40, kitHeight: 43,
		},
		{
			// Width past the radius squares the inner corners.
			style:    borderStyle{width: 9, height: 11, topLeft: 1, topRight: 1, bottomLeft: 1, bottomRight: 1, left: 3, right: 3, top: 3, bottom: 3, r: 9, g: 8, b: 7, a: 90},
			kitWidth: 9, kitHeight: 9,
		},
	}
	for _, test := range styles {
		style := test.style
		key, corner, ok := uniformBorder(style)
		if !ok {
			t.Fatalf("uniformBorder(%+v) refused a uniform style", style)
		}
		if key.columns != test.columns || key.rows != test.rows {
			t.Fatalf("uniformBorder(%+v) kept columns %d rows %d, want %d and %d", style, key.columns, key.rows, test.columns, test.rows)
		}
		kitStyle := borderKitStyle(key, corner)
		if kitStyle.width != test.kitWidth || kitStyle.height != test.kitHeight {
			t.Fatalf("kit for %+v is %dx%d, want %dx%d", style, kitStyle.width, kitStyle.height, test.kitWidth, test.kitHeight)
		}
		kit := new(Renderer).rasterizeBorder(kitStyle)
		got := make([]byte, style.width*style.height*4)
		box := claygo.BoundingBox{Width: float32(style.width), Height: float32(style.height)}
		pieces, count := borderKitPieces(box, key, corner)
		for _, piece := range pieces[:count] {
			// A run repeats its middle texel; corner squares and whole axes are copied.
			for y := range int(piece.destination.H) {
				for x := range int(piece.destination.W) {
					sourceX := int(piece.source.X) + min(x, int(piece.source.W)-1)
					sourceY := int(piece.source.Y) + min(y, int(piece.source.H)-1)
					destination := ((int(piece.destination.Y)+y)*style.width + int(piece.destination.X) + x) * 4
					source := (sourceY*kitStyle.width + sourceX) * 4
					copy(got[destination:destination+4], kit[source:source+4])
				}
			}
		}
		if want := new(Renderer).rasterizeBorder(style); !bytes.Equal(got, want) {
			for index := range len(got) / 4 {
				if !bytes.Equal(got[index*4:index*4+4], want[index*4:index*4+4]) {
					t.Fatalf("kit for %+v differs at (%d, %d): got %v, want %v", style, index%style.width, index/style.width, got[index*4:index*4+4], want[index*4:index*4+4])
				}
			}
		}
	}
}

func TestUniformBorderNeedsEqualSidesAndRoom(t *testing.T) {
	uniform := borderStyle{width: 30, height: 30, topLeft: 6, topRight: 6, bottomLeft: 6, bottomRight: 6, left: 1, right: 1, top: 1, bottom: 1, a: 255}
	if key, corner, ok := uniformBorder(uniform); !ok || corner != 6 || key.columns != 0 || key.rows != 0 {
		t.Fatalf("uniformBorder(uniform) = %+v corner %d ok %v; want corner 6 stretching on both axes", key, corner, ok)
	}
	unequalCorners := uniform
	unequalCorners.bottomRight = 2
	if _, _, ok := uniformBorder(unequalCorners); ok {
		t.Fatal("unequal corners were treated as uniform")
	}
	unequalSides := uniform
	unequalSides.top = 2
	if _, _, ok := uniformBorder(unequalSides); ok {
		t.Fatal("unequal sides were treated as uniform")
	}
	small := uniform
	small.width, small.height = 14, 14
	if _, _, ok := uniformBorder(small); ok {
		t.Fatal("a box without room for a straight run on either axis was treated as uniform")
	}
	pill := uniform
	pill.width, pill.height = 60, 14
	if key, _, ok := uniformBorder(pill); !ok || key.columns != 0 || key.rows != 14 {
		t.Fatalf("uniformBorder(pill) = %+v ok %v, want every row kept and the width stretched", key, ok)
	}
	// A radius the box cannot hold is fitted first, then measured.
	fitted := uniform
	fitted.topLeft, fitted.topRight, fitted.bottomLeft, fitted.bottomRight = 40, 40, 40, 40
	fitted.width, fitted.height = 60, 40
	if key, corner, ok := uniformBorder(fitted); !ok || key.radius != 20 || corner != 20 || key.rows != 40 {
		t.Fatalf("uniformBorder(fitted) = %+v corner %d ok %v, want radius 20 corner 20 with every row kept", key, corner, ok)
	}
}

// A border kit piece that crosses the scissor is trimmed before SDL scales
// it: a stretched edge keeps its one-texel source, so the straight run and
// not the corner arc is what a partly visible card shows; a corner is
// cropped one to one; a piece outside the scissor is dropped.
func TestClipBorderPieceTrimsStretchedEdgesWithoutRescalingTheirSource(t *testing.T) {
	clip := sdl.Rect{X: 0, Y: 0, W: 400, H: 300}
	edge := borderKitPiece{
		source:      sdl.FRect{X: 0, Y: 13, W: 12, H: 1},
		destination: sdl.FRect{X: 230, Y: 200, W: 12, H: 180},
	}
	trimmed, visible := clipBorderPiece(edge, clip)
	if !visible || trimmed.source != edge.source {
		t.Fatalf("stretched edge source changed: %+v visible=%v", trimmed, visible)
	}
	if trimmed.destination != (sdl.FRect{X: 230, Y: 200, W: 12, H: 100}) {
		t.Fatalf("stretched edge destination = %+v, want it cut at the clip", trimmed.destination)
	}
	corner := borderKitPiece{
		source:      sdl.FRect{X: 15, Y: 15, W: 12, H: 12},
		destination: sdl.FRect{X: 394, Y: 294, W: 12, H: 12},
	}
	trimmed, visible = clipBorderPiece(corner, clip)
	if !visible || trimmed.destination != (sdl.FRect{X: 394, Y: 294, W: 6, H: 6}) || trimmed.source != (sdl.FRect{X: 15, Y: 15, W: 6, H: 6}) {
		t.Fatalf("corner trimmed to %+v visible=%v, want both rectangles cropped alike", trimmed, visible)
	}
	outside := borderKitPiece{
		source:      sdl.FRect{X: 0, Y: 13, W: 12, H: 1},
		destination: sdl.FRect{X: 230, Y: 320, W: 12, H: 180},
	}
	if _, visible = clipBorderPiece(outside, clip); visible {
		t.Fatal("a piece below the clip was kept")
	}
}

func TestCirclePixelsMatchRadialCoverage(t *testing.T) {
	var r Renderer
	for _, diameter := range []int{1, 5, 24, 53, 9} {
		size := diameter * shapeScale
		radius := float64(size) / 2
		for _, alpha := range []uint8{255, 117, 0} {
			pixels := r.circlePixels(cornerKey{diameter: diameter, r: 12, g: 34, b: 56, a: alpha})
			for y := range size {
				for x := range size {
					distance := math.Hypot(float64(x)+.5-radius, float64(y)+.5-radius)
					coverage := max(0, min(1, .5-(distance-radius)))
					want := [4]byte{12, 34, 56, uint8(math.Round(float64(alpha) * coverage))}
					if got := [4]byte(pixels[(y*size+x)*4:]); got != want {
						t.Fatalf("diameter %d at (%d,%d) = %v, want %v", diameter, x, y, got, want)
					}
				}
			}
		}
	}
}

func TestShapeBufferReuse(t *testing.T) {
	var r Renderer
	circle := r.circlePixels(cornerKey{diameter: 20, r: 255, a: 255})
	style := borderStyle{
		width: 45, height: 36, topLeft: 9, bottomRight: 7,
		left: 2, top: 1, right: 3, bottom: 1, g: 128, a: 177,
	}
	border := r.rasterizeBorder(style)
	if &circle[0] != &border[0] || !bytes.Equal(border, new(Renderer).rasterizeBorder(style)) {
		t.Fatal("border did not reuse the circle buffer cleanly")
	}
	if large := r.shapeBuffer(maxShapeBytes + 1); len(large) != maxShapeBytes+1 || &r.shapePixels[0] != &circle[0] {
		t.Fatal("an oversized texture displaced the reusable buffer")
	}
}

func BenchmarkShapeRasterization(b *testing.B) {
	var r Renderer
	circle := cornerKey{diameter: 40, r: 210, b: 120, a: 194}
	border := borderStyle{width: 86, height: 40, topLeft: 8, topRight: 8, bottomLeft: 8, bottomRight: 8, left: 1, right: 1, top: 1, bottom: 1, a: 255}
	r.circlePixels(circle)
	b.ReportAllocs()
	for b.Loop() {
		r.circlePixels(circle)
		r.rasterizeBorder(border)
	}
}
