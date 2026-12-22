// Package console reaches the graphical console of a range's VM hosts: it dials KubeVirt's VNC
// subresource with the orchestrator's credentials, so a browser only ever talks to the orchestrator
// (Plan 08).
package console

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/coder/websocket"
	"k8s.io/client-go/rest"
)

// VNC opens a raw VNC (RFB) stream to a VM instance.
type VNC interface {
	Dial(ctx context.Context, ns, vmi string) (io.ReadWriteCloser, error)
}

// KubeVirt dials /apis/subresources.kubevirt.io/v1/.../virtualmachineinstances/{vmi}/vnc.
type KubeVirt struct {
	base   *url.URL
	client *http.Client
}

// NewKubeVirt builds a VNC dialer from the orchestrator's cluster credentials.
func NewKubeVirt(cfg *rest.Config) (*KubeVirt, error) {
	c := rest.CopyConfig(cfg)
	c.NextProtos = []string{"http/1.1"} // WebSocket upgrades need HTTP/1.1
	client, err := rest.HTTPClientFor(c)
	if err != nil {
		return nil, err
	}
	base, err := url.Parse(strings.TrimSuffix(c.Host, "/"))
	if err != nil {
		return nil, err
	}
	return &KubeVirt{base: base, client: client}, nil
}

// Dial implements VNC.
func (k *KubeVirt) Dial(ctx context.Context, ns, vmi string) (io.ReadWriteCloser, error) {
	u := *k.base
	u.Path = fmt.Sprintf("%s/apis/subresources.kubevirt.io/v1/namespaces/%s/virtualmachineinstances/%s/vnc",
		strings.TrimSuffix(u.Path, "/"), url.PathEscape(ns), url.PathEscape(vmi))
	conn, resp, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{
		HTTPClient: k.client, Subprotocols: []string{"plain.kubevirt.io"},
	})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("dial vnc for %s/%s: %w", ns, vmi, err)
	}
	conn.SetReadLimit(-1)
	return websocket.NetConn(context.WithoutCancel(ctx), conn, websocket.MessageBinary), nil
}
