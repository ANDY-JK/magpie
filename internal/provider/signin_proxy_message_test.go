package provider

import (
	"errors"
	"strings"
	"testing"
)

// The account-risk audit: a token refresh that fails because the proxy
// can't be reached is not a signed-out account. It says so, and says
// nothing about signing in again — a sign-in without the proxy would come
// from another address, which the vendor reads as someone else.
func TestSignInFailureSaysAProxyIsDown(t *testing.T) {
	proxy := errors.New(`Post "https://oauth2.googleapis.com/token": proxyconnect tcp: dial tcp 127.0.0.1:10808: connectex: No connection could be made because the target machine actively refused it.`)
	msg := signInFailure("Gemini CLI", false, proxy).Error()
	for _, want := range []string{"couldn't renew its sign-in", "still signed in", "proxy"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the proxy failure doesn't say %q: %s", want, msg)
		}
	}
	for _, advice := range []string{"sign in again from magpie", "run gemini and sign in again"} {
		if strings.Contains(msg, advice) {
			t.Errorf("a dead proxy tells the user to %q: %s", advice, msg)
		}
	}

	// a real lapse is still a lapse
	lapse := signInFailure("Gemini CLI", false, errors.New("invalid_grant"))
	if !strings.Contains(lapse.Error(), "signed out") || !strings.Contains(lapse.Error(), "sign in again") {
		t.Errorf("a real lapse isn't said as one: %s", lapse)
	}
	// and a refresh that returned nothing is said as no token
	empty := signInFailure("Antigravity", true, nil)
	if !strings.Contains(empty.Error(), "no token") || !strings.Contains(empty.Error(), "run gemini and sign in again") {
		t.Errorf("an empty refresh: %s", empty)
	}
}
