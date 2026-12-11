# claygo-ui

A UI toolkit for Go on [claygo](https://github.com/befabri/claygo) and SDL3:
a renderer, input and text editing, widgets, motion, and a runtime that runs
an app in a window, or on a virtual screen for tests.

```go
type hello struct{}

func (hello) Layout(f *runtime.Frame) {
	claygo.Box(f.Clay, claygo.Decl{
		Layout:          claygo.LayoutConfig{Padding: claygo.PaddingAll(16)},
		BackgroundColor: claygo.RGBA(30, 30, 36, 255),
	}, func() {
		claygo.Text(f.Clay, "Hello", claygo.TextElementConfig{FontSize: 20, TextColor: claygo.RGBA(230, 230, 230, 255)})
	})
}

func main() {
	if err := runtime.Run(runtime.Options{Title: "hello", Width: 320, Height: 120}, hello{}); err != nil {
		log.Fatal(err)
	}
}
```

Needs Go 1.26.7, SDL3 and SDL3_ttf. SDL is loaded at run time through
purego, so no cgo.

SDL3 and SDL3_ttf are looked for in this order:

| | |
|---|---|
| Pinned, then the only place tried | `-ldflags "-X github.com/befabri/claygo-ui/renderconfig.SDL3Path=/abs/libSDL3.so.0 -X github.com/befabri/claygo-ui/renderconfig.SDL3TTFPath=/abs/libSDL3_ttf.so.0"` |
| Environment, then the only place tried | `SDL3_LIBRARY`, `SDL3_TTF_LIBRARY`, absolute paths; empty counts as unset |
| Beside the executable | `../lib` and its folder on Linux, `Contents/Frameworks` and its folder in a macOS bundle, its folder on Windows |
| Known folders | `/opt/homebrew/lib`, `/usr/local/lib` and `/Library/Frameworks` on macOS |
| System loader | `libSDL3.so.0` and the like, on Linux and the BSDs only |

Packagers, as in a Nix build, should pin the paths rather than set
`LD_LIBRARY_PATH`, which every child process inherits. A program running with
raised privileges (setuid, setgid, or file capabilities) tries only the pinned
paths and the system loader. On Windows, loading SDL restricts the process's
search for DLLs named without a path to the executable's folder and System32.
In a macOS bundle, sign the bundled libraries and keep library validation on.
`CLAYGO_UI_REQUIRE_SDL=1` makes tests fail, rather than skip, when SDL does not
load. `CLAYGO_UI_GPU_RENDERERS=opengl,opengles2,vulkan go test ./renderer` also
checks the renderer on those SDL renderers, through SDL's offscreen driver.

| Package | |
|---|---|
| `runtime` | Window, frame loop, virtual screen |
| `renderer` | Draws Clay's commands with SDL3 |
| `input` | Pointer, keyboard, focus, clipboard |
| `textedit` | Editable text |
| `widgets` | Buttons, fields, sliders, scrolling, modals, tooltips |
| `motion` | Animation |
| `theme`, `icons`, `assets` | Colors, XDG icons, images |
| `uibench` | Test and benchmark helpers |
