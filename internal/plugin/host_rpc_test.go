package plugin

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"
)

// The host's RPC channel is a loopback socket that asks with the token
// magpie started the host with: anything else on the port (another program,
// a plugin's child that found it) is refused, so it cannot speak magpie's
// protocol.
func TestHostRPCChecksTheToken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	type result struct {
		c   net.Conn
		err error
	}
	accept := func() chan result {
		ch := make(chan result, 1)
		go func() {
			c, err := hostRPC(ctx, ln, "secret", make(chan struct{}))
			ch <- result{c, err}
		}()
		return ch
	}

	wrong, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(wrong, "not-the-token\n")
	if r := <-accept(); r.err == nil {
		r.c.Close()
		t.Fatal("hostRPC took a connection with the wrong token")
	}
	wrong.Close()

	right, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer right.Close()
	fmt.Fprint(right, "secret\n")
	r := <-accept()
	if r.err != nil {
		t.Fatalf("hostRPC refused the token it was started with: %v", r.err)
	}
	r.c.Close()
}
