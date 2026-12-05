package plugin

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A plugin's $ was Bun's own, so a command it ran wrote its stdout to the
// host's stdout, which is magpie's one JSON message a line: the line was
// read as a bad message and dropped, or a fetch's answer was swallowed
// (the report's plugin-1). A plugin signing in with its vendor's CLI runs
// commands this way. The $ magpie hands a plugin now runs them in
// plugin-work with the proxy, quieted, and the command's own output stays
// captured (testdata/dollar runs echo, pwd and echo $DOLLAR_TEST_ENV).
func TestDollarShellKeepsItsOutputOffTheProtocol(t *testing.T) {
	sandbox(t)
	bun := os.Getenv("MAGPIE_BUN")
	js, err := hostFile()
	if err != nil {
		t.Fatal(err)
	}
	fixture, _ := filepath.Abs("testdata/dollar/index.js")
	work := t.TempDir()
	own := t.TempDir()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bun, "run", js)
	cmd.Dir = work
	// the host takes its RPC over a loopback socket, as magpie starts it:
	// its stdin is not the channel (hostRPC in host.go)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	const token = "dollar-test-token"
	cmd.Env = append(os.Environ(), "DOLLAR_TEST_ENV=dollar-env", "DOLLAR_OWN_CWD="+own,
		"MAGPIE_RPC_ADDR="+ln.Addr().String(), "MAGPIE_RPC_TOKEN="+token)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	type accepted struct {
		c   net.Conn
		err error
	}
	conns := make(chan accepted, 1)
	go func() {
		c, err := ln.Accept()
		conns <- accepted{c, err}
	}()
	var conn net.Conn
	select {
	case a := <-conns:
		if a.err != nil {
			t.Fatal(a.err)
		}
		conn = a.c
	case <-ctx.Done():
		t.Fatal("the host didn't connect to its RPC channel")
	}
	// the token line first, as host.js sends it
	hello, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || strings.TrimSpace(hello) != token {
		t.Fatalf("the host's RPC token %q: %v", strings.TrimSpace(hello), err)
	}
	defer func() {
		_ = conn.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()
	go io.Copy(io.Discard, stderr)

	type wireLine struct {
		text string
		err  error
	}
	lines := make(chan wireLine)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			lines <- wireLine{text: sc.Text()}
		}
		if err := sc.Err(); err != nil {
			lines <- wireLine{err: err}
		}
	}()
	next := func() wireLine {
		select {
		case l := <-lines:
			return l
		case <-ended:
			return wireLine{err: io.ErrUnexpectedEOF}
		case <-ctx.Done():
			return wireLine{err: ctx.Err()}
		}
	}
	// stray is every line that was not an answer: a command's stdout, if it
	// reached the protocol, is one of them.
	var stray []string
	readReply := func(id int64) json.RawMessage {
		for {
			l := next()
			if l.err != nil {
				t.Fatalf("reading the host: %v", l.err)
			}
			var m struct {
				ID     int64           `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal([]byte(l.text), &m) == nil && m.ID == id {
				if m.Error != nil {
					t.Fatalf("the host answered %d: %s", id, m.Error.Message)
				}
				return m.Result
			}
			stray = append(stray, l.text)
		}
	}
	// leak fails when a command's stdout came down the protocol.
	leak := func() {
		t.Helper()
		for _, line := range stray {
			if strings.Contains(line, "subprocess-stdout") {
				t.Fatalf("a command's stdout reached the host's protocol: %q", line)
			}
		}
	}

	init, _ := json.Marshal(map[string]any{
		"id": 1, "method": "init",
		"params": map[string]any{
			"authPath":   filepath.Join(work, "plugin-auth.json"),
			"directory":  work,
			"config":     map[string]any{},
			"plugins":    []map[string]any{{"spec": "dollar", "target": fixture}},
			"loadMillis": 10000,
			"listMillis": 10000,
		},
	})
	if _, err := fmt.Fprintf(conn, "%s\n", init); err != nil {
		t.Fatal(err)
	}
	res := readReply(1)
	var loaded struct {
		Plugins []Loaded `json:"plugins"`
	}
	if err := json.Unmarshal(res, &loaded); err != nil {
		t.Fatal(err)
	}
	if len(loaded.Plugins) != 1 || loaded.Plugins[0].Error != "" {
		t.Fatalf("the dollar plugin loaded as %+v", loaded.Plugins)
	}
	leak()

	req, _ := json.Marshal(map[string]any{
		"id": 2, "method": "authorize",
		"params": map[string]any{"provider": "dollarco", "method": 0},
	})
	if _, err := fmt.Fprintf(conn, "%s\n", req); err != nil {
		t.Fatal(err)
	}
	res = readReply(2)
	var a struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(res, &a); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(a.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if said, want := q.Get("said"), `{"dollar":"subprocess-stdout"}`; said != want {
		t.Errorf("the command said %q, want %q (its output stays captured)", said, want)
	}
	if got, want := q.Get("env"), "dollar-env"; got != want {
		t.Errorf("the command's environment has DOLLAR_TEST_ENV=%q, want %q", got, want)
	}
	want := filepath.Join(work, "plugin-work")
	got := q.Get("cwd")
	same := func(a, b string) bool {
		ea, _ := filepath.EvalSymlinks(a)
		eb, _ := filepath.EvalSymlinks(b)
		return ea != "" && eb != "" && strings.EqualFold(filepath.Clean(ea), filepath.Clean(eb))
	}
	if !same(got, want) {
		t.Errorf("the command ran in %q, want the plugin's folder %q", got, want)
	}
	if got := q.Get("own"); !same(got, own) {
		t.Errorf("a command the plugin gave %q as its folder ran in %q", own, got)
	}
	// the shell's own helpers answer through the wrapper too: a proxy may
	// not give another value for a non-configurable property, so returning
	// one made $.escape and $.braces throw a TypeError
	if got := q.Get("esc"); strings.HasPrefix(got, "failed:") || !strings.Contains(got, "a b") {
		t.Errorf("$.escape through the guarded shell: %q", got)
	}
	if got := q.Get("bra"); strings.HasPrefix(got, "failed:") || !strings.Contains(got, "a b") {
		t.Errorf("$.braces through the guarded shell: %q", got)
	}

	// A leaked line may come down the stream after the answer it raced:
	// close the host's RPC channel, read what is left, then decide.
	_ = conn.Close()
	for {
		select {
		case l := <-lines:
			stray = append(stray, l.text)
		case <-ended:
			leak()
			return
		case <-ctx.Done():
			t.Fatal("the host did not exit after its stdin closed")
		}
	}
}
