package theme

import "github.com/befabri/claygo"

// DefaultRadius is the baseline used by UIs that proportionally adapt their
// component geometry to Theme.Radius.
const DefaultRadius float32 = 12

// WithAlpha returns color with its alpha channel replaced.
func WithAlpha(color claygo.Color, alpha float32) claygo.Color {
	color.A = alpha
	return color
}

// Theme contains shared UI visual tokens; callers may copy Default and override fields.
type Theme struct {
	Background      claygo.Color
	PanelBorder     claygo.Color
	Panel           claygo.Color
	Surface         claygo.Color
	SurfaceHover    claygo.Color
	SurfaceSelected claygo.Color
	IconSurface     claygo.Color
	Accent          claygo.Color
	Danger          claygo.Color
	Text            claygo.Color
	TextSecondary   claygo.Color
	TextMuted       claygo.Color
	Shortcut        claygo.Color

	InputSurface     claygo.Color
	InputBorder      claygo.Color
	InputText        claygo.Color
	InputPlaceholder claygo.Color
	InputCaret       claygo.Color

	Red     claygo.Color
	Yellow  claygo.Color
	Orange  claygo.Color
	Green   claygo.Color
	Cyan    claygo.Color
	Blue    claygo.Color
	Magenta claygo.Color
	Brown   claygo.Color

	Radius       float32
	FontRegular  uint16
	FontBold     uint16
	FontMono     uint16
	FontMonoBold uint16

	Space Spacing
	Type  TypeScale
	Radii Radii
	Alpha Alphas
}

// Spacing is the scale gaps and paddings are drawn from, in layout units,
// smallest first. Each field's tag is the token's key in a theme file.
type Spacing struct {
	S1 uint16 `toml:"space_1"`
	S2 uint16 `toml:"space_2"`
	S3 uint16 `toml:"space_3"`
	S4 uint16 `toml:"space_4"`
	S5 uint16 `toml:"space_5"`
	S6 uint16 `toml:"space_6"`
	S7 uint16 `toml:"space_7"`
	S8 uint16 `toml:"space_8"`
}

// TypeScale is the font sizes text is set in, in layout units.
type TypeScale struct {
	Micro        uint16 `toml:"type_micro"`
	Caption      uint16 `toml:"type_caption"`
	Small        uint16 `toml:"type_small"`
	Label        uint16 `toml:"type_label"`
	Body         uint16 `toml:"type_body"`
	Title        uint16 `toml:"type_title"`
	Lead         uint16 `toml:"type_lead"`
	Heading      uint16 `toml:"type_heading"`
	DisplaySmall uint16 `toml:"type_display_small"`
	Display      uint16 `toml:"type_display"`
	DisplayLarge uint16 `toml:"type_display_large"`
}

// Radii is the corner radii components are rounded to, in layout units. A UI
// that adapts to Theme.Radius scales these by it.
type Radii struct {
	XS  float32 `toml:"radius_xs"`
	SM  float32 `toml:"radius_sm"`
	MD  float32 `toml:"radius_md"`
	LG  float32 `toml:"radius_lg"`
	XL  float32 `toml:"radius_xl"`
	XXL float32 `toml:"radius_xxl"`
}

// Alphas is the opacity, from 0 to 255, each translucent role takes when a
// theme color is composited over wallpaper.
type Alphas struct {
	Surface       float32 `toml:"alpha_surface"`
	Line          float32 `toml:"alpha_line"`
	Text          float32 `toml:"alpha_text"`
	TextSecondary float32 `toml:"alpha_text_secondary"`
	TextMuted     float32 `toml:"alpha_text_muted"`
	Glass         float32 `toml:"alpha_glass"`
	GlassStrong   float32 `toml:"alpha_glass_strong"`
	Card          float32 `toml:"alpha_card"`
	CardLit       float32 `toml:"alpha_card_lit"`
	Ink           float32 `toml:"alpha_ink"`
	AccentLine    float32 `toml:"alpha_accent_line"`
	AccentSoft    float32 `toml:"alpha_accent_soft"`
	DangerSoft    float32 `toml:"alpha_danger_soft"`
}

// DefaultAlphas returns the alphas a theme of the given mode starts from. A
// light theme takes a denser surface under fainter lines and text.
func DefaultAlphas(light bool) Alphas {
	alphas := Alphas{
		Surface: 216, Line: 28, Text: 240, TextSecondary: 158, TextMuted: 87,
		Glass: 18, GlassStrong: 33, Card: 14, CardLit: 26, Ink: 217,
		AccentLine: 140, AccentSoft: 41, DangerSoft: 46,
	}
	if light {
		alphas.Surface, alphas.Line, alphas.Text, alphas.TextSecondary = 230, 26, 235, 153
	}
	return alphas
}

var (
	mochaCrust    = claygo.RGBA(16, 16, 25, 255)
	mochaMantle   = claygo.RGBA(22, 22, 34, 255)
	mochaBase     = claygo.RGBA(30, 30, 46, 255)
	mochaSurface0 = claygo.RGBA(49, 50, 68, 255)
	mochaSurface1 = claygo.RGBA(69, 71, 90, 255)
	mochaSurface2 = claygo.RGBA(88, 91, 112, 255)
	mochaOverlay0 = claygo.RGBA(108, 112, 134, 255)
	mochaSubtext1 = claygo.RGBA(186, 194, 222, 255)
	mochaText     = claygo.RGBA(205, 214, 244, 255)
	mochaBlue     = claygo.RGBA(137, 180, 250, 255)
	mochaRed      = claygo.RGBA(243, 139, 168, 255)
)

// Default is the shared Catppuccin Mocha theme.
var Default = Theme{
	Background:      mochaCrust,
	PanelBorder:     mochaSurface0,
	Panel:           mochaBase,
	Surface:         mochaMantle,
	SurfaceHover:    claygo.RGBA(39.5, 40, 57, 255),
	SurfaceSelected: mochaSurface0,
	IconSurface:     mochaSurface1,
	Accent:          mochaBlue,
	Danger:          mochaRed,
	Text:            mochaText,
	TextSecondary:   mochaSubtext1,
	TextMuted:       mochaOverlay0,
	Shortcut:        mochaSurface2,

	InputSurface:     mochaMantle,
	InputBorder:      mochaSurface0,
	InputText:        mochaText,
	InputPlaceholder: mochaSurface2,
	InputCaret:       mochaBlue,

	Red:     mochaRed,
	Yellow:  claygo.RGBA(249, 226, 175, 255),
	Orange:  claygo.RGBA(246, 182, 171, 255),
	Green:   claygo.RGBA(166, 227, 161, 255),
	Cyan:    claygo.RGBA(148, 226, 213, 255),
	Blue:    mochaBlue,
	Magenta: claygo.RGBA(245, 194, 231, 255),
	Brown:   claygo.RGBA(123, 91, 85, 255),

	Radius:       DefaultRadius,
	FontRegular:  0,
	FontBold:     1,
	FontMono:     2,
	FontMonoBold: 3,

	Space: Spacing{S1: 2, S2: 4, S3: 6, S4: 8, S5: 10, S6: 12, S7: 14, S8: 16},
	Type: TypeScale{
		Micro: 9, Caption: 10, Small: 11, Label: 12, Body: 13, Title: 14, Lead: 16, Heading: 18,
		DisplaySmall: 26, Display: 34, DisplayLarge: 46,
	},
	Radii: Radii{XS: 3, SM: 6, MD: 9, LG: 12, XL: 14, XXL: 22},
	Alpha: DefaultAlphas(false),
}
