package gateway

import "testing"

// A vendor that banned the account says it in its own words: Croli's
// "User has been banned" is the account's, not the request's, and it rests
// as restricted until someone lifts it — read as a plain 403 it was asked
// again on every request, minutes apart, and every group request paid it.
func TestBannedAccountIsRestricted(t *testing.T) {
	for _, body := range []string{
		`{"error":{"message":"Croli 免费模型 Croli Free Models: User has been banned (request id: 20261208054653)"}}`,
		`{"message":"your account has been banned"}`,
		`{"error":{"message":"该账号已被封禁"}}`,
	} {
		if why := failure(403, []byte(body)); why != failRestricted {
			t.Errorf("%s: %s, want %s", body, why, failRestricted)
		}
	}
	if why := failure(403, []byte(`{"error":{"message":"this key cannot use this model"}}`)); why == failRestricted {
		t.Errorf("a plain 403 read as a ban: %s", why)
	}
}

// A model the vendor has no endpoint for rests as one its plan doesn't
// serve: Numes' "No endpoints found for …" and a relay's "no available
// channel" were read as plain failures, so every group request asked them
// again.
func TestNoEndpointModelIsUnserved(t *testing.T) {
	for _, w := range []struct {
		status int
		body   string
	}{
		{404, `{"error":{"message":"Numes: No endpoints found for dealignai/deepseek-v4.1-flash-uncensored-fp8:free."}}`},
		{400, `{"error":{"message":"unknown model \"deepseek-v4.1-flash\""}}`},
		{400, `{"error":{"message":"no endpoint configured"}}`},
		{403, `{"error":{"message":"Model not allowed for this API key"}}`},
	} {
		if !modelRefused(w.status, []byte(w.body)) {
			t.Errorf("%d %s: not read as an unserved model", w.status, w.body)
		}
	}
	if modelRefused(400, []byte(`{"error":{"message":"max_tokens is too large"}}`)) {
		t.Error("a plain bad request read as an unserved model")
	}
}
