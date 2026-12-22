// Command vnccheck opens a VM host's console through the orchestrator like noVNC does and checks that
// the VM answers with an RFB (VNC) protocol banner. The KubeVirt e2e uses it (Plan 08).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/coder/websocket"
)

func main() {
	api := flag.String("api", "http://127.0.0.1:8080", "orchestrator URL")
	run := flag.String("run", "", "run ID")
	host := flag.String("host", "", "vm host name")
	token := flag.String("token", os.Getenv("HAYTHAM_TOKEN"), "bearer token (empty when auth is off)")
	timeout := flag.Duration("timeout", time.Minute, "timeout")
	flag.Parse()

	if err := check(*api, *run, *host, *token, *timeout); err != nil {
		fmt.Fprintln(os.Stderr, "vnccheck:", err)
		os.Exit(1)
	}
}

func check(api, run, host, token string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	protos := []string{"haytham.vnc.v1"}
	if token != "" {
		protos = append(protos, "bearer."+token)
	}
	url := "ws" + strings.TrimPrefix(api, "http") + "/v1/runs/" + run + "/hosts/" + host + "/vnc"
	conn, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: protos})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	defer func() { _ = conn.CloseNow() }()
	_, banner, err := conn.Read(ctx)
	if err != nil || !strings.HasPrefix(string(banner), "RFB ") {
		return fmt.Errorf("expected an RFB banner, got %q (%w)", banner, err)
	}
	fmt.Printf("vnccheck: ok, VM console answered %q\n", strings.TrimSpace(string(banner)))
	return nil
}
