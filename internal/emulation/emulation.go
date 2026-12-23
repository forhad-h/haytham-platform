// Package emulation drives a range's Caldera server (Plan 15): it installs Sandcat agents into the
// scenario's agent hosts and starts and reads operations through Caldera's REST API.
//
// Both go through the Kubernetes exec API rather than the network: agents are installed by running a
// short script inside each agent host's container, and API calls run a few lines of Python inside the
// Caldera container against localhost with the run's red API key. So the orchestrator needs no network
// path into the range, and the range's policies stay closed.
package emulation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"

	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// ErrNoEmulation is returned for ranges whose scenario has no emulation or whose Caldera is not running.
var ErrNoEmulation = errors.New("this range has no running Caldera server")

// Execer runs a command in a container and returns its output.
type Execer interface {
	Exec(ctx context.Context, ns, pod, container string, cmd []string, stdin []byte) (stdout, stderr []byte, err error)
	RunningPod(ctx context.Context, ns, host string) (string, error)
}

// Kube implements Execer with the Kubernetes exec API.
type Kube struct {
	Client kubernetes.Interface
	Config *rest.Config
}

// RunningPod implements Execer: the running pod of host in ns.
func (k *Kube) RunningPod(ctx context.Context, ns, host string) (string, error) {
	pods, err := k.Client.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{LabelSelector: rangeprov.LabelHost + "=" + host})
	if err != nil {
		return "", err
	}
	for _, p := range pods.Items {
		if p.Status.Phase == corev1.PodRunning && p.DeletionTimestamp == nil {
			return p.Name, nil
		}
	}
	return "", fmt.Errorf("host %s has no running pod", host)
}

// Exec implements Execer.
func (k *Kube) Exec(ctx context.Context, ns, pod, container string, cmd []string, stdin []byte) ([]byte, []byte, error) {
	req := k.Client.CoreV1().RESTClient().Post().Resource("pods").Namespace(ns).Name(pod).SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: container, Command: cmd, Stdin: stdin != nil, Stdout: true, Stderr: true,
		}, scheme.ParameterCodec)
	ws, err := remotecommand.NewWebSocketExecutor(k.Config, "GET", req.URL().String())
	if err != nil {
		return nil, nil, err
	}
	spdy, err := remotecommand.NewSPDYExecutor(k.Config, "POST", req.URL())
	if err != nil {
		return nil, nil, err
	}
	exec, err := remotecommand.NewFallbackExecutor(ws, spdy, httpstream.IsUpgradeFailure)
	if err != nil {
		return nil, nil, err
	}
	var out, errOut bytes.Buffer
	opts := remotecommand.StreamOptions{Stdout: &out, Stderr: &errOut}
	if stdin != nil {
		opts.Stdin = bytes.NewReader(stdin)
	}
	err = exec.StreamWithContext(ctx, opts)
	return out.Bytes(), errOut.Bytes(), err
}

// installScript downloads the Sandcat agent from the range's Caldera and starts it detached, with curl
// or wget, whichever the host has.
const installScript = `set -e
cd /tmp
U=http://caldera:8888
# Caldera compiles the agent on the first request, which can take a while and can drop the connection
# part way, so download with retries and a generous timeout, then check the file is a real binary.
dl() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsS --retry 5 --retry-all-errors --retry-delay 5 --max-time 300 \
      -X POST -H "file:sandcat.go" -H "platform:linux" "$U/file/download" -o sandcat
  elif command -v wget >/dev/null 2>&1; then
    wget -q --tries=5 --timeout=300 --header="file:sandcat.go" --header="platform:linux" \
      --post-data="" -O sandcat "$U/file/download"
  else
    echo "neither curl nor wget is available" >&2; return 3
  fi
}
for try in 1 2 3; do
  rm -f sandcat
  if dl && [ -s sandcat ]; then break; fi
  echo "download attempt $try failed (rc for the tool above), size $(wc -c < sandcat 2>/dev/null || echo 0)" >&2
  sleep 5
done
[ -s sandcat ] || { echo "sandcat did not download or was empty" >&2; exit 4; }
head -c 4 sandcat | od -An -tx1 | grep -q "7f 45 4c 46" || { echo "downloaded file is not an ELF binary:" >&2; head -c 200 sandcat >&2; exit 5; }
chmod +x sandcat
if command -v setsid >/dev/null 2>&1; then
  setsid ./sandcat -server "$U" -group red </dev/null >/tmp/sandcat.log 2>&1 &
else
  nohup ./sandcat -server "$U" -group red </dev/null >/tmp/sandcat.log 2>&1 &
fi
echo started`

// apiScript calls Caldera's REST API on localhost with the run's red API key.
const apiScript = `
import os, sys, urllib.request, urllib.error
body = sys.stdin.buffer.read() if sys.argv[1] != "GET" else None
req = urllib.request.Request("http://127.0.0.1:8888" + sys.argv[2], data=body or None, method=sys.argv[1],
                             headers={"KEY": os.environ["CALDERA_RED_KEY"], "Content-Type": "application/json"})
try:
    sys.stdout.buffer.write(urllib.request.urlopen(req, timeout=30).read())
except urllib.error.HTTPError as e:
    sys.stderr.write("HTTP %d: %s" % (e.code, e.read()[:500].decode(errors="replace")))
    sys.exit(2)
`

// decodeJSON unmarshals a Caldera API response. It trims anything the exec stream may have put before
// the JSON (a stray warning line), and on failure includes a snippet of the body so the cause is visible.
func decodeJSON(b []byte, v any, what string) error {
	trimmed := bytes.TrimLeft(b, " \t\r\n")
	if i := bytes.IndexAny(trimmed, "[{"); i > 0 {
		trimmed = trimmed[i:]
	}
	if err := json.Unmarshal(trimmed, v); err != nil {
		snippet := b
		if len(snippet) > 200 {
			snippet = snippet[:200]
		}
		return fmt.Errorf("caldera %s: %w (body: %q)", what, err, snippet)
	}
	return nil
}

// Caldera drives Caldera servers in ranges.
type Caldera struct {
	Exec Execer
}

// Install is the outcome of installing an agent into one host.
type Install struct {
	Host  string `json:"host"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// InstallAgents installs and starts a Sandcat agent in every agent host of sc.
func (c *Caldera) InstallAgents(ctx context.Context, ns string, sc scenario.Scenario) ([]Install, error) {
	if sc.Emulation == nil {
		return nil, ErrNoEmulation
	}
	if _, err := c.Exec.RunningPod(ctx, ns, scenario.CalderaHost); err != nil {
		return nil, ErrNoEmulation
	}
	out := make([]Install, 0, len(sc.Emulation.Agents))
	for _, host := range sc.Emulation.Agents {
		in := Install{Host: host}
		pod, err := c.Exec.RunningPod(ctx, ns, host)
		if err == nil {
			var stderr []byte
			_, stderr, err = c.Exec.Exec(ctx, ns, pod, host, []string{"sh", "-c", installScript}, nil)
			if err != nil && len(stderr) > 0 {
				err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(stderr)))
			}
		}
		if err != nil {
			in.Error = err.Error()
		} else {
			in.OK = true
		}
		out = append(out, in)
	}
	return out, nil
}

func (c *Caldera) call(ctx context.Context, ns, method, path string, body any) ([]byte, error) {
	pod, err := c.Exec.RunningPod(ctx, ns, scenario.CalderaHost)
	if err != nil {
		return nil, ErrNoEmulation
	}
	var in []byte
	if method != http.MethodGet {
		if in, err = json.Marshal(body); err != nil {
			return nil, err
		}
	} else {
		in = []byte{}
	}
	out, stderr, err := c.Exec.Exec(ctx, ns, pod, scenario.CalderaHost, []string{"python3", "-c", apiScript, method, path}, in)
	if err != nil {
		return nil, fmt.Errorf("caldera %s %s: %w: %s", method, path, err, strings.TrimSpace(string(stderr)))
	}
	return out, nil
}

// Agent is a Sandcat agent that has checked in.
type Agent struct {
	Paw      string    `json:"paw"`
	Host     string    `json:"host"`
	Group    string    `json:"group"`
	Platform string    `json:"platform"`
	LastSeen time.Time `json:"last_seen"`
	Trusted  bool      `json:"trusted"`
}

// Agents lists the agents that have checked in.
func (c *Caldera) Agents(ctx context.Context, ns string) ([]Agent, error) {
	b, err := c.call(ctx, ns, http.MethodGet, "/api/v2/agents", nil)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Paw      string `json:"paw"`
		Host     string `json:"host"`
		Group    string `json:"group"`
		Platform string `json:"platform"`
		LastSeen string `json:"last_seen"`
		Trusted  bool   `json:"trusted"`
	}
	if err := decodeJSON(b, &raw, "agents"); err != nil {
		return nil, err
	}
	out := make([]Agent, 0, len(raw))
	for _, a := range raw {
		seen, _ := time.Parse(time.RFC3339, a.LastSeen)
		out = append(out, Agent{Paw: a.Paw, Host: a.Host, Group: a.Group, Platform: a.Platform, LastSeen: seen, Trusted: a.Trusted})
	}
	return out, nil
}

// Adversary is a Caldera adversary profile.
type Adversary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Adversaries lists the server's adversary profiles, sorted by name.
func (c *Caldera) Adversaries(ctx context.Context, ns string) ([]Adversary, error) {
	b, err := c.call(ctx, ns, http.MethodGet, "/api/v2/adversaries", nil)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		ID          string `json:"adversary_id"`
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := decodeJSON(b, &raw, "adversaries"); err != nil {
		return nil, err
	}
	out := make([]Adversary, 0, len(raw))
	for _, a := range raw {
		out = append(out, Adversary(a))
	}
	slices.SortFunc(out, func(a, b Adversary) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// Operation is a Caldera operation and how far its chain of links has got.
type Operation struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	State     string `json:"state"`
	Adversary string `json:"adversary"`
	Links     int    `json:"links"`
	Succeeded int    `json:"succeeded"`
	Failed    int    `json:"failed"`
	Pending   int    `json:"pending"`
}

type rawOperation struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	State     string `json:"state"`
	Adversary struct {
		Name string `json:"name"`
	} `json:"adversary"`
	Chain []struct {
		Status int `json:"status"`
	} `json:"chain"`
}

func (r rawOperation) operation() Operation {
	op := Operation{ID: r.ID, Name: r.Name, State: r.State, Adversary: r.Adversary.Name, Links: len(r.Chain)}
	for _, l := range r.Chain {
		// Caldera link status: 0 success, positive values are errors and timeouts, negative values are
		// links that are queued, collected, discarded or untrusted.
		switch {
		case l.Status == 0:
			op.Succeeded++
		case l.Status > 0:
			op.Failed++
		default:
			op.Pending++
		}
	}
	return op
}

// Operations lists the server's operations.
func (c *Caldera) Operations(ctx context.Context, ns string) ([]Operation, error) {
	b, err := c.call(ctx, ns, http.MethodGet, "/api/v2/operations", nil)
	if err != nil {
		return nil, err
	}
	var raw []rawOperation
	if err := decodeJSON(b, &raw, "operations"); err != nil {
		return nil, err
	}
	out := make([]Operation, 0, len(raw))
	for _, r := range raw {
		out = append(out, r.operation())
	}
	return out, nil
}

// ErrUnknownAdversary is returned when no adversary has the given name or id.
var ErrUnknownAdversary = errors.New("unknown adversary")

// StartOperation starts the adversary (by name or id) against the range's red agents, with the atomic
// planner and the basic fact source, and closes the operation when the adversary is done.
func (c *Caldera) StartOperation(ctx context.Context, ns, adversary, name string) (Operation, error) {
	advs, err := c.Adversaries(ctx, ns)
	if err != nil {
		return Operation{}, err
	}
	i := slices.IndexFunc(advs, func(a Adversary) bool { return a.ID == adversary || strings.EqualFold(a.Name, adversary) })
	if i < 0 {
		return Operation{}, fmt.Errorf("%w %q", ErrUnknownAdversary, adversary)
	}
	planner, err := c.idByName(ctx, ns, "/api/v2/planners", "atomic")
	if err != nil {
		return Operation{}, err
	}
	source, err := c.idByName(ctx, ns, "/api/v2/sources", "basic")
	if err != nil {
		return Operation{}, err
	}
	if name == "" {
		name = advs[i].Name + " " + time.Now().UTC().Format("2006-01-02 15:04:05")
	}
	b, err := c.call(ctx, ns, http.MethodPost, "/api/v2/operations", map[string]any{
		"name":       name,
		"adversary":  map[string]string{"adversary_id": advs[i].ID},
		"group":      "red",
		"planner":    map[string]string{"id": planner},
		"source":     map[string]string{"id": source},
		"state":      "running",
		"auto_close": true,
		"jitter":     "2/4",
		"obfuscator": "plain-text",
		"visibility": 51,
	})
	if err != nil {
		return Operation{}, err
	}
	var raw rawOperation
	if err := decodeJSON(b, &raw, "operation"); err != nil {
		return Operation{}, err
	}
	return raw.operation(), nil
}

func (c *Caldera) idByName(ctx context.Context, ns, path, name string) (string, error) {
	b, err := c.call(ctx, ns, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}
	var items []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := decodeJSON(b, &items, path); err != nil {
		return "", err
	}
	for _, it := range items {
		if it.Name == name {
			return it.ID, nil
		}
	}
	return "", fmt.Errorf("caldera has no %s named %q", strings.TrimPrefix(path, "/api/v2/"), name)
}
