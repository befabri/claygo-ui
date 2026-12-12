package input

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/befabri/claygo"
	"github.com/befabri/claygo-ui/textutil"
)

// State converts SDL events into frame-scoped input and widget interaction.
// IDs registered during layout become hit targets for the following frame.
type State struct {
	clay *claygo.Context

	scaleX, scaleY float32
	pointer        claygo.Vector2
	surfacePointer claygo.Vector2
	pointerKnown   bool
	down           bool
	hovered        string
	armed          string
	armedMod       sdl.Keymod
	clicked        string
	// clickCount is the click count of the press that ended as clicked.
	clickCount int
	// pressStarted is the id a primary press began on in this frame, and
	// pressClicks and pressMod that press's click count and modifiers,
	// kept while it is held.
	pressStarted string
	pressClicks  int
	pressMod     sdl.Keymod
	// pressAt is where the primary press began, in layout units.
	pressAt claygo.Vector2
	// releases are the primary presses that ended in this frame, in order:
	// a batch can end one press and begin and end the next.
	releases                 []release
	pressPoint               claygo.Vector2
	pressScaleX, pressScaleY float32
	clickTravelledSquared    float32
	clickedMod               sdl.Keymod
	secondaryArmed           string
	secondaryClicked         string
	middleArmed              string
	middleClicked            string
	// middleAt and secondaryAt are where this frame's middle and secondary
	// clicks were let go, which later motion in the batch does not move.
	middleAt, secondaryAt claygo.Vector2
	// middlePressAt is where the held middle button went down.
	middlePressAt claygo.Vector2
	// secondaryPressed is what this frame's secondary press went down on,
	// at secondaryPressAt, and secondaryReleased what the secondary button
	// was let go over, wherever it went down.
	secondaryPressed, secondaryReleased string
	secondaryPressAt                    claygo.Vector2
	// pressesBegun counts the primary presses that began on pressStarted in
	// this frame: two make a double click the frame sees once.
	pressesBegun int
	// fieldEdited is the field the user's keys edited in this frame.
	fieldEdited   string
	mod           sdl.Keymod
	readModifiers func() sdl.Keymod
	measure       TextMeasure
	fit           TextFit
	followPointer bool
	cursor        Cursor
	focusLost     bool

	focusing  focus
	clipboard Clipboard
	// primaryWrites counts the primary selections written through the
	// state.
	primaryWrites uint64

	text        string
	composition string
	events      []FrameEvent
	// handled marks, by index, the events a handler consumed; unhandled
	// caches the rest for Events and is nil when a Consume made it stale.
	handled    []bool
	anyHandled bool
	unhandled  []FrameEvent
	// serial numbers events across frames, so an event kept from an earlier
	// frame cannot consume one of this frame's.
	serial uint64
	scroll claygo.Vector2

	interactiveIDs   []string
	interactiveClips [][]claygo.ClipScope
	frameIDs         []string
	// clips is the stack of clipping elements open around the
	// registrations being made, outermost first; frameClips holds, per
	// frameIDs entry, the chain the registration is confined to, empty
	// for one that is not.
	clips      []claygo.ClipScope
	frameClips [][]claygo.ClipScope
}

// release is a primary press on id that ended at at, kept through a leave
// that follows it, having begun at from, in this frame when began, with mod
// held and the system's click count clicks.
type release struct {
	id       string
	at, from claygo.Vector2
	began    bool
	mod      sdl.Keymod
	clicks   int
}

// FrameEventKind identifies the payload of a FrameEvent.
type FrameEventKind uint8

// Frame event kinds.
const (
	FrameEventText FrameEventKind = iota
	FrameEventKey
)

// FrameEvent is a committed text or key event whose order is preserved within
// a frame.
type FrameEvent struct {
	Kind   FrameEventKind
	Text   string
	Key    sdl.Keycode
	Mod    sdl.Keymod
	Repeat bool

	// serial identifies the event for Consume; zero for one the state did
	// not deliver.
	serial uint64
	// typedBy is the serial of the key down a text event came from, zero
	// for text an input method committed.
	typedBy uint64
}

// New returns input state for clay.
func New(clay *claygo.Context) *State {
	return NewWithModifierSource(clay, nil)
}

// NewWithModifierSource returns input state that refreshes modifiers when focus
// returns; readModifiers may be nil.
func NewWithModifierSource(clay *claygo.Context, readModifiers func() sdl.Keymod) *State {
	return &State{
		clay: clay, scaleX: 1, scaleY: 1, pointer: claygo.Vector2{X: -1, Y: -1},
		readModifiers: readModifiers,
	}
}

// TextMeasure returns the size text takes when drawn with config, in layout
// units.
type TextMeasure func(text string, config claygo.TextElementConfig) claygo.Dimensions

// SetTextMeasure gives the state the measure the frame's text is laid out
// with, so a widget can place a caret or find the character under the
// pointer.
func (s *State) SetTextMeasure(measure TextMeasure) { s.measure = measure }

// TextWidth returns the width of text drawn with config. With letter
// spacing it counts the spacing after the last character too, as CSS does,
// which Clay takes off a line of several words. A state given no measure,
// as a test's is, estimates one from the font size.
func (s *State) TextWidth(text string, config claygo.TextElementConfig) float32 {
	if text == "" {
		return 0
	}
	if s.measure == nil {
		return float32(utf8.RuneCountInString(text)) * float32(config.FontSize) * 0.55
	}
	return s.measure(text, config).Width
}

// TextFit returns the length in bytes of the longest beginning of text that
// fits width when drawn with config, and that beginning's width.
type TextFit func(text string, config claygo.TextElementConfig, width float32) (length int, fitted float32)

// SetTextFit gives the state the fit measure TextFit answers with.
func (s *State) SetTextFit(fit TextFit) { s.fit = fit }

// TextFit returns the length in bytes of the longest beginning of text that
// fits width drawn with config, ending on a character boundary, and that
// beginning's width as TextWidth measures it: where a label is cut for an
// ellipsis. A state given no fit measure searches with TextWidth.
func (s *State) TextFit(text string, config claygo.TextElementConfig, width float32) (length int, fitted float32) {
	if text == "" || !(width > 0) {
		return 0, 0
	}
	if s.fit != nil {
		return s.fit(text, config, width)
	}
	return textutil.LongestFit(text, width, func(prefix string) float32 { return s.TextWidth(prefix, config) })
}

// SetScale sets the SDL-to-layout coordinate scale; non-finite or non-positive
// values reset it to 1.
func (s *State) SetScale(scale float32) { s.SetCoordinateScale(scale, scale) }

// usableScale replaces a non-finite or non-positive scale with 1.
func usableScale(value float32) float32 {
	if !(value > 0) || math.IsInf(float64(value), 0) {
		return 1
	}
	return value
}

// SetCoordinateScale maps surface coordinates onto the actual rendered layout.
// Rounding the layout extent can give the two axes slightly different scales.
func (s *State) SetCoordinateScale(x, y float32) {
	x, y = usableScale(x), usableScale(y)
	s.scaleX, s.scaleY = x, y
	if s.pointerKnown {
		s.pointer = s.scalePoint(s.surfacePointer.X, s.surfacePointer.Y)
	}
}

// movePointer lets Clay apply clip ancestry and floating-layer capture before hit-testing.
func (s *State) movePointer(x, y float32, down bool) string {
	s.surfacePointer = claygo.Vector2{X: x, Y: y}
	s.pointerKnown = true
	s.pointer = s.scalePoint(x, y)
	if s.clay != nil {
		s.clay.SetPointerState(s.pointer, down)
	}
	return s.hit()
}

func (s *State) scalePoint(x, y float32) claygo.Vector2 {
	return claygo.Vector2{X: x / usableScale(s.scaleX), Y: y / usableScale(s.scaleY)}
}

func (s *State) BeginFrame() {
	s.frameIDs = s.frameIDs[:0]
	s.frameClips = s.frameClips[:0]
	s.followPointer = false
	s.cursor = CursorDefault
}

// EndFrame closes the frame's registrations: every element the frame
// registered is interactive until the next frame ends, except a clipped
// registration whose element the frame laid out wholly outside its clip.
func (s *State) EndFrame() {
	s.interactiveIDs = s.interactiveIDs[:0]
	s.interactiveClips = s.interactiveClips[:0]
	for index, id := range s.frameIDs {
		if s.withinClips(id, s.frameClips[index]) {
			s.interactiveIDs = append(s.interactiveIDs, id)
			s.interactiveClips = append(s.interactiveClips, s.frameClips[index])
		}
	}
	s.focusing.endFrame()
	s.clips = s.clips[:0]
	s.clicked = ""
	s.clickCount = 0
	s.pressStarted = ""
	s.releases = s.releases[:0]
	if !s.down {
		s.clickTravelledSquared = 0
	}
	s.clickedMod = sdl.KMOD_NONE
	s.secondaryClicked = ""
	s.secondaryPressed = ""
	s.secondaryReleased = ""
	s.middleClicked = ""
	s.pressesBegun = 0
	s.fieldEdited = ""
	s.text = ""
	s.events = s.events[:0]
	s.handled = s.handled[:0]
	s.anyHandled = false
	s.unhandled = nil
	s.scroll = claygo.Vector2{}
	s.focusLost = false
}

// Register marks id as interactive for the frame being laid out, within
// the clipping scopes open around the call.
func (s *State) Register(id string) {
	s.RegisterClipped(id, "")
}

// RegisterClipped marks id as interactive for the frame being laid out
// where it intersects the box of the clipping element clipID, such as a
// row inside a scrolled list, and the boxes of the clipping scopes open
// around the call. The frame's layout decides: an element the frame lays
// out wholly outside a clip cannot be reached, so it is left out of the
// frame's interactive elements. An empty clipID adds no clip of its own.
func (s *State) RegisterClipped(id, clipID string) {
	chain := slices.Clone(s.clips)
	if clipID != "" {
		chain = append(chain, claygo.ClipScope{ElementID: claygo.GetElementID(clipID), Horizontal: true, Vertical: true})
	}
	s.frameIDs = append(s.frameIDs, id)
	s.frameClips = append(s.frameClips, chain)
}

// BeginClip opens a clipping scope around the registrations that follow,
// until EndClip: each is confined to clipID as RegisterClipped confines
// it, inside any scope already open. A scrolled list opens one around its
// content, so a row it lays out past its edge is not interactive without
// every row saying so.
func (s *State) BeginClip(clipID string) { s.BeginClipAxes(claygo.GetElementID(clipID), true, true) }

// BeginClipAxes opens a clipping scope along the given axes, preserving the
// distinction between vertical-only scrolling and a rectangular enclosure.
func (s *State) BeginClipAxes(id claygo.ElementID, horizontal, vertical bool) {
	s.clips = append(s.clips, claygo.ClipScope{ElementID: id, Horizontal: horizontal, Vertical: vertical})
}

// ClipScopes returns the clipping elements surrounding the current layout,
// outermost first. The caller owns the returned snapshot.
func (s *State) ClipScopes() []claygo.ClipScope { return slices.Clone(s.clips) }

// EndClip closes the innermost clipping scope.
func (s *State) EndClip() {
	if len(s.clips) > 0 {
		s.clips = s.clips[:len(s.clips)-1]
	}
}

// withinClips reports whether the target has any area inside the intersection
// of its clip scopes. Unmeasured targets remain available for layout diagnostics,
// but a missing active clip cannot grant visibility.
func (s *State) withinClips(id string, chain []claygo.ClipScope) bool {
	if s.clay == nil || len(chain) == 0 {
		return true
	}
	element := s.clay.GetElementData(claygo.GetElementID(id))
	box := element.BoundingBox
	for _, scope := range chain {
		if !scope.Horizontal && !scope.Vertical {
			continue
		}
		clip := s.clay.GetElementData(scope.ElementID)
		if !clip.Found {
			return false
		}
		if !element.Found {
			continue
		}
		bounds := clip.BoundingBox
		if scope.Horizontal {
			right := min(box.X+box.Width, bounds.X+bounds.Width)
			box.X = max(box.X, bounds.X)
			box.Width = right - box.X
			if box.Width <= 0 {
				return false
			}
		}
		if scope.Vertical {
			bottom := min(box.Y+box.Height, bounds.Y+bounds.Height)
			box.Y = max(box.Y, bounds.Y)
			box.Height = bottom - box.Y
			if box.Height <= 0 {
				return false
			}
		}
	}
	return true
}

// Interactive lists the ids the last completed frame registered, in
// registration order.
func (s *State) Interactive() []string {
	return slices.Clone(s.interactiveIDs)
}

// FollowPointer requests motion redraws until the next frame omits the call.
func (s *State) FollowPointer() {
	s.followPointer = true
}

// Pointer is where the pointer is after the frame's batch of events, in
// layout units, or -1, -1 when it is not over the window. A press or click
// handled in the frame may have happened elsewhere: PressPoint, DragPoint,
// MiddleClick and SecondaryClickPoint say where.
func (s *State) Pointer() claygo.Vector2 { return s.pointer }
func (s *State) PointerDown() bool       { return s.down }
func (s *State) Hovered(id string) bool  { return s.hovered == id }
func (s *State) Pressed(id string) bool  { return s.down && s.armed == id && s.hovered == id }

// Dragging reports whether the primary button remains held after it was pressed
// on id, even if the pointer has moved away.
func (s *State) Dragging(id string) bool { return s.down && s.armed == id }
func (s *State) Clicked(id string) bool  { return s.clicked == id }

// DoubleClicked reports a click that ends a double or longer multi-click,
// and always coincides with Clicked.
func (s *State) DoubleClicked(id string) bool { return s.clicked == id && s.clickCount >= 2 }

// ClickCount returns how many presses in quick succession, as the system
// counts them, the primary press on id is: 1 for a single click, 2 for a
// double, 3 for a triple, and so on. It is known from the frame the press
// starts, while it is held, and in the frame it ends as a click on id, so a
// text view can select a word or a line as the press begins. When a click
// ends and the next press begins in one frame, it is the new press's count,
// and DoubleClicked still reports the click. Zero otherwise.
func (s *State) ClickCount(id string) int {
	// A press that began after a click in the same frame is the later one.
	switch {
	case id == "":
		return 0
	case s.pressStarted == id || (s.down && s.armed == id):
		return s.pressClicks
	case s.clicked == id:
		return s.clickCount
	}
	if press, ok := s.ended(id); ok && press.began {
		return press.clicks
	}
	return 0
}

// DragPoint returns where the primary press on id holds the pointer: while
// the press is held, and in the frame it ended, where it was released, even
// when the batch went on to press and release something else.
// Events arrive in batches between frames, so a drag that ends after moving
// on has its last position only here; a slider or a sash that reads the
// pointer just while Dragging stops short of where the pointer let go, and
// misses a press and release that came together.
func (s *State) DragPoint(id string) (claygo.Vector2, bool) {
	switch {
	case id == "":
		return claygo.Vector2{}, false
	case s.down && s.armed == id:
		return s.pointer, true
	}
	if press, ok := s.ended(id); ok {
		return press.at, true
	}
	return claygo.Vector2{}, false
}

// PressPoint returns where the primary press on id began, while DragPoint
// knows the press: a selection is anchored, and a double click told from
// two presses, where the button went down, which may be far from where the
// pointer is by the time the frame sees the press.
func (s *State) PressPoint(id string) (claygo.Vector2, bool) {
	switch {
	case id == "":
		return claygo.Vector2{}, false
	case s.down && s.armed == id:
		return s.pressAt, true
	}
	if press, ok := s.ended(id); ok {
		return press.from, true
	}
	return claygo.Vector2{}, false
}

// Released returns the ids on which a primary press ended in this frame,
// each once, in the order their presses ended, for a view that settles
// every press of a batch.
func (s *State) Released() []string {
	var ids []string
	for _, press := range s.releases {
		if !slices.Contains(ids, press.id) {
			ids = append(ids, press.id)
		}
	}
	return ids
}

// ended finds the last press on id that ended in this frame.
func (s *State) ended(id string) (release, bool) {
	for index := len(s.releases) - 1; index >= 0; index-- {
		if s.releases[index].id == id {
			return s.releases[index], true
		}
	}
	return release{}, false
}

// PressesBegun returns how many primary presses began on id in this frame:
// more than one when a double click arrived in a single batch, which a
// widget counting presses frame by frame would see as one, even when the
// batch went on to press something else.
func (s *State) PressesBegun(id string) int {
	switch {
	case id == "":
		return 0
	case s.pressStarted == id:
		return s.pressesBegun
	}
	begun := 0
	for _, press := range s.releases {
		if press.id == id && press.began {
			begun++
		}
	}
	return begun
}

// PressStarted reports whether a primary press began on id in this frame,
// whether or not it was also released before the frame: a press and release
// that arrive together report both PressStarted and Clicked, and keep
// PressStarted when the batch goes on to press something else.
func (s *State) PressStarted(id string) bool {
	if id == "" {
		return false
	}
	if s.pressStarted == id {
		return true
	}
	for _, press := range s.releases {
		if press.id == id && press.began {
			return true
		}
	}
	return false
}

func (s *State) SecondaryClicked(id string) bool { return s.secondaryClicked == id }

// MiddlePress reports whether the middle button went down on id and is
// still held, and where it went down, as for panning a view by dragging it.
func (s *State) MiddlePress(id string) (claygo.Vector2, bool) {
	if id == "" || s.middleArmed != id {
		return claygo.Vector2{}, false
	}
	return s.middlePressAt, true
}

// MiddleClick reports a middle-button click on id, which pastes the
// primary selection on Linux, and where it was let go.
func (s *State) MiddleClick(id string) (claygo.Vector2, bool) {
	if id == "" || s.middleClicked != id {
		return claygo.Vector2{}, false
	}
	return s.middleAt, true
}

// SecondaryPressPoint returns where this frame's secondary press on id went
// down. A Linux desktop opens a context menu on the press, not the click.
func (s *State) SecondaryPressPoint(id string) (claygo.Vector2, bool) {
	if id == "" || s.secondaryPressed != id {
		return claygo.Vector2{}, false
	}
	return s.secondaryPressAt, true
}

// SecondaryReleased reports whether the secondary button was let go over id
// in this frame, wherever it went down: a menu opened by the press runs the
// item the button is let go on.
func (s *State) SecondaryReleased(id string) bool {
	return id != "" && s.secondaryReleased == id
}

// SecondaryClickPoint returns where this frame's secondary click on id was
// let go.
func (s *State) SecondaryClickPoint(id string) (claygo.Vector2, bool) {
	if id == "" || s.secondaryClicked != id {
		return claygo.Vector2{}, false
	}
	return s.secondaryAt, true
}

// FieldEdited reports whether the user's keys edited the field id in this
// frame, through TypeInField or EditField: a selection they made is the
// user's to publish, one a program made is not.
func (s *State) FieldEdited(id string) bool { return id != "" && s.fieldEdited == id }

// stationaryClickTolerance is measured in the layout units at the press.
const stationaryClickTolerance = 4

// PressModifiers returns the modifiers that were held when the press on id
// began, for a field that extends its selection on Shift: while the press
// is held, and in the frame it started even when it was also released,
// and the batch went on to press something else.
func (s *State) PressModifiers(id string) sdl.Keymod {
	switch {
	case id == "":
		return sdl.KMOD_NONE
	case s.down && s.armed == id:
		return s.armedMod
	case s.pressStarted == id:
		return s.pressMod
	}
	if press, ok := s.ended(id); ok && press.began {
		return press.mod
	}
	return sdl.KMOD_NONE
}

// StationaryClicked reports clicks whose entire press stayed within the tolerance.
func (s *State) StationaryClicked(id string) bool {
	return s.clicked == id && s.clickTravelledSquared <= stationaryClickTolerance*stationaryClickTolerance
}
func (s *State) ClickModifiers(id string) sdl.Keymod {
	if s.clicked == id {
		return s.clickedMod
	}
	return sdl.KMOD_NONE
}

// FocusLost reports whether the window lost keyboard focus since the last frame.
func (s *State) FocusLost() bool { return s.focusLost }

// Text returns the text committed in this frame that no handler consumed.
func (s *State) Text() string {
	if !s.anyHandled {
		return s.text
	}
	var text strings.Builder
	for _, event := range s.Events() {
		if event.Kind == FrameEventText {
			text.WriteString(event.Text)
		}
	}
	return text.String()
}

func (s *State) Composition() string         { return s.composition }
func (s *State) ScrollDelta() claygo.Vector2 { return s.scroll }

// Events returns the current frame's events that no handler has consumed,
// in order. The slice is read-only and valid until EndFrame; a Consume
// leaves a slice already returned as it was.
func (s *State) Events() []FrameEvent {
	if !s.anyHandled {
		return s.events
	}
	if s.unhandled == nil {
		s.unhandled = make([]FrameEvent, 0, len(s.events))
		for index, event := range s.events {
			if !s.handled[index] {
				s.unhandled = append(s.unhandled, event)
			}
		}
	}
	return s.unhandled
}

// Consume marks event, one of this frame's Events, handled: Events, Text,
// KeyPressed and KeyPressCount leave it out for the rest of the frame, so
// a key that completed a shortcut, or one an open popup took, reaches no
// handler after it. A key that types takes the text it typed with it,
// which SDL delivers as the next event, so the F of Ctrl+K F types
// nothing; that text is returned, for a handler that takes the key to
// type it itself. An event from another frame is ignored.
func (s *State) Consume(event FrameEvent) (text FrameEvent, typed bool) {
	if len(s.events) == 0 || event.serial < s.events[0].serial {
		return FrameEvent{}, false
	}
	index := event.serial - s.events[0].serial
	if index >= uint64(len(s.events)) || s.handled[index] {
		return FrameEvent{}, false
	}
	s.handled[index] = true
	s.anyHandled = true
	s.unhandled = nil
	if next := index + 1; s.events[index].Kind == FrameEventKey && next < uint64(len(s.events)) &&
		s.events[next].Kind == FrameEventText && s.events[next].typedBy == s.events[index].serial && !s.handled[next] {
		s.handled[next] = true
		return s.events[next], true
	}
	return FrameEvent{}, false
}

// typesText reports whether event is a key that can type text: a printable
// key without Ctrl, the left Alt, or Super, since Shift and AltGr still type.
func typesText(event FrameEvent) bool {
	return event.Kind == FrameEventKey && event.Mod&(sdl.KMOD_CTRL|sdl.KMOD_LALT|sdl.KMOD_GUI) == 0 &&
		event.Key >= sdl.K_SPACE && event.Key != sdl.K_DELETE && event.Key&sdl.K_SCANCODE_MASK == 0
}

// Consumed reports whether event has been consumed, for a handler that
// walks a slice of Events taken before another handler consumed some: a
// key's Consume also takes the text it typed, which such a slice still
// holds.
func (s *State) Consumed(event FrameEvent) bool {
	if len(s.events) == 0 || event.serial < s.events[0].serial {
		return false
	}
	index := event.serial - s.events[0].serial
	return index < uint64(len(s.events)) && s.handled[index]
}

// appendEvent numbers event and adds it to the frame.
func (s *State) appendEvent(event FrameEvent) {
	s.serial++
	event.serial = s.serial
	s.events = append(s.events, event)
	s.handled = append(s.handled, false)
	s.unhandled = nil
}

func (s *State) KeyPressed(key sdl.Keycode) bool {
	return s.KeyPressCount(key) != 0
}

// KeyPressCount returns the number of unconsumed key-down events for key in
// the current frame, repeats included.
func (s *State) KeyPressCount(key sdl.Keycode) int {
	count := 0
	for _, event := range s.Events() {
		if event.Kind == FrameEventKey && event.Key == key {
			count++
		}
	}
	return count
}

// Handle applies event and reports whether to quit or redraw. Window lifecycle
// policy remains with the runtime.
func (s *State) Handle(event *sdl.Event) (quit, dirty bool) {
	switch event.Type {
	case sdl.EVENT_QUIT:
		return true, false
	case sdl.EVENT_WINDOW_MOUSE_LEAVE:
		dirty = s.hovered != "" || (s.down && s.armed != "") || s.secondaryArmed != "" || s.middleArmed != ""
		s.pointer = claygo.Vector2{X: -1, Y: -1}
		s.pointerKnown = false
		s.hovered = ""
		s.secondaryArmed = ""
		s.middleArmed = ""
	case sdl.EVENT_WINDOW_FOCUS_LOST:
		// Focus loss must redraw so applications can clear transient UI.
		dirty = true
		s.focusLost = true
		s.focusing.windowBlurred = true
		s.composition = ""
		s.mod = sdl.KMOD_NONE
	case sdl.EVENT_WINDOW_FOCUS_GAINED:
		dirty = dirty || s.focusing.windowBlurred
		s.focusing.windowBlurred = false
		// Key-down events may occur while another window has focus, so refresh
		// modifiers before the next click.
		if s.readModifiers != nil {
			s.mod = s.readModifiers()
		}
	case sdl.EVENT_MOUSE_MOTION:
		motion := event.MouseMotionEvent()
		next := s.movePointer(motion.X, motion.Y, s.down)
		s.recordClickTravel()
		// Active drags and pointer-anchored UI redraw even when hover is unchanged.
		dirty = next != s.hovered || (s.down && s.armed != "") || s.followPointer
		s.hovered = next
	case sdl.EVENT_MOUSE_BUTTON_DOWN:
		button := event.MouseButtonEvent()
		if s.readModifiers != nil {
			s.mod = s.readModifiers()
		}
		pointerDown := s.down || button.Button == uint8(sdl.BUTTON_LEFT)
		next := s.movePointer(button.X, button.Y, pointerDown)
		dirty = next != s.hovered
		s.hovered = next
		if button.Button == uint8(sdl.BUTTON_LEFT) {
			s.down = true
			s.armed = next
			s.armedMod = s.mod
			s.focusing.press(next)
			if s.pressStarted == next {
				s.pressesBegun++
			} else {
				s.pressesBegun = 1
			}
			s.pressStarted = next
			s.pressClicks = int(button.Clicks)
			s.pressMod = s.mod
			s.pressAt = s.pointer
			s.pressPoint = claygo.Vector2{X: button.X, Y: button.Y}
			s.pressScaleX, s.pressScaleY = usableScale(s.scaleX), usableScale(s.scaleY)
			s.clickTravelledSquared = 0
			dirty = dirty || next != ""
		} else if button.Button == uint8(sdl.BUTTON_RIGHT) {
			s.secondaryArmed = next
			if next != "" {
				s.secondaryPressed, s.secondaryPressAt = next, s.pointer
			}
			dirty = dirty || next != ""
		} else if button.Button == uint8(sdl.BUTTON_MIDDLE) {
			s.middleArmed, s.middlePressAt = next, s.pointer
			dirty = dirty || next != ""
		}
	case sdl.EVENT_MOUSE_BUTTON_UP:
		button := event.MouseButtonEvent()
		pointerDown := s.down && button.Button != uint8(sdl.BUTTON_LEFT)
		next := s.movePointer(button.X, button.Y, pointerDown)
		dirty = next != s.hovered
		s.hovered = next
		if button.Button == uint8(sdl.BUTTON_LEFT) {
			wasPressed := s.down && s.armed != ""
			s.recordClickTravel()
			if wasPressed {
				// A press that began in an earlier frame was held through
				// the frame's end, which cleared pressStarted.
				s.releases = append(s.releases, release{
					id: s.armed, at: s.pointer, from: s.pressAt, began: s.pressStarted == s.armed, mod: s.armedMod, clicks: s.pressClicks,
				})
			}
			if s.armed != "" && s.armed == next {
				s.clicked = next
				s.clickedMod = s.armedMod
				s.clickCount = int(button.Clicks)
			}
			s.down = false
			s.armed = ""
			s.armedMod = sdl.KMOD_NONE
			dirty = dirty || wasPressed || s.clicked != ""
		} else if button.Button == uint8(sdl.BUTTON_RIGHT) {
			wasPressed := s.secondaryArmed != ""
			if s.secondaryArmed != "" && s.secondaryArmed == next {
				s.secondaryClicked, s.secondaryAt = next, s.pointer
			}
			if next != "" {
				s.secondaryReleased = next
			}
			s.secondaryArmed = ""
			dirty = dirty || wasPressed || next != ""
		} else if button.Button == uint8(sdl.BUTTON_MIDDLE) {
			wasPressed := s.middleArmed != ""
			if s.middleArmed != "" && s.middleArmed == next {
				s.middleClicked, s.middleAt = next, s.pointer
				// A middle click pastes into a field, which takes focus to
				// be typed in next, as a press does; elsewhere it leaves
				// focus alone.
				s.focusing.pasteInto(next)
			}
			s.middleArmed = ""
			dirty = dirty || wasPressed || s.middleClicked != ""
		}
	case sdl.EVENT_MOUSE_WHEEL:
		wheel := event.MouseWheelEvent()
		x, y := normalizedWheel(wheel.X, wheel.Y, wheel.Direction)
		s.scroll.X += x
		s.scroll.Y += y
		next := s.movePointer(wheel.MouseX, wheel.MouseY, s.down)
		s.recordClickTravel()
		dirty = x != 0 || y != 0 || next != s.hovered
		s.hovered = next
	case sdl.EVENT_TEXT_INPUT:
		text := event.TextInputEvent().Text
		s.text += text
		// SDL sends the text a key types right after the key. Text that
		// follows a shortcut, or ends a composition, is the input method's.
		var typedBy uint64
		if last := len(s.events) - 1; last >= 0 && s.composition == "" && typesText(s.events[last]) {
			typedBy = s.events[last].serial
		}
		s.appendEvent(FrameEvent{Kind: FrameEventText, Text: text, typedBy: typedBy})
		s.composition = ""
		dirty = s.text != ""
	case sdl.EVENT_TEXT_EDITING:
		s.composition = event.TextEditingEvent().Text
		dirty = true
	case sdl.EVENT_KEY_DOWN:
		keyboard := event.KeyboardEvent()
		// A key reaches only the window that has the keyboard, so one
		// arriving settles that whatever focus event went missing.
		s.focusing.windowBlurred = false
		s.mod = keyboard.Mod
		s.appendEvent(FrameEvent{
			Kind: FrameEventKey, Key: keyboard.Key, Mod: keyboard.Mod, Repeat: keyboard.Repeat,
		})
		dirty = true
	case sdl.EVENT_KEY_UP:
		s.mod = event.KeyboardEvent().Mod
	}
	return false, dirty
}

func (s *State) recordClickTravel() {
	if !s.down || s.armed == "" {
		return
	}
	// Travel is measured in the layout units of the press, so a scale change
	// during a drag neither shrinks nor stretches the distance already moved.
	dx := (s.surfacePointer.X - s.pressPoint.X) / s.pressScaleX
	dy := (s.surfacePointer.Y - s.pressPoint.Y) / s.pressScaleY
	s.clickTravelledSquared = max(s.clickTravelledSquared, dx*dx+dy*dy)
}

func normalizedWheel(x, y float32, direction sdl.MouseWheelDirection) (float32, float32) {
	if direction == sdl.MOUSEWHEEL_FLIPPED {
		return -x, -y
	}
	return x, y
}

// hit returns the last registered target under the pointer after Clay applies clipping.
func (s *State) hit() string {
	if s.clay == nil {
		return ""
	}
	for i := len(s.interactiveIDs) - 1; i >= 0; i-- {
		id := s.interactiveIDs[i]
		if s.clay.PointerOver(claygo.GetElementID(id)) && s.pointerWithinClips(i) {
			return id
		}
	}
	return ""
}

// Explicit input scopes can refer to boxes outside Clay's native clip ancestry.
// Enforce each scope at the point being hit, including partially visible targets.
func (s *State) pointerWithinClips(index int) bool {
	for _, scope := range s.interactiveClips[index] {
		if !scope.Horizontal && !scope.Vertical {
			continue
		}
		data := s.clay.GetElementData(scope.ElementID)
		if !data.Found || !scope.Contains(data.BoundingBox, s.pointer) {
			return false
		}
	}
	return true
}
