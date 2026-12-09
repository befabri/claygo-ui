package runtime

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unsafe"

	"github.com/Zyko0/go-sdl3/sdl"
)

// RecordKind names the input event a Record carries.
type RecordKind string

// Record kinds.
const (
	RecordMotion  RecordKind = "motion"
	RecordButton  RecordKind = "button"
	RecordWheel   RecordKind = "wheel"
	RecordKey     RecordKind = "key"
	RecordText    RecordKind = "text"
	RecordEditing RecordKind = "editing"
	// RecordFocus is keyboard focus arriving (Down) or leaving.
	RecordFocus RecordKind = "focus"
	// RecordLeave is the pointer leaving the window.
	RecordLeave RecordKind = "leave"
)

// Record is one input event and its time since the recording started, in a
// form that survives serialization so a real session can be replayed on a
// virtual screen. Coordinates are window units, as SDL delivers them.
type Record struct {
	At   time.Duration `json:"at"`
	Kind RecordKind    `json:"kind"`
	// Down is the press half of a button or key, or focus arriving.
	Down bool    `json:"down,omitempty"`
	X    float32 `json:"x,omitempty"`
	Y    float32 `json:"y,omitempty"`
	// Button and Clicks describe a mouse button event.
	Button uint8 `json:"button,omitempty"`
	Clicks uint8 `json:"clicks,omitempty"`
	// WheelX and WheelY are wheel deltas; Flipped marks natural scrolling.
	WheelX  float32 `json:"wheelX,omitempty"`
	WheelY  float32 `json:"wheelY,omitempty"`
	Flipped bool    `json:"flipped,omitempty"`
	// Scancode, Key, Mod, and Repeat describe a key event.
	Scancode sdl.Scancode `json:"scancode,omitempty"`
	Key      sdl.Keycode  `json:"key,omitempty"`
	Mod      sdl.Keymod   `json:"mod,omitempty"`
	Repeat   bool         `json:"repeat,omitempty"`
	// Text is committed or composing text.
	Text string `json:"text,omitempty"`
	// Keys lists the keys SDL reported down as focus arrived. The keyboard
	// hold treats them as pressed elsewhere, so replay must seed it with the
	// same list rather than infer one from the events that follow.
	Keys []sdl.Scancode `json:"keys,omitempty"`
}

// recordOf converts an input event into a Record; other events report false.
// keys is the focus-entry snapshot and is kept only on focus arriving.
func recordOf(event *sdl.Event, at time.Duration, keys []sdl.Scancode) (Record, bool) {
	record := Record{At: at}
	switch event.Type {
	case sdl.EVENT_MOUSE_MOTION:
		motion := event.MouseMotionEvent()
		record.Kind, record.X, record.Y = RecordMotion, motion.X, motion.Y
	case sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.EVENT_MOUSE_BUTTON_UP:
		button := event.MouseButtonEvent()
		record.Kind, record.Down = RecordButton, event.Type == sdl.EVENT_MOUSE_BUTTON_DOWN
		record.Button, record.Clicks, record.X, record.Y = button.Button, button.Clicks, button.X, button.Y
	case sdl.EVENT_MOUSE_WHEEL:
		wheel := event.MouseWheelEvent()
		record.Kind, record.WheelX, record.WheelY = RecordWheel, wheel.X, wheel.Y
		record.Flipped, record.X, record.Y = wheel.Direction == sdl.MOUSEWHEEL_FLIPPED, wheel.MouseX, wheel.MouseY
	case sdl.EVENT_KEY_DOWN, sdl.EVENT_KEY_UP:
		keyboard := event.KeyboardEvent()
		record.Kind, record.Down = RecordKey, event.Type == sdl.EVENT_KEY_DOWN
		record.Scancode, record.Key, record.Mod, record.Repeat = keyboard.Scancode, keyboard.Key, keyboard.Mod, keyboard.Repeat
	case sdl.EVENT_TEXT_INPUT:
		record.Kind, record.Text = RecordText, event.TextInputEvent().Text
	case sdl.EVENT_TEXT_EDITING:
		record.Kind, record.Text = RecordEditing, event.TextEditingEvent().Text
	case sdl.EVENT_WINDOW_FOCUS_GAINED:
		record.Kind, record.Down, record.Keys = RecordFocus, true, slices.Clone(keys)
	case sdl.EVENT_WINDOW_FOCUS_LOST:
		record.Kind = RecordFocus
	case sdl.EVENT_WINDOW_MOUSE_LEAVE:
		record.Kind = RecordLeave
	default:
		return Record{}, false
	}
	return record, true
}

// rawTextEvent is SDL's wire layout for text input and editing events, whose
// text is a C string the event only points to.
type rawTextEvent struct {
	Type      sdl.EventType
	Reserved  uint32
	Timestamp uint64
	WindowID  sdl.WindowID
	Text      *byte
	Start     int32
	Length    int32
}

// eventBuffer holds an SDL event at 8-byte alignment. sdl.Event itself is
// only 4-byte aligned, while the wire layouts written into it carry 8-byte
// timestamps and pointers, which checkptr rejects on a misaligned address.
type eventBuffer struct {
	_     uint64
	event sdl.Event
}

// event rebuilds the SDL event. The returned bytes back a text event and must
// stay alive until the event has been handled.
func (r Record) event() (*sdl.Event, []byte) {
	event := &new(eventBuffer).event
	var keep []byte
	switch r.Kind {
	case RecordMotion:
		*(*sdl.MouseMotionEvent)(unsafe.Pointer(event)) = sdl.MouseMotionEvent{Type: sdl.EVENT_MOUSE_MOTION, X: r.X, Y: r.Y}
	case RecordButton:
		kind := sdl.EVENT_MOUSE_BUTTON_UP
		if r.Down {
			kind = sdl.EVENT_MOUSE_BUTTON_DOWN
		}
		*(*sdl.MouseButtonEvent)(unsafe.Pointer(event)) = sdl.MouseButtonEvent{
			Type: kind, Button: r.Button, Down: r.Down, Clicks: r.Clicks, X: r.X, Y: r.Y,
		}
	case RecordWheel:
		direction := sdl.MOUSEWHEEL_NORMAL
		if r.Flipped {
			direction = sdl.MOUSEWHEEL_FLIPPED
		}
		*(*sdl.MouseWheelEvent)(unsafe.Pointer(event)) = sdl.MouseWheelEvent{
			Type: sdl.EVENT_MOUSE_WHEEL, X: r.WheelX, Y: r.WheelY, Direction: direction, MouseX: r.X, MouseY: r.Y,
		}
	case RecordKey:
		kind := sdl.EVENT_KEY_UP
		if r.Down {
			kind = sdl.EVENT_KEY_DOWN
		}
		*(*sdl.KeyboardEvent)(unsafe.Pointer(event)) = sdl.KeyboardEvent{
			Type: kind, Scancode: r.Scancode, Key: r.Key, Mod: r.Mod, Down: r.Down, Repeat: r.Repeat,
		}
	case RecordText, RecordEditing:
		kind := sdl.EVENT_TEXT_INPUT
		if r.Kind == RecordEditing {
			kind = sdl.EVENT_TEXT_EDITING
		}
		keep = append([]byte(r.Text), 0)
		*(*rawTextEvent)(unsafe.Pointer(event)) = rawTextEvent{Type: kind, Text: &keep[0], Start: -1, Length: -1}
	case RecordFocus:
		event.Type = sdl.EVENT_WINDOW_FOCUS_LOST
		if r.Down {
			event.Type = sdl.EVENT_WINDOW_FOCUS_GAINED
		}
	case RecordLeave:
		event.Type = sdl.EVENT_WINDOW_MOUSE_LEAVE
	}
	return event, keep
}

// recorder writes input events as JSON lines. A nil recorder writes nothing.
type recorder struct {
	start   time.Time
	buffer  *bufio.Writer
	closer  io.Closer
	encoder *json.Encoder
	flush   bool
	err     error
}

func newRecorder(writer io.WriteCloser, start time.Time) *recorder {
	buffer := bufio.NewWriter(writer)
	return &recorder{start: start, buffer: buffer, closer: writer, encoder: json.NewEncoder(buffer)}
}

// recorderFromEnvironment opens the file named by CLAYGO_UI_INPUT_RECORD, or
// returns nil when recording is off.
func recorderFromEnvironment(start time.Time) (*recorder, error) {
	path := strings.TrimSpace(os.Getenv("CLAYGO_UI_INPUT_RECORD"))
	if path == "" {
		return nil, nil
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open input recording: %w", err)
	}
	recorder := newRecorder(file, start)
	recorder.flush = environmentEnabled("CLAYGO_UI_INPUT_RECORD_FLUSH")
	return recorder, nil
}

// write appends event; keys is the focus-entry snapshot for a focus-gained event.
func (r *recorder) write(event *sdl.Event, now time.Time, keys []sdl.Scancode) {
	if r == nil || r.err != nil {
		return
	}
	record, ok := recordOf(event, now.Sub(r.start), keys)
	if !ok {
		return
	}
	r.err = r.encoder.Encode(record)
	if r.err == nil && r.flush {
		r.err = r.buffer.Flush()
	}
}

func (r *recorder) close() error {
	if r == nil {
		return nil
	}
	err := r.err
	if flushErr := r.buffer.Flush(); err == nil {
		err = flushErr
	}
	if closeErr := r.closer.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("write input recording: %w", err)
	}
	return nil
}

// ReadRecords parses a recording written by CLAYGO_UI_INPUT_RECORD.
func ReadRecords(reader io.Reader) ([]Record, error) {
	var records []Record
	decoder := json.NewDecoder(reader)
	for {
		var record Record
		err := decoder.Decode(&record)
		if errors.Is(err, io.EOF) {
			return records, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read input recording: %w", err)
		}
		records = append(records, record)
	}
}
