// Package terminal attaches a browser terminal to a range's attacker box through the Kubernetes exec
// API and keeps an audit log of every session (Plan 07).
package terminal

import (
	"context"
	"errors"
	"fmt"
	"io"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"

	"github.com/forhad-h/haytham-platform/internal/rangeprov"
)

// ErrNoAttacker is returned when a range has no running attacker box.
var ErrNoAttacker = errors.New("the range has no running attacker box")

// Size is a terminal size in character cells.
type Size struct {
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

// Shell is what a session runs: bash when the image has it, otherwise sh.
var Shell = []string{"/bin/sh", "-c", "if command -v bash >/dev/null; then exec bash -l; else exec sh -l; fi"}

// Executor runs an interactive shell in a range's attacker box.
type Executor interface {
	// Attacker returns the name of the running attacker pod in namespace ns.
	Attacker(ctx context.Context, ns string) (string, error)
	// Shell runs Shell in pod with a TTY until it exits or ctx ends.
	Shell(ctx context.Context, ns, pod string, stdin io.Reader, stdout io.Writer, sizes <-chan Size) error
}

// Kube implements Executor with the Kubernetes exec API, over WebSocket with a SPDY fallback.
type Kube struct {
	Client kubernetes.Interface
	Config *rest.Config
}

// Attacker implements Executor.
func (k *Kube) Attacker(ctx context.Context, ns string) (string, error) {
	pods, err := k.Client.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{LabelSelector: rangeprov.LabelHost + "=" + rangeprov.AttackerHost})
	if err != nil {
		return "", err
	}
	for _, p := range pods.Items {
		if p.Status.Phase == corev1.PodRunning && p.DeletionTimestamp == nil {
			return p.Name, nil
		}
	}
	return "", ErrNoAttacker
}

// Shell implements Executor.
func (k *Kube) Shell(ctx context.Context, ns, pod string, stdin io.Reader, stdout io.Writer, sizes <-chan Size) error {
	req := k.Client.CoreV1().RESTClient().Post().Resource("pods").Namespace(ns).Name(pod).SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: rangeprov.AttackerHost, Command: Shell, Stdin: true, Stdout: true, TTY: true,
		}, scheme.ParameterCodec)
	ws, err := remotecommand.NewWebSocketExecutor(k.Config, "GET", req.URL().String())
	if err != nil {
		return fmt.Errorf("websocket executor: %w", err)
	}
	spdy, err := remotecommand.NewSPDYExecutor(k.Config, "POST", req.URL())
	if err != nil {
		return fmt.Errorf("spdy executor: %w", err)
	}
	exec, err := remotecommand.NewFallbackExecutor(ws, spdy, httpstream.IsUpgradeFailure)
	if err != nil {
		return err
	}
	return exec.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdin: stdin, Stdout: stdout, Tty: true, TerminalSizeQueue: sizeQueue(sizes),
	})
}

type sizeQueue <-chan Size

func (q sizeQueue) Next() *remotecommand.TerminalSize {
	s, ok := <-q
	if !ok {
		return nil
	}
	return &remotecommand.TerminalSize{Width: s.Cols, Height: s.Rows}
}
