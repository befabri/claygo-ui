package runtime

import (
	"bytes"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
)

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

func TestRecordsRoundTripThroughEventsAndJSON(t *testing.T) {
	start := time.Unix(100, 0)
	records := []Record{
		{At: time.Millisecond, Kind: RecordMotion, X: 12.5, Y: 7},
		{At: 2 * time.Millisecond, Kind: RecordButton, Down: true, Button: 1, Clicks: 2, X: 3, Y: 4},
		{At: 3 * time.Millisecond, Kind: RecordButton, Button: 3, Clicks: 1, X: 3, Y: 4},
		{At: 4 * time.Millisecond, Kind: RecordWheel, WheelX: -1, WheelY: 2, Flipped: true, X: 9, Y: 8},
		{At: 5 * time.Millisecond, Kind: RecordKey, Down: true, Scancode: sdl.SCANCODE_ESCAPE, Key: sdl.K_ESCAPE, Mod: sdl.KMOD_LSHIFT, Repeat: true},
		{At: 6 * time.Millisecond, Kind: RecordKey, Scancode: sdl.SCANCODE_A, Key: sdl.K_A},
		{At: 7 * time.Millisecond, Kind: RecordText, Text: "héllo"},
		{At: 8 * time.Millisecond, Kind: RecordEditing, Text: "compos"},
		{At: 9 * time.Millisecond, Kind: RecordFocus, Down: true, Keys: []sdl.Scancode{sdl.SCANCODE_LGUI, sdl.SCANCODE_SPACE}},
		{At: 10 * time.Millisecond, Kind: RecordFocus},
		{At: 11 * time.Millisecond, Kind: RecordLeave},
		{At: 12 * time.Millisecond, Kind: RecordFocus, Down: true},
		{At: 13 * time.Millisecond, Kind: RecordKey, Down: true, Scancode: sdl.SCANCODE_ESCAPE, Key: sdl.K_ESCAPE},
	}
	var buffer bytes.Buffer
	writer := newRecorder(nopCloser{&buffer}, start)
	for _, record := range records {
		event, keep := record.event()
		// Keys travel beside the event, as the session knows them.
		writer.write(event, start.Add(record.At), record.Keys)
		_ = keep
	}
	if err := writer.close(); err != nil {
		t.Fatal(err)
	}
	decoded, err := ReadRecords(&buffer)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) != len(records) {
		t.Fatalf("decoded %d records, want %d", len(decoded), len(records))
	}
	for index, want := range records {
		if !reflect.DeepEqual(decoded[index], want) {
			t.Errorf("record %d = %+v, want %+v", index, decoded[index], want)
		}
	}
	user := sdl.Event{Type: sdl.EVENT_USER}
	if _, ok := recordOf(&user, 0, nil); ok {
		t.Error("a wake-up event was recorded")
	}
	if (*recorder)(nil).close() != nil {
		t.Error("closing a nil recorder failed")
	}
}

func TestRecorderCanFlushEachEvent(t *testing.T) {
	var buffer bytes.Buffer
	writer := newRecorder(nopCloser{&buffer}, time.Time{})
	writer.flush = true
	event, _ := (Record{Kind: RecordFocus, Down: true}).event()
	writer.write(event, time.Time{}, nil)
	records, err := ReadRecords(bytes.NewReader(buffer.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Kind != RecordFocus || !records[0].Down {
		t.Fatalf("flushed records = %+v", records)
	}
	if err := writer.close(); err != nil {
		t.Fatal(err)
	}
}
