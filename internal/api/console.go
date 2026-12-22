package api

import (
	"context"
	"io"
	"net/http"
	"net/url"

	"github.com/coder/websocket"

	"github.com/forhad-h/haytham-platform/internal/console"
	"github.com/forhad-h/haytham-platform/internal/store"
)

// ConsoleSubprotocol is the WebSocket subprotocol of /v1/runs/{id}/hosts/{host}/vnc: binary frames carry
// the VM's raw VNC (RFB) stream both ways, as noVNC expects.
const ConsoleSubprotocol = "haytham.vnc.v1"

// handleVNC proxies a VM host's VNC console for a trainee of the run's team or an instructor. Opening and
// closing a console are recorded in the same audit log as terminal sessions.
func (s *Server) handleVNC(w http.ResponseWriter, r *http.Request) {
	vnc := s.opts.VNC
	if vnc == nil {
		writeError(w, http.StatusNotImplemented, "VM consoles are not enabled on this orchestrator")
		return
	}
	run, ok := s.visibleRun(w, r)
	if !ok {
		return
	}
	host := r.PathValue("host")
	if !s.isVMHost(run, host) {
		writeError(w, http.StatusNotFound, "no vm host "+host+" in this run")
		return
	}
	if run.Status != store.StatusRunning {
		writeError(w, http.StatusConflict, "the run is "+string(run.Status)+"; a console needs a running range")
		return
	}
	upstream, err := vnc.Dial(r.Context(), run.Namespace, host)
	if err != nil {
		s.log.Warn("vnc dial", "run", run.ID, "host", host, "err", err)
		writeError(w, http.StatusBadGateway, "the VM console is not reachable yet")
		return
	}
	defer func() { _ = upstream.Close() }()

	opts := &websocket.AcceptOptions{Subprotocols: []string{ConsoleSubprotocol}}
	if o := s.opts.CORSOrigin; o != "" {
		if u, err := url.Parse(o); err == nil {
			opts.OriginPatterns = []string{u.Host}
		}
	}
	conn, err := websocket.Accept(w, r, opts)
	if err != nil {
		return
	}
	if conn.Subprotocol() != ConsoleSubprotocol {
		_ = conn.Close(websocket.StatusPolicyViolation, "subprotocol "+ConsoleSubprotocol+" required")
		return
	}
	conn.SetReadLimit(-1)
	p := principalFrom(r.Context())
	var sess interface {
		Output(int)
		End(string)
	} = noSession{}
	if s.opts.Terminal != nil {
		if ss, err := s.opts.Terminal.Audit.Start(run.ID, p.User.Username, string(p.Role), "vnc:"+host); err == nil {
			sess = ss
		}
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	browser := websocket.NetConn(ctx, conn, websocket.MessageBinary)
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(upstream, browser); done <- struct{}{} }()
	go func() { n, _ := io.Copy(browser, upstream); sess.Output(int(n)); done <- struct{}{} }()
	<-done
	sess.End("console closed")
	_ = conn.Close(websocket.StatusNormalClosure, "console closed")
}

type noSession struct{}

func (noSession) Output(int) {}
func (noSession) End(string) {}

func (s *Server) isVMHost(run store.Run, host string) bool {
	for _, sc := range s.runs.Scenarios() {
		if sc.Slug != run.ScenarioSlug {
			continue
		}
		for _, h := range sc.Hosts {
			if h.Name == host && h.IsVM() {
				return true
			}
		}
	}
	return false
}

var _ console.VNC = (*console.KubeVirt)(nil)
