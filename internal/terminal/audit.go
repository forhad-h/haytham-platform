package terminal

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Event is one line of a session's audit log.
type Event struct {
	Type     string    `json:"type"` // start, input, resize, end
	At       time.Time `json:"at"`
	Session  uuid.UUID `json:"session"`
	Run      uuid.UUID `json:"run,omitempty"`
	User     string    `json:"user,omitempty"`
	Role     string    `json:"role,omitempty"`
	Pod      string    `json:"pod,omitempty"`
	Data     string    `json:"data,omitempty"` // input bytes as typed
	Size     *Size     `json:"size,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	BytesIn  int64     `json:"bytes_in,omitempty"`
	BytesOut int64     `json:"bytes_out,omitempty"`
}

// Summary describes one recorded session.
type Summary struct {
	ID        uuid.UUID  `json:"id"`
	User      string     `json:"user"`
	Role      string     `json:"role"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	BytesIn   int64      `json:"bytes_in"`
	BytesOut  int64      `json:"bytes_out"`
}

// Audit keeps one JSON-lines file per session, named <run>_<session>.jsonl, under Dir. Everything a
// trainee types is recorded, and terminal output is recorded too (up to OutputCap per session) so the
// session can be replayed (Plan 25). Instructor annotations live in a sidecar <run>_<session>.notes.jsonl.
type Audit struct {
	Dir string
}

// OutputCap bounds how many bytes of terminal output one session stores for replay; beyond it output is
// still counted but not recorded, so a runaway process cannot fill the disk.
const OutputCap = 4 << 20

// Annotation is an instructor's note pinned to a moment on a session's timeline.
type Annotation struct {
	ID        uuid.UUID `json:"id"`
	AtMs      int64     `json:"at_ms"` // milliseconds from the session start
	Text      string    `json:"text"`
	Author    string    `json:"author,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// ErrNoSession is returned for an unknown session.
var ErrNoSession = errors.New("session not found")

// Session is an open audit log.
type Session struct {
	ID        uuid.UUID
	mu        sync.Mutex
	f         *os.File
	w         *bufio.Writer
	in        int64
	out       int64
	storedOut int64
	done      bool
}

// Start opens the log for a new session and writes its start event.
func (a *Audit) Start(run uuid.UUID, user, role, pod string) (*Session, error) {
	if err := os.MkdirAll(a.Dir, 0o750); err != nil {
		return nil, err
	}
	id := uuid.New()
	f, err := os.OpenFile(filepath.Join(a.Dir, run.String()+"_"+id.String()+".jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, err
	}
	s := &Session{ID: id, f: f, w: bufio.NewWriter(f)}
	s.write(Event{Type: "start", Run: run, User: user, Role: role, Pod: pod})
	return s, nil
}

func (s *Session) write(e Event) {
	e.At, e.Session = time.Now().UTC(), s.ID
	b, _ := json.Marshal(e)
	_, _ = s.w.Write(append(b, '\n'))
	_ = s.w.Flush()
}

// Input records what the user typed.
func (s *Session) Input(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return
	}
	s.in += int64(len(p))
	s.write(Event{Type: "input", Data: string(p)})
}

// Output counts bytes sent back to the user without storing them (used by the binary VNC console).
func (s *Session) Output(n int) {
	s.mu.Lock()
	s.out += int64(n)
	s.mu.Unlock()
}

// OutputData counts and records terminal output for replay, up to OutputCap bytes per session.
func (s *Session) OutputData(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return
	}
	s.out += int64(len(p))
	if s.storedOut >= OutputCap {
		return
	}
	s.storedOut += int64(len(p))
	s.write(Event{Type: "output", Data: string(p)})
}

// Resize records a terminal resize.
func (s *Session) Resize(size Size) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.done {
		s.write(Event{Type: "resize", Size: &size})
	}
}

// End writes the end event and closes the log.
func (s *Session) End(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return
	}
	s.done = true
	s.write(Event{Type: "end", Reason: reason, BytesIn: s.in, BytesOut: s.out})
	_ = s.f.Close()
}

// List summarises the sessions recorded for run, newest first.
func (a *Audit) List(run uuid.UUID) ([]Summary, error) {
	paths, err := filepath.Glob(filepath.Join(a.Dir, run.String()+"_*.jsonl"))
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	for _, p := range paths {
		events, err := readEvents(p)
		if err != nil || len(events) == 0 {
			continue
		}
		s := Summary{ID: events[0].Session, User: events[0].User, Role: events[0].Role, StartedAt: events[0].At}
		for _, e := range events {
			switch e.Type {
			case "input":
				s.BytesIn += int64(len(e.Data))
			case "end":
				at := e.At
				s.EndedAt, s.BytesOut = &at, e.BytesOut
			}
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	return out, nil
}

// Events returns one session's log.
func (a *Audit) Events(run, session uuid.UUID) ([]Event, error) {
	events, err := readEvents(filepath.Join(a.Dir, run.String()+"_"+session.String()+".jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoSession
	}
	return events, err
}

func (a *Audit) logPath(run, session uuid.UUID) string {
	return filepath.Join(a.Dir, run.String()+"_"+session.String()+".jsonl")
}

func (a *Audit) notesPath(run, session uuid.UUID) string {
	return filepath.Join(a.Dir, run.String()+"_"+session.String()+".notes.jsonl")
}

// AddAnnotation appends an instructor note to a recorded session's timeline. It returns ErrNoSession if
// the session was never recorded.
func (a *Audit) AddAnnotation(run, session uuid.UUID, note Annotation) (Annotation, error) {
	if _, err := os.Stat(a.logPath(run, session)); errors.Is(err, os.ErrNotExist) {
		return Annotation{}, ErrNoSession
	} else if err != nil {
		return Annotation{}, err
	}
	if note.ID == uuid.Nil {
		note.ID = uuid.New()
	}
	if note.CreatedAt.IsZero() {
		note.CreatedAt = time.Now().UTC()
	}
	if note.AtMs < 0 {
		note.AtMs = 0
	}
	f, err := os.OpenFile(a.notesPath(run, session), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return Annotation{}, err
	}
	defer func() { _ = f.Close() }()
	b, _ := json.Marshal(note)
	if _, err := f.Write(append(b, '\n')); err != nil {
		return Annotation{}, err
	}
	return note, nil
}

// Annotations returns a session's notes, oldest first by timeline position.
func (a *Audit) Annotations(run, session uuid.UUID) ([]Annotation, error) {
	f, err := os.Open(a.notesPath(run, session)) //nolint:gosec // path is built from parsed UUIDs
	if errors.Is(err, os.ErrNotExist) {
		return []Annotation{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	out := []Annotation{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var n Annotation
		if err := json.Unmarshal([]byte(line), &n); err != nil {
			return nil, fmt.Errorf("%s: %w", a.notesPath(run, session), err)
		}
		out = append(out, n)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].AtMs < out[j].AtMs })
	return out, sc.Err()
}

func readEvents(path string) ([]Event, error) {
	f, err := os.Open(path) //nolint:gosec // path is built from parsed UUIDs
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var out []Event
	sc := bufio.NewScanner(f)
	// A single recorded output event can be as large as the per-session cap, so the line buffer must
	// exceed it (JSON-escaped, plus slack).
	sc.Buffer(make([]byte, 64*1024), OutputCap+1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		out = append(out, e)
	}
	return out, sc.Err()
}
