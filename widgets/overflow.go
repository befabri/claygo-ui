package widgets

import (
	"sync"

	"github.com/befabri/claygo"
	clayrenderer "github.com/befabri/claygo-ui/renderer"
)

// OverflowFadeConfig identifies a measured viewport and content pair.
type OverflowFadeConfig struct {
	ID         string
	ViewportID string
	ContentID  string
	Width      float32
	Height     float32
	Color      claygo.Color
}

// OverflowFade draws when the previous layout overflowed because Clay resolves dimensions at EndLayout.
func OverflowFade(clay *claygo.Context, config OverflowFadeConfig) bool {
	if !overflowsRight(clay, config.ViewportID, config.ContentID) {
		return false
	}
	claygo.BoxID(clay, config.ID, claygo.Decl{
		Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
			Width: claygo.SizingFixed(config.Width), Height: claygo.SizingFixed(config.Height),
		}},
		Custom: claygo.CustomElementConfig{CustomData: horizontalFadeMesh(config.Color)},
		Floating: claygo.FloatingElementConfig{
			ZIndex: 2, AttachTo: claygo.AttachToParent,
			PointerCaptureMode: claygo.PointerCaptureModePassthrough,
			AttachPoints: claygo.FloatingAttachPoints{
				Parent: claygo.AttachPointRightCenter, Element: claygo.AttachPointRightCenter,
			},
		},
	}, nil)
	return true
}

func overflowsRight(clay *claygo.Context, viewportID, contentID string) bool {
	viewport := clay.GetElementData(claygo.GetElementID(viewportID))
	content := clay.GetElementData(claygo.GetElementID(contentID))
	if !viewport.Found || !content.Found || viewport.BoundingBox.Width <= 0 {
		return false
	}
	const layoutEpsilon = float32(0.5)
	return content.BoundingBox.X+content.BoundingBox.Width >
		viewport.BoundingBox.X+viewport.BoundingBox.Width+layoutEpsilon
}

var overflowFadeMeshes = struct {
	sync.Mutex
	values map[claygo.Color]clayrenderer.Mesh
}{values: make(map[claygo.Color]clayrenderer.Mesh)}

const overflowFadeMeshCacheLimit = 32

// horizontalFadeMesh uses revision zero beyond the cache cap to avoid retaining uncached slices.
func horizontalFadeMesh(color claygo.Color) clayrenderer.Mesh {
	overflowFadeMeshes.Lock()
	defer overflowFadeMeshes.Unlock()
	if mesh, ok := overflowFadeMeshes.values[color]; ok {
		return mesh
	}
	if len(overflowFadeMeshes.values) >= overflowFadeMeshCacheLimit {
		return newHorizontalFadeMesh(color, 0)
	}
	mesh := newHorizontalFadeMesh(color, uint64(len(overflowFadeMeshes.values)+1))
	overflowFadeMeshes.values[color] = mesh
	return mesh
}

func newHorizontalFadeMesh(color claygo.Color, revision uint64) clayrenderer.Mesh {
	transparent := color
	transparent.A = 0
	return clayrenderer.Mesh{
		Revision: revision,
		Vertices: []clayrenderer.MeshVertex{
			{Position: claygo.Vector2{X: 0, Y: 0}, Color: transparent},
			{Position: claygo.Vector2{X: 0, Y: 1}, Color: transparent},
			{Position: claygo.Vector2{X: 1, Y: 0}, Color: color},
			{Position: claygo.Vector2{X: 1, Y: 1}, Color: color},
		},
		Indices: []int32{0, 2, 1, 1, 2, 3},
	}
}
