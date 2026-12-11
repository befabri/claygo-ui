package renderer

import (
	"bytes"
	"image"
	"runtime"
	"strings"
	"testing"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/assets"
	"github.com/befabri/claygo-ui/internal/sdltest"
)

func opacityStart(opacity float32) claygo.RenderCommand {
	return claygo.RenderCommand{CommandType: claygo.RenderCommandTypeOpacityStart, RenderData: claygo.RenderData{Opacity: claygo.OpacityRenderData{Opacity: opacity}}}
}

func opacityEnd(opacity float32) claygo.RenderCommand {
	return claygo.RenderCommand{CommandType: claygo.RenderCommandTypeOpacityEnd, RenderData: claygo.RenderData{Opacity: claygo.OpacityRenderData{Opacity: opacity}}}
}

func scissorCommand(box claygo.BoundingBox) claygo.RenderCommand {
	return claygo.RenderCommand{CommandType: claygo.RenderCommandTypeScissorStart, BoundingBox: box}
}

var scissorEnd = claygo.RenderCommand{CommandType: claygo.RenderCommandTypeScissorEnd}

// blank draws nothing. Beside another command in a group it makes the group
// draw into a layer, where one command alone would be drawn directly.
var blank = fillCommand(claygo.BoundingBox{}, claygo.Color{})

// premultipliedOver is source-over in 8-bit premultiplied color.
func premultipliedOver(source claygo.Color, alpha float64, below [4]uint8) [4]uint8 {
	a := float64(source.A) / 255 * alpha
	var out [4]uint8
	for i, channel := range [3]float32{source.R, source.G, source.B} {
		out[i] = uint8(float64(channel)*a + float64(below[i])*(1-a) + 0.5)
	}
	out[3] = uint8(255*a + float64(below[3])*(1-a) + 0.5)
	return out
}

func TestOpacityLayers(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sdltest.LoadSDL(t)
	defer sdl.CloseLibrary()
	if err := sdl.Init(0); err != nil {
		t.Fatal(err)
	}
	defer sdl.Quit()
	const width, height = 80, 60
	const width0, height0 = width, height
	full := claygo.BoundingBox{Width: width, Height: height}
	left := claygo.BoundingBox{Width: 50, Height: height}
	right := claygo.BoundingBox{X: 30, Width: 50, Height: height}
	red, blue := claygo.RGBA(255, 0, 0, 255), claygo.RGBA(0, 0, 255, 255)

	t.Run("a group composites like one translucent draw", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		backgrounds := []claygo.Color{{}, claygo.RGBA(240, 200, 40, 255), claygo.RGBA(20, 160, 90, 120)}
		for _, background := range backgrounds {
			for _, opacity := range []float32{0.1, 0.5, 0.73} {
				for _, source := range []claygo.Color{red, claygo.RGBA(30, 120, 250, 90)} {
					for _, group := range [][]claygo.RenderCommand{
						{fillCommand(left, source)},
						{fillCommand(left, source), blank},
					} {
						commands := append([]claygo.RenderCommand{fillCommand(full, background), opacityStart(opacity)}, group...)
						target.render(t, append(commands, opacityEnd(opacity))...)
						below := premultipliedOver(background, 1, [4]uint8{})
						want := premultipliedOver(source, float64(opacity), below)
						if got := target.pixel(10, 10); !closeTo(got, want, 2) {
							t.Fatalf("background %v, %v at %v in %d commands: pixel %v, want %v", background, source, opacity, len(group), got, want)
						}
						if got := target.pixel(70, 10); !closeTo(got, below, 1) {
							t.Fatalf("background %v: outside the group %v, want %v", background, got, below)
						}
					}
				}
			}
		}
	})

	t.Run("overlapping children keep the group's alpha", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		target.render(t, opacityStart(0.5), fillCommand(left, red), fillCommand(right, blue), opacityEnd(0.5))
		for _, check := range []struct {
			x    int
			want [4]uint8
		}{{10, [4]uint8{128, 0, 0, 128}}, {40, [4]uint8{0, 0, 128, 128}}, {70, [4]uint8{0, 0, 128, 128}}} {
			if got := target.pixel(check.x, 30); !closeTo(got, check.want, 1) {
				t.Fatalf("pixel at x=%d is %v, want %v", check.x, got, check.want)
			}
		}
	})

	t.Run("nested groups multiply", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		target.render(t,
			opacityStart(0.5), fillCommand(left, red),
			opacityStart(0.5), fillCommand(right, blue), blank, opacityEnd(0.5),
			opacityEnd(0.5),
		)
		inner := premultipliedOver(blue, 0.25, [4]uint8{})
		if got := target.pixel(70, 30); !closeTo(got, inner, 2) {
			t.Fatalf("inner group alone %v, want %v", got, inner)
		}
		var both [4]uint8
		for i, channel := range premultipliedOver(blue, 0.5, premultipliedOver(red, 1, [4]uint8{})) {
			both[i] = uint8((int(channel) + 1) / 2)
		}
		if got := target.pixel(40, 30); !closeTo(got, both, 2) {
			t.Fatalf("inner group over the outer's content %v, want %v", got, both)
		}
	})

	t.Run("scissors clip the layer's content and restore after it", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		clip := claygo.BoundingBox{X: 10, Y: 10, Width: 30, Height: 20}
		target.render(t,
			// The scissor opens just before the group, so the window's own
			// clip is stale when the group starts and when it ends.
			scissorCommand(clip),
			opacityStart(0.5), fillCommand(full, red),
			scissorCommand(claygo.BoundingBox{X: 20, Y: 15, Width: 40, Height: 40}), fillCommand(full, blue), scissorEnd,
			opacityEnd(0.5),
			scissorEnd,
			fillCommand(claygo.BoundingBox{Y: 50, Width: width, Height: 10}, blue),
		)
		halfRed, halfBlue := [4]uint8{128, 0, 0, 128}, [4]uint8{0, 0, 128, 128}
		for _, check := range []struct {
			x, y int
			want [4]uint8
		}{
			{12, 12, halfRed}, {25, 25, halfBlue}, {5, 5, [4]uint8{}}, {45, 25, [4]uint8{}}, {25, 35, [4]uint8{}}, {70, 55, [4]uint8{0, 0, 255, 255}},
		} {
			if got := target.pixel(check.x, check.y); !closeTo(got, check.want, 1) {
				t.Fatalf("pixel (%d, %d) is %v, want %v", check.x, check.y, got, check.want)
			}
		}
	})

	t.Run("a reused layer starts clear", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		transparent := claygo.Color{}
		target.render(t,
			opacityStart(0.5), fillCommand(left, red), blank, opacityEnd(0.5),
			// A sibling at the same depth that draws nothing visible over
			// the first one's pixels must not composite them again.
			opacityStart(0.5), fillCommand(full, transparent), blank, opacityEnd(0.5),
		)
		if got := target.pixel(10, 30); !closeTo(got, [4]uint8{128, 0, 0, 128}, 1) {
			t.Fatalf("sibling groups drew %v, want red at half opacity once", got)
		}
		target.render(t, opacityStart(0.5), fillCommand(full, transparent), blank, opacityEnd(0.5))
		if got := target.pixel(10, 30); got != [4]uint8{} {
			t.Fatalf("the next frame's group brought back %v", got)
		}
	})

	t.Run("overlay pairs inside a group change nothing", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		overlay := func(kind claygo.RenderCommandType) claygo.RenderCommand {
			return claygo.RenderCommand{CommandType: kind, BoundingBox: full, RenderData: claygo.RenderData{OverlayColor: claygo.OverlayColorRenderData{Color: blue}}}
		}
		target.render(t,
			overlay(claygo.RenderCommandTypeOverlayColorStart), opacityStart(0.5),
			overlay(claygo.RenderCommandTypeOverlayColorStart), fillCommand(left, red), overlay(claygo.RenderCommandTypeOverlayColorEnd),
			opacityEnd(0.5), overlay(claygo.RenderCommandTypeOverlayColorEnd),
		)
		if got := target.pixel(10, 30); !closeTo(got, [4]uint8{128, 0, 0, 128}, 1) {
			t.Fatalf("group with overlays drew %v, want red at half opacity", got)
		}
		if got := target.pixel(70, 30); got != [4]uint8{} {
			t.Fatalf("the group drew %v outside its content", got)
		}
	})

	t.Run("a truncated list composites the groups left open", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		target.render(t, opacityStart(0.5), fillCommand(left, red), opacityStart(0.5), fillCommand(right, blue))
		if got, want := target.pixel(70, 30), premultipliedOver(blue, 0.25, [4]uint8{}); !closeTo(got, want, 2) {
			t.Fatalf("truncated inner group %v, want %v", got, want)
		}
		if got := target.pixel(10, 30); !closeTo(got, [4]uint8{128, 0, 0, 128}, 1) {
			t.Fatalf("truncated outer group %v", got)
		}
		if target.renderer.sdl.RenderTarget() != nil {
			t.Fatal("a truncated list left a layer bound")
		}
	})

	t.Run("an unmatched end is ignored", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		target.render(t, opacityEnd(0.5), fillCommand(left, red), opacityStart(0.5), fillCommand(right, blue), opacityEnd(0.5), opacityEnd(0.5))
		if got := target.pixel(10, 30); got != [4]uint8{255, 0, 0, 255} {
			t.Fatalf("content after a stray end %v, want opaque red", got)
		}
		if got := target.pixel(70, 30); !closeTo(got, [4]uint8{0, 0, 128, 128}, 1) {
			t.Fatalf("group after a stray end %v", got)
		}
	})

	t.Run("a failed frame leaves no layer bound", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		malformed := claygo.RenderCommandArray{Commands: []claygo.RenderCommand{opacityStart(0.5), fillCommand(left, red), scissorEnd}}
		if err := target.renderer.Render(malformed); err == nil {
			t.Fatal("an unbalanced scissor end inside a group succeeded")
		}
		if target.renderer.sdl.RenderTarget() != nil || len(target.renderer.layers) != 0 {
			t.Fatal("the failed frame left a layer open")
		}
		target.render(t, fillCommand(full, blue))
		if got := target.pixel(10, 30); got != [4]uint8{0, 0, 255, 255} {
			t.Fatalf("the next frame drew %v, want opaque blue", got)
		}
	})

	t.Run("groups draw directly, faded, when layers cannot be made", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		var diagnostics bytes.Buffer
		target.renderer.diagnostics = &diagnostics
		// No allocator can make a target this size; the commands still draw
		// at the surface's scale.
		target.renderer.pixelWidth, target.renderer.pixelHeight = 1<<30, 1<<30
		for range 2 {
			target.render(t,
				opacityStart(0.5), fillCommand(left, red),
				opacityStart(0.5), fillCommand(claygo.BoundingBox{X: 60, Width: 20, Height: 20}, blue), opacityEnd(0.5),
				opacityEnd(0.5),
				fillCommand(claygo.BoundingBox{X: 60, Y: 40, Width: 20, Height: 20}, blue),
			)
			if got := target.pixel(10, 30); !closeTo(got, [4]uint8{128, 0, 0, 128}, 1) {
				t.Fatalf("direct group drew %v, want red at half alpha", got)
			}
			if got := target.pixel(70, 10); !closeTo(got, [4]uint8{0, 0, 64, 64}, 1) {
				t.Fatalf("nested direct group drew %v, want blue at a quarter alpha", got)
			}
			if got := target.pixel(70, 50); got != [4]uint8{0, 0, 255, 255} {
				t.Fatalf("after the groups %v, want opaque blue", got)
			}
		}
		if got := strings.Count(diagnostics.String(), "opacity=direct"); got != 1 {
			t.Fatalf("diagnostics %q, want one opacity warning", diagnostics.String())
		}
		target.renderer.Configure(width, height, width, height)
		target.render(t, opacityStart(0.5), fillCommand(left, red), blank, opacityEnd(0.5))
		if got := target.pixel(10, 30); !closeTo(got, [4]uint8{128, 0, 0, 128}, 1) {
			t.Fatalf("after a size change the group drew %v, want a layer at half opacity", got)
		}
		if len(target.renderer.layerPool) == 0 || target.renderer.layerPool[0].texture == nil {
			t.Fatal("after a size change the group drew without a layer")
		}
	})

	t.Run("targets are pooled by depth and freed", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		r := target.renderer
		nested := []claygo.RenderCommand{
			opacityStart(0.5), opacityStart(0.5), fillCommand(left, red), blank, opacityEnd(0.5), opacityEnd(0.5),
			opacityStart(0.5), fillCommand(right, blue), blank, opacityEnd(0.5),
		}
		target.render(t, nested...)
		if len(r.layerPool) != 2 || r.layerPool[0].texture == nil || r.layerPool[1].texture == nil {
			t.Fatalf("pool after two depths: %+v", r.layerPool)
		}
		first := r.layerPool[0].texture
		if first.W != layerHeadroom || first.H != layerHeadroom {
			t.Fatalf("layer is %dx%d, want the output's rounded up to %d", first.W, first.H, layerHeadroom)
		}
		target.render(t, nested...)
		if r.layerPool[0].texture != first {
			t.Fatal("a steady frame replaced its layer")
		}
		// A resize within the headroom keeps the layer.
		r.Configure(width+100, height+100, width+100, height+100)
		target.render(t, nested...)
		if r.layerPool[0].texture != first {
			t.Fatal("a resize within the headroom replaced the layer")
		}
		r.Configure(layerHeadroom+1, height, layerHeadroom+1, height)
		target.render(t, nested...)
		// SDL may give the new texture the freed one's address.
		if layer := r.layerPool[0].texture; layer.W != 2*layerHeadroom || layer.H != layerHeadroom {
			t.Fatalf("a resize past the headroom gave a %dx%d layer", layer.W, layer.H)
		}
		r.Configure(width, height, width, height)
		// Frames that draw no group free the layers after layerKeep.
		target.now = target.now.Add(layerKeep / 2)
		target.render(t)
		if r.layerPool[0].texture == nil {
			t.Fatal("a layer was freed before layerKeep")
		}
		target.now = target.now.Add(layerKeep / 2)
		target.render(t)
		if r.layerPool[0].texture != nil || r.layerPool[1].texture != nil {
			t.Fatal("unused layers outlived layerKeep")
		}
	})

	t.Run("an idle renderer frees layers when told the time has come", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		r := target.renderer
		if due := r.TrimLayers(); due != 0 {
			t.Fatalf("no layers, yet due in %v", due)
		}
		target.render(t, opacityStart(0.5), fillCommand(left, red), blank, opacityEnd(0.5))
		target.now = target.now.Add(layerKeep / 4)
		if due := r.TrimLayers(); due != layerKeep*3/4 || r.layerPool[0].texture == nil {
			t.Fatalf("due in %v with layer %v, want %v and the layer kept", due, r.layerPool[0].texture, layerKeep*3/4)
		}
		target.now = target.now.Add(layerKeep)
		if due := r.TrimLayers(); due != 0 || r.layerPool[0].texture != nil {
			t.Fatalf("due in %v with layer %v, want it freed", due, r.layerPool[0].texture)
		}
	})

	t.Run("sibling groups under different scissors leave no ghost", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		target.render(t,
			scissorCommand(claygo.BoundingBox{Width: 40, Height: height}),
			opacityStart(0.5), fillCommand(full, red), blank, opacityEnd(0.5),
			scissorEnd,
			scissorCommand(claygo.BoundingBox{X: 40, Width: 40, Height: height}),
			opacityStart(0.5), fillCommand(claygo.BoundingBox{X: 60, Width: 20, Height: height}, blue), blank, opacityEnd(0.5),
			scissorEnd,
		)
		for _, check := range []struct {
			x    int
			want [4]uint8
		}{{10, [4]uint8{128, 0, 0, 128}}, {50, [4]uint8{}}, {70, [4]uint8{0, 0, 128, 128}}} {
			if got := target.pixel(check.x, 30); !closeTo(got, check.want, 1) {
				t.Fatalf("pixel at x=%d is %v, want %v", check.x, got, check.want)
			}
		}
	})

	t.Run("a layer reused under a scissor shows only the new group", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		target.render(t, opacityStart(0.5), fillCommand(full, red), blank, opacityEnd(0.5))
		target.render(t,
			scissorCommand(claygo.BoundingBox{X: 10, Y: 10, Width: 20, Height: 20}),
			opacityStart(0.5), fillCommand(claygo.BoundingBox{X: 15, Y: 15, Width: 5, Height: 5}, blue), blank, opacityEnd(0.5),
			scissorEnd,
		)
		for _, check := range []struct {
			x, y int
			want [4]uint8
		}{{17, 17, [4]uint8{0, 0, 128, 128}}, {12, 12, [4]uint8{}}, {50, 50, [4]uint8{}}} {
			if got := target.pixel(check.x, check.y); !closeTo(got, check.want, 1) {
				t.Fatalf("pixel (%d, %d) is %v, want %v", check.x, check.y, got, check.want)
			}
		}
	})

	t.Run("a translucent image keeps its alpha", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		pixels := image.NewNRGBA(image.Rect(0, 0, 4, 4))
		for i := 0; i < len(pixels.Pix); i += 4 {
			copy(pixels.Pix[i:], []uint8{255, 0, 0, 128})
		}
		picture := claygo.RenderCommand{
			CommandType: claygo.RenderCommandTypeImage, BoundingBox: left,
			RenderData: claygo.RenderData{Image: claygo.ImageRenderData{ImageData: assets.Image{Pixels: pixels, Opacity: 1, Cover: true}}},
		}
		target.render(t, picture)
		if got := target.pixel(10, 30); !closeTo(got, [4]uint8{128, 0, 0, 128}, 2) {
			t.Fatalf("image on a clear target %v, want red at half alpha", got)
		}
		for _, group := range [][]claygo.RenderCommand{{picture}, {picture, blank}} {
			target.render(t, append(append([]claygo.RenderCommand{opacityStart(0.5)}, group...), opacityEnd(0.5))...)
			if got := target.pixel(10, 30); !closeTo(got, [4]uint8{64, 0, 0, 64}, 2) {
				t.Fatalf("image in a half group of %d commands %v, want red at a quarter alpha", len(group), got)
			}
		}
		picture.RenderData.Image.ImageData = assets.Image{Pixels: pixels, Opacity: 0.5, Cover: true}
		target.render(t, picture)
		if got := target.pixel(10, 30); !closeTo(got, [4]uint8{64, 0, 0, 64}, 2) {
			t.Fatalf("image at half opacity %v, want red at a quarter alpha", got)
		}
	})

	t.Run("a group of one command draws it faded, without a layer", func(t *testing.T) {
		blueImage := image.NewNRGBA(image.Rect(0, 0, 2, 2))
		for i := 0; i < len(blueImage.Pix); i += 4 {
			copy(blueImage.Pix[i:], []uint8{0, 0, 255, 255})
		}
		box := claygo.BoundingBox{X: 10, Y: 10, Width: 40, Height: 30}
		width := claygo.BorderWidth{Left: 4, Right: 4, Top: 4, Bottom: 4}
		quad := Mesh{
			Vertices: []MeshVertex{{Position: claygo.Vector2{}, Color: red}, {Position: claygo.Vector2{X: 1}, Color: red},
				{Position: claygo.Vector2{X: 1, Y: 1}, Color: red}, {Position: claygo.Vector2{Y: 1}, Color: red}},
			Indices: []int32{0, 1, 2, 0, 2, 3},
		}
		for _, test := range []struct {
			name    string
			command claygo.RenderCommand
			x, y    int
		}{
			{"rounded rectangle", claygo.RenderCommand{CommandType: claygo.RenderCommandTypeRectangle, BoundingBox: box,
				RenderData: claygo.RenderData{Rectangle: claygo.RectangleRenderData{BackgroundColor: red, CornerRadius: claygo.UniformCornerRadius(6)}}}, 30, 25},
			{"square border", claygo.RenderCommand{CommandType: claygo.RenderCommandTypeBorder, BoundingBox: box,
				RenderData: claygo.RenderData{Border: claygo.BorderRenderData{Color: red, Width: width}}}, 12, 25},
			{"rounded border", claygo.RenderCommand{CommandType: claygo.RenderCommandTypeBorder, BoundingBox: box,
				RenderData: claygo.RenderData{Border: claygo.BorderRenderData{Color: red, Width: width, CornerRadius: claygo.UniformCornerRadius(8)}}}, 12, 25},
			{"image", claygo.RenderCommand{CommandType: claygo.RenderCommandTypeImage, BoundingBox: box,
				RenderData: claygo.RenderData{Image: claygo.ImageRenderData{ImageData: assets.Image{Pixels: blueImage, Opacity: 1}}}}, 30, 25},
			{"mesh", claygo.RenderCommand{CommandType: claygo.RenderCommandTypeCustom, BoundingBox: box, ID: 3,
				RenderData: claygo.RenderData{Custom: claygo.CustomRenderData{CustomData: quad}}}, 30, 25},
		} {
			plain := newSoftwareTarget(t, width0, height0)
			plain.render(t, test.command)
			full := plain.pixel(test.x, test.y)
			if full[3] < 200 {
				t.Fatalf("%s: drawn alone it gives %v at (%d, %d), want an opaque pixel to fade", test.name, full, test.x, test.y)
			}
			direct := newSoftwareTarget(t, width0, height0)
			direct.render(t, opacityStart(0.5), test.command, opacityEnd(0.5))
			if pool := direct.renderer.layerPool; len(pool) != 0 && pool[0].texture != nil {
				t.Fatalf("%s: a group of one command made a layer", test.name)
			}
			layered := newSoftwareTarget(t, width0, height0)
			layered.render(t, opacityStart(0.5), test.command, blank, opacityEnd(0.5))
			got, want := direct.pixel(test.x, test.y), layered.pixel(test.x, test.y)
			if !closeTo(got, want, 2) || !closeTo(got, [4]uint8{full[0] / 2, full[1] / 2, full[2] / 2, full[3] / 2}, 2) {
				t.Fatalf("%s: one command faded to %v, a layer gives %v, from %v", test.name, got, want, full)
			}
		}
	})

	t.Run("a group under a scissor clears what an earlier group left there", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		target.render(t, opacityStart(0.5), fillCommand(full, red), blank, opacityEnd(0.5))
		target.render(t,
			scissorCommand(claygo.BoundingBox{X: 5, Y: 5, Width: 60, Height: 50}),
			opacityStart(0.5),
			fillCommand(claygo.BoundingBox{X: 6, Y: 6, Width: 4, Height: 4}, blue),
			fillCommand(claygo.BoundingBox{X: 50, Y: 40, Width: 4, Height: 4}, blue),
			opacityEnd(0.5),
			scissorEnd,
		)
		if got := target.pixel(30, 25); got != [4]uint8{} {
			t.Fatalf("between the group's boxes %v, want last frame's red gone", got)
		}
		if got := target.pixel(7, 7); !closeTo(got, [4]uint8{0, 0, 128, 128}, 1) {
			t.Fatalf("the group's box %v", got)
		}
	})

	t.Run("a frame draws on the window whatever target was left bound", func(t *testing.T) {
		target := newSoftwareTarget(t, width, height)
		stray, err := target.renderer.sdl.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, width, height)
		if err != nil {
			t.Fatal(err)
		}
		defer stray.Destroy()
		if err := target.renderer.sdl.SetRenderTarget(stray); err != nil {
			t.Fatal(err)
		}
		target.render(t, fillCommand(full, blue))
		if got := target.pixel(10, 10); got != [4]uint8{0, 0, 255, 255} {
			t.Fatalf("the window shows %v, want the frame's blue", got)
		}
	})

}
