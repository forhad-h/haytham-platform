package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"

	"github.com/coder/websocket"

	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/terminal"
)

// TerminalSubprotocol is the WebSocket subprotocol of /v1/runs/{id}/terminal. Binary frames carry
// terminal bytes both ways; text frames from the client carry JSON control messages:
// {"type":"resize","cols":120,"rows":40} or {"type":"input","data":"ls\n"}.
const TerminalSubprotocol = "haytham.terminal.v1"

// Terminal configures the in-browser terminal. Nil turns the endpoints off.
type Terminal struct {
	Exec  terminal.Executor
	Audit *terminal.Audit
}

type control struct {
	Type string `json:"type"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
	Data string `json:"data"`
}

// handleTerminal opens a shell in the run's attacker box for a trainee of the run's team or an
// instructor, and records the session.
func (s *Server) handleTerminal(w http.ResponseWriter, r *http.Request) {
	t := s.opts.Terminal
	if t == nil {
		writeError(w, http.StatusNotImplemented, "the terminal is not enabled on this orchestrator")
		return
	}
	run, ok := s.visibleRun(w, r)
	if !ok {
		return
	}
	if run.Status != store.StatusRunning {
		writeError(w, http.StatusConflict, "the run is "+string(run.Status)+"; a terminal needs a running range")
		return
	}
	pod, err := t.Exec.Attacker(r.Context(), run.Namespace)
	if errors.Is(err, terminal.ErrNoAttacker) {
		writeError(w, http.StatusConflict, err.Error())
		return
	} else if err != nil {
		s.internalError(w, err)
		return
	}

	opts := &websocket.AcceptOptions{Subprotocols: []string{TerminalSubprotocol}}
	if o := s.opts.CORSOrigin; o != "" {
		if u, err := url.Parse(o); err == nil {
			opts.OriginPatterns = []string{u.Host}
		}
	}
	conn, err := websocket.Accept(w, r, opts)
	if err != nil {
		return // Accept has answered
	}
	if conn.Subprotocol() != TerminalSubprotocol {
		_ = conn.Close(websocket.StatusPolicyViolation, "subprotocol "+TerminalSubprotocol+" required")
		return
	}
	p := principalFrom(r.Context())
	sess, err := t.Audit.Start(run.ID, p.User.Username, string(p.Role), pod)
	if err != nil {
		s.log.Error("open terminal audit log", "err", err)
		_ = conn.Close(websocket.StatusInternalError, "audit log unavailable")
		return
	}
	log := s.log.With("run", run.ID, "session", sess.ID, "user", p.User.Username)
	log.Info("terminal session started", "pod", pod)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stdinR, stdinW := io.Pipe()
	sizes := make(chan terminal.Size, 8)
	go func() {
		defer close(sizes)
		defer func() { _ = stdinW.Close() }()
		defer cancel()
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if typ == websocket.MessageText {
				var c control
				if json.Unmarshal(data, &c) != nil {
					continue
				}
				switch c.Type {
				case "resize":
					size := terminal.Size{Cols: c.Cols, Rows: c.Rows}
					sess.Resize(size)
					select {
					case sizes <- size:
					default:
					}
					continue
				case "input":
					data = []byte(c.Data)
				default:
					continue
				}
			}
			sess.Input(data)
			if _, err := stdinW.Write(data); err != nil {
				return
			}
		}
	}()

	err = t.Exec.Shell(ctx, run.Namespace, pod, stdinR, &wsWriter{ctx: ctx, conn: conn, sess: sess}, sizes)
	reason := "shell exited"
	if err != nil && ctx.Err() == nil {
		reason = "error: " + err.Error()
	} else if ctx.Err() != nil {
		reason = "client disconnected"
	}
	sess.End(reason)
	log.Info("terminal session ended", "reason", reason)
	_ = conn.Close(websocket.StatusNormalClosure, "session ended")
}

type wsWriter struct {
	ctx  context.Context
	conn *websocket.Conn
	sess *terminal.Session
}

func (w *wsWriter) Write(p []byte) (int, error) {
	if err := w.conn.Write(w.ctx, websocket.MessageBinary, p); err != nil {
		return 0, err
	}
	w.sess.OutputData(p)
	return len(p), nil
}

// visibleRun loads the {id} run if the caller may see it, answering the request otherwise.
func (s *Server) visibleRun(w http.ResponseWriter, r *http.Request) (store.Run, bool) {
	id, ok := parseID(w, r)
	if !ok {
		return store.Run{}, false
	}
	run, err := s.runs.Get(r.Context(), id)
	if err == nil && !principalFrom(r.Context()).CanSeeTeam(run.TeamID) {
		err = store.ErrNotFound
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "run not found")
		return store.Run{}, false
	case err != nil:
		s.internalError(w, err)
		return store.Run{}, false
	}
	return run, true
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	if s.opts.Terminal == nil {
		writeJSON(w, http.StatusOK, map[string]any{"sessions": []terminal.Summary{}})
		return
	}
	run, ok := s.visibleRun(w, r)
	if !ok {
		return
	}
	list, err := s.opts.Terminal.Audit.List(run.ID)
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": list})
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	run, ok := s.visibleRun(w, r)
	if !ok {
		return
	}
	sid, ok := pathUUID(w, r, "session")
	if !ok {
		return
	}
	if s.opts.Terminal == nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	events, err := s.opts.Terminal.Audit.Events(run.ID, sid)
	switch {
	case errors.Is(err, terminal.ErrNoSession):
		writeError(w, http.StatusNotFound, "session not found")
	case err != nil:
		s.internalError(w, err)
	default:
		notes, nerr := s.opts.Terminal.Audit.Annotations(run.ID, sid)
		if nerr != nil {
			s.internalError(w, nerr)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"events": events, "annotations": notes})
	}
}

// handleAnnotateSession pins an instructor note to a recorded session's timeline (Plan 25).
func (s *Server) handleAnnotateSession(w http.ResponseWriter, r *http.Request) {
	run, ok := s.visibleRun(w, r)
	if !ok {
		return
	}
	sid, ok := pathUUID(w, r, "session")
	if !ok {
		return
	}
	if s.opts.Terminal == nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	var req struct {
		AtMs int64  `json:"at_ms"`
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil || req.Text == "" {
		writeError(w, http.StatusBadRequest, `body must be {"at_ms": <offset>, "text": "<note>"}`)
		return
	}
	note, err := s.opts.Terminal.Audit.AddAnnotation(run.ID, sid, terminal.Annotation{
		AtMs: req.AtMs, Text: req.Text, Author: principalFrom(r.Context()).User.Username,
	})
	switch {
	case errors.Is(err, terminal.ErrNoSession):
		writeError(w, http.StatusNotFound, "session not found")
	case err != nil:
		s.internalError(w, err)
	default:
		writeJSON(w, http.StatusCreated, note)
	}
}
