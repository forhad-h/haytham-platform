// Command termcheck opens a run's browser terminal like the dashboard does, runs one command in the
// attacker box and waits for a marker in the output. The kind e2e uses it (Plan 07).
//
//	go run ./test/e2e/termcheck -api http://127.0.0.1:8080 -run <id> \
//	  -cmd 'curl -s -o /dev/null -w "HTTP:%{http_code}\n" http://dvwa/login.php' -want HTTP:200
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
	token := flag.String("token", os.Getenv("HAYTHAM_TOKEN"), "bearer token (empty when auth is off)")
	cmd := flag.String("cmd", "", "command to type")
	want := flag.String("want", "", "text the output must contain")
	timeout := flag.Duration("timeout", 2*time.Minute, "overall timeout")
	flag.Parse()
	if err := check(*api, *run, *token, *cmd, *want, *timeout); err != nil {
		fmt.Fprintln(os.Stderr, "termcheck:", err)
		os.Exit(1)
	}
	fmt.Println("termcheck: ok, saw", *want)
}

func check(api, run, token, cmd, want string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	protos := []string{"haytham.terminal.v1"}
	if token != "" {
		protos = append(protos, "bearer."+token)
	}
	url := "ws" + strings.TrimPrefix(api, "http") + "/v1/runs/" + run + "/terminal"
	conn, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: protos})
	if err != nil {
		if resp != nil {
			return fmt.Errorf("dial: %w (HTTP %d)", err, resp.StatusCode)
		}
		return fmt.Errorf("dial: %w", err)
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(1 << 20)
	if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":120,"rows":40}`)); err != nil {
		return err
	}
	if err := conn.Write(ctx, websocket.MessageBinary, []byte(cmd+"\n")); err != nil {
		return err
	}
	var out strings.Builder
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return fmt.Errorf("read: %w; output so far:\n%s", err, out.String())
		}
		out.Write(data)
		if strings.Contains(out.String(), want) {
			_ = conn.Write(ctx, websocket.MessageBinary, []byte("exit\n"))
			_ = conn.Close(websocket.StatusNormalClosure, "done")
			return nil
		}
	}
}
