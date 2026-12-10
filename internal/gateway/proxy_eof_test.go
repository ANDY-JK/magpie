package gateway

import (
	"net"
	"net/http"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A connection closed before the answer came is the vendor's failure; the
// same EOF through a proxy that is gone outright is the proxy's, so the
// chain stops asking every member through it.
func TestProxyClosedBeforeAnswer(t *testing.T) {
	eof := []byte(`Post "https://opencode.ai/zen/go/v1/messages": EOF`)
	dead := candidate{p: provider.Provider{ID: "dead", Proxy: "http://127.0.0.1:1"}}
	if !proxyClosedBeforeAnswer(dead, http.StatusBadGateway, eof, provider.Chat) {
		t.Fatal("an EOF through a proxy gone outright wasn't read as the proxy's")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	live := candidate{p: provider.Provider{ID: "live", Proxy: "http://" + ln.Addr().String()}}
	if proxyClosedBeforeAnswer(live, http.StatusBadGateway, eof, provider.Chat) {
		t.Fatal("an EOF was blamed on a proxy that answers")
	}

	direct := candidate{p: provider.Provider{ID: "direct", Proxy: "direct"}}
	if proxyClosedBeforeAnswer(direct, http.StatusBadGateway, eof, provider.Chat) {
		t.Fatal("a vendor's own EOF was blamed with no proxy")
	}
	if proxyClosedBeforeAnswer(dead, http.StatusBadGateway, []byte("upstream went wrong"), provider.Chat) {
		t.Fatal("a vendor's own answer was read as the proxy's")
	}
}
