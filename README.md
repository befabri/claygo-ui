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
