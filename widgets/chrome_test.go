package widgets

import (
	"testing"

	"github.com/befabri/claygo"
	clayrenderer "github.com/befabri/claygo-ui/renderer"
	"github.com/befabri/claygo-ui/theme"
)

func TestOverlayChromeOwnsRoundedBorderAndClip(t *testing.T) {
	const width, height = float32(720), float32(640)
	arena := claygo.CreateArenaWithCapacity(claygo.MinMemorySize())
	clay := claygo.Initialize(arena, claygo.Dimensions{Width: width, Height: height}, claygo.ErrorHandler{
		Func: func(data claygo.ErrorData) { t.Errorf("clay: %s", data.Text) },
	})
	clay.BeginLayout()
	OverlayChrome(clay, theme.Default, func() {
		claygo.Box(clay, claygo.Decl{Layout: claygo.LayoutConfig{Sizing: claygo.Sizing{
			Width: claygo.SizingGrow(), Height: claygo.SizingGrow(),
		}}}, nil)
	})
	commands := clay.EndLayout(0)

	wantBox := claygo.BoundingBox{Width: width, Height: height}
	wantRadius := claygo.UniformCornerRadius(theme.Default.Radius)
	wantWidth := claygo.BorderOutside(1)
	foundBackground, foundBorder, foundMask, foundClipStart, foundClipEnd := false, false, false, false, false
	for _, command := range commands.Commands {
		switch command.CommandType {
		case claygo.RenderCommandTypeRectangle:
			data := command.RenderData.Rectangle
			if command.BoundingBox == wantBox && data.BackgroundColor == theme.Default.Panel && data.CornerRadius == (claygo.CornerRadius{}) {
				foundBackground = true
			}
		case claygo.RenderCommandTypeBorder:
			data := command.RenderData.Border
			if command.BoundingBox == wantBox && data.Color == theme.Default.PanelBorder && data.CornerRadius == wantRadius && data.Width == wantWidth {
				foundBorder = true
			}
		case claygo.RenderCommandTypeCustom:
			if mask, ok := command.RenderData.Custom.CustomData.(clayrenderer.SurfaceMask); ok &&
				command.BoundingBox == wantBox && mask.Radius == theme.Default.Radius {
				foundMask = true
			}
		case claygo.RenderCommandTypeScissorStart:
			if command.BoundingBox == wantBox && !command.RenderData.Clip.Horizontal && command.RenderData.Clip.Vertical {
				foundClipStart = true
			}
		case claygo.RenderCommandTypeScissorEnd:
			foundClipEnd = true
		}
	}
	if !foundBackground || !foundBorder || !foundMask || !foundClipStart || !foundClipEnd {
		t.Fatalf("overlay chrome commands: background=%v border=%v mask=%v clipStart=%v clipEnd=%v", foundBackground, foundBorder, foundMask, foundClipStart, foundClipEnd)
	}
}
