package renderer

import (
	"math"
	"testing"

	"github.com/befabri/claygo"
)

func TestImageGeometryPreservesAspectAndCentersCoverCrop(t *testing.T) {
	box := claygo.BoundingBox{X: 20, Y: 30, Width: 100, Height: 100}
	contained, _ := imageGeometry(box, 200, 100, claygo.CornerRadius{}, 1, false, 1)
	if contained[0].Position.X != 20 || contained[0].Position.Y != 55 || contained[2].Position.Y != 105 || contained[0].TexCoord.X != 0 || contained[2].TexCoord.X != 1 {
		t.Fatalf("contain stretched the image: %v", contained)
	}
	cover, _ := imageGeometry(box, 200, 100, claygo.CornerRadius{}, 1, true, 0.4)
	if cover[0].Position.X != 20 || cover[0].Position.Y != 30 || cover[2].Position.Y != 130 || cover[0].TexCoord.X != 0.25 || cover[2].TexCoord.X != 0.75 || cover[0].Color.A != 0.4 {
		t.Fatalf("cover crop or opacity is wrong: %v", cover)
	}
	portrait, _ := imageGeometry(box, 100, 200, claygo.CornerRadius{}, 1, true, 1)
	if portrait[0].TexCoord.Y != 0.25 || portrait[2].TexCoord.Y != 0.75 {
		t.Fatalf("portrait crop is not centered: %v", portrait)
	}
}

func TestRoundedImageGeometryStaysFiniteAndInsideItsFringe(t *testing.T) {
	box := claygo.BoundingBox{Width: 92, Height: 92}
	vertices, indices := imageGeometry(box, 384, 384, claygo.UniformCornerRadius(10), 1.5, true, 0.7)
	for _, vertex := range vertices {
		x, y := vertex.Position.X, vertex.Position.Y
		if math.IsNaN(float64(x+y)) || x < -0.51 || y < -0.51 || x > 92.51 || y > 92.51 || vertex.Color.A > 0.7 {
			t.Fatalf("invalid rounded image vertex: %+v", vertex)
		}
	}
	for _, index := range indices {
		if index < 0 || int(index) >= len(vertices) {
			t.Fatal("rounded cover triangle references missing vertex")
		}
	}
}
