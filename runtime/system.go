package runtime

import (
	"errors"
	"sync"

	"github.com/befabri/claygo-ui/input"
)

// SetTitle names the window after this frame, for a title that changes at
// run time; Options.Title is the first. A canvas surface has no title.
func (f *Frame) SetTitle(title string) { f.title = new(title) }

// PickFolder shows the system's folder picker after this frame, opened at
// start when it is not empty. done runs on the UI thread before the layout
// of a frame after the picker closes, with the chosen folder, or "" when
// it was cancelled, or the reason the picker could not be shown.
func (f *Frame) PickFolder(start string, done func(path string, err error)) {
	f.folderPicks = append(f.folderPicks, folderPick{start: start, done: done})
}

// folderPick is a picker a frame asked for.
type folderPick struct {
	start string
	done  func(path string, err error)
}

// pickedFolder is a picker's answer waiting for the UI thread.
type pickedFolder struct {
	path string
	err  error
	done func(path string, err error)
}

// systemRequests carries the system UI a session asked for: the cursor and
// title last applied, and the answers of pickers that closed, which can
// arrive on any thread.
type systemRequests struct {
	cursor input.Cursor
	title  string
	// rescaled is set when the display scale changes, for the cursor to
	// be shown again at the new scale.
	rescaled bool

	mu     sync.Mutex
	picked []pickedFolder
	// closed is set when the session ends; an answer after it is dropped.
	closed bool
	// wake asks the host for a pass of the event loop from any thread.
	wake func()
}

// answer queues a picker's answer for the UI thread and wakes it. It is
// safe to call from any thread, at most once per picker.
func (r *systemRequests) answer(pick folderPick, path string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.picked = append(r.picked, pickedFolder{path: path, err: err, done: pick.done})
	if r.wake != nil {
		r.wake()
	}
}

// close drops the answers still to come: a picker the system closes after
// the session has ended must not wake an event loop that is gone.
func (r *systemRequests) close() {
	r.mu.Lock()
	r.closed = true
	r.picked = nil
	r.mu.Unlock()
}

// deliver hands the answered pickers to their callbacks on the UI thread.
func (r *systemRequests) deliver() {
	r.mu.Lock()
	picked := r.picked
	r.picked = nil
	r.mu.Unlock()
	for _, answer := range picked {
		if answer.done != nil {
			answer.done(answer.path, answer.err)
		}
	}
}

// applySystem applies the cursor the frame's input asked for, its title,
// and its pickers on the UI thread after the frame is presented. Naming a
// canvas is a programming error, as resizing one is. A cursor or title the
// system refuses is not worth ending the application for: it is reported
// once, and not tried again until the frame asks for another.
func (s *session) applySystem(frame *Frame) error {
	if frame.title != nil && s.options.Surface == SurfaceCanvas {
		return errors.New("a canvas surface has no title")
	}
	if frame.title != nil && *frame.title != s.system.title {
		s.system.title = *frame.title
		if err := s.host.SetTitle(*frame.title); err != nil {
			s.warn("set window title: %v", err)
		}
	}
	if cursor := s.input.Cursor(); cursor != s.system.cursor || s.system.rescaled {
		s.system.cursor, s.system.rescaled = cursor, false
		if err := s.host.SetCursor(cursor); err != nil {
			s.warn("set cursor: %v", err)
		}
	}
	if frame.quit && len(frame.folderPicks) > 0 {
		s.warn("a frame that quits opened %d folder picker(s); they are not shown", len(frame.folderPicks))
		return nil
	}
	for _, pick := range frame.folderPicks {
		s.host.PickFolder(pick.start, func(path string, err error) { s.system.answer(pick, path, err) })
	}
	return nil
}
