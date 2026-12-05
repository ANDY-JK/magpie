package provider

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// probeVendor answers a model's own test with words, and each capability
// probe with what its argument says; a nil handler answers the good case,
// so a test about one probe keeps the others settled.
func probeVendor(t *testing.T, tools, vision, stream func(http.ResponseWriter)) *capVendor {
	t.Helper()
	return newCapVendor(t, func(w http.ResponseWriter, _ *http.Request, in map[string]any, raw string) {
		switch {
		case strings.Contains(raw, "image_url"):
			if vision != nil {
				vision(w)
				return
			}
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"white"}}]}`)
		case in["tools"] != nil:
			if tools != nil {
				tools(w)
				return
			}
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"magpie_probe","arguments":"{}"}}]}}]}`)
		case in["stream"] == true:
			if stream != nil {
				stream(w)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")
		default:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"hi"}}]}`)
		}
	})
}

// A 200 whose whole body is an error envelope is no answer: the model's
// test fails with what the envelope says, and no capability is probed.
func TestCaps200Envelope(t *testing.T) {
	oneHome(t)
	v := newCapVendor(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any, _ string) {
		_, _ = io.WriteString(w, `{"error":{"message":"insufficient quota","type":"insufficient_quota"}}`)
	})
	p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
	rs := p.TestModelsWith(context.Background(), []string{"gpt-x"}, true)
	if len(rs) != 1 || rs[0].OK {
		t.Fatalf("results %+v, want the envelope to fail", rs)
	}
	if rs[0].Status != http.StatusOK || !strings.Contains(rs[0].Error, "insufficient quota") {
		t.Fatalf("result %+v, want status 200 and the envelope's message", rs[0])
	}
	if rs[0].Caps != nil {
		t.Fatalf("caps %v, want none for a failed test", rs[0].Caps)
	}
	if n := v.count(); n != 1 {
		t.Fatalf("asked %d requests, want the test alone", n)
	}
}

// A 200 whose whole body is a web page is no answer either: a relay's
// proxy page is not a model that answered.
func TestCaps200WebPage(t *testing.T) {
	oneHome(t)
	v := newCapVendor(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any, _ string) {
		_, _ = io.WriteString(w, `<!doctype html><html><head><title>502 Bad Gateway</title></head><body>bad gateway</body></html>`)
	})
	p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
	rs := p.TestModelsWith(context.Background(), []string{"gpt-x"}, true)
	if len(rs) != 1 || rs[0].OK {
		t.Fatalf("results %+v, want the page to fail", rs)
	}
	if !strings.Contains(rs[0].Error, "502 Bad Gateway") {
		t.Fatalf("result %+v, want the page's title", rs[0])
	}
}

// A 200 that is only the vendor's maintenance announcement is no answer:
// 77625's sentence served under 200 fails the test as a notice.
func TestCaps200Maintenance(t *testing.T) {
	oneHome(t)
	v := newCapVendor(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any, _ string) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"77625开始更新版本啦，所以稍候再来吧！"}}]}`)
	})
	p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
	rs := p.TestModelsWith(context.Background(), []string{"gpt-x"}, true)
	if len(rs) != 1 || rs[0].OK {
		t.Fatalf("results %+v, want the notice to fail", rs)
	}
	if !strings.Contains(rs[0].Error, "更新") {
		t.Fatalf("result %+v, want the announcement's words", rs[0])
	}
}

// A 2xx with no body at all, or one whose empty reply was stopped at its
// length, is no answer: the test says so instead of going green.
func TestCaps200EmptyReply(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{"empty body", ""},
		{"stopped at length", `{"choices":[{"finish_reason":"length","message":{"content":""}}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oneHome(t)
			v := newCapVendor(t, func(w http.ResponseWriter, _ *http.Request, _ map[string]any, _ string) {
				_, _ = io.WriteString(w, tc.body)
			})
			p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
			rs := p.TestModelsWith(context.Background(), []string{"gpt-x"}, true)
			if len(rs) != 1 || rs[0].OK {
				t.Fatalf("results %+v, want no answer to fail", rs)
			}
			if !strings.Contains(rs[0].Error, "no reply") && !strings.Contains(rs[0].Error, "empty body") {
				t.Fatalf("result %+v, want the reason in words", rs[0])
			}
		})
	}
}

// A 400 that doesn't name the tools or tool_choice says nothing about the
// model's tool use: tools stays unknown rather than "no".
func TestCapsToolsRefusalUnnamedIsUnknown(t *testing.T) {
	oneHome(t)
	v := probeVendor(t, func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"bad request"}}`)
	}, nil, nil)
	p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
	rs := p.TestModelsWith(context.Background(), []string{"gpt-x"}, true)
	if len(rs) != 1 || !rs[0].OK {
		t.Fatalf("results %+v", rs)
	}
	capsOf(t, rs[0], map[string]string{"vision": "yes", "stream": "yes"})
}

// A 400 that names tools is the vendor turning tool use away: "no".
func TestCapsToolsRefusalNamedIsNo(t *testing.T) {
	oneHome(t)
	v := probeVendor(t, func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"Unsupported parameter: 'tools' is not supported with this model"}}`)
	}, nil, nil)
	p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
	rs := p.TestModelsWith(context.Background(), []string{"gpt-x"}, true)
	if len(rs) != 1 || !rs[0].OK {
		t.Fatalf("results %+v", rs)
	}
	capsOf(t, rs[0], map[string]string{"tools": "no", "vision": "yes", "stream": "yes"})
}

// Only a call to the probe's own tool is a "yes": a reply that mentions
// tool_calls, or calls another name, is not the call the probe required.
func TestCapsToolsOnlyTheProbesCallIsYes(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"the probe's call", `{"choices":[{"message":{"content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"magpie_probe","arguments":"{}"}}]}}]}`, "yes"},
		{"another name", `{"choices":[{"message":{"content":"hi","tool_calls":[{"id":"c1","type":"function","function":{"name":"other_tool","arguments":"{}"}}]}}]}`, "no"},
		{"the words alone", `{"choices":[{"message":{"content":"I could answer with tool_calls, but I won't."}}]}`, "no"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oneHome(t)
			v := probeVendor(t, func(w http.ResponseWriter) {
				_, _ = io.WriteString(w, tc.body)
			}, nil, nil)
			p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
			rs := p.TestModelsWith(context.Background(), []string{"gpt-x"}, true)
			if len(rs) != 1 || !rs[0].OK {
				t.Fatalf("results %+v", rs)
			}
			want := map[string]string{"vision": "yes", "stream": "yes"}
			if tc.want != "" {
				want["tools"] = tc.want
			}
			capsOf(t, rs[0], want)
		})
	}
}

// A 2xx with no tool call and no words is not evidence the model can't use
// tools: an empty answer, or one stopped at its length, leaves tools
// unknown rather than "no".
func TestCapsToolsNoCallIsUnknown(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{"empty", `{"choices":[{"finish_reason":"stop","message":{"content":null}}]}`},
		{"length", `{"choices":[{"finish_reason":"length","message":{"content":"I"}}]}`},
		{"envelope", `{"error":{"message":"bad gateway"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oneHome(t)
			v := probeVendor(t, func(w http.ResponseWriter) {
				_, _ = io.WriteString(w, tc.body)
			}, nil, nil)
			p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
			rs := p.TestModelsWith(context.Background(), []string{"gpt-x"}, true)
			if len(rs) != 1 || !rs[0].OK {
				t.Fatalf("results %+v", rs)
			}
			capsOf(t, rs[0], map[string]string{"vision": "yes", "stream": "yes"})
		})
	}
}

// A tool answer that stopped at its length before saying anything is asked
// once more with tool_choice auto: a model that then calls the tool is
// "yes", where the required request settled nothing.
func TestCapsToolsRetriesWithAuto(t *testing.T) {
	oneHome(t)
	v := newCapVendor(t, func(w http.ResponseWriter, _ *http.Request, in map[string]any, raw string) {
		switch {
		case strings.Contains(raw, "image_url"):
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"white"}}]}`)
		case in["tools"] != nil:
			if in["tool_choice"] == "required" {
				_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"length","message":{"content":""}}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"magpie_probe","arguments":"{}"}}]}}]}`)
		case in["stream"] == true:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")
		default:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"hi"}}]}`)
		}
	})
	p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
	rs := p.TestModelsWith(context.Background(), []string{"gpt-x"}, true)
	if len(rs) != 1 || !rs[0].OK {
		t.Fatalf("results %+v", rs)
	}
	capsOf(t, rs[0], map[string]string{"tools": "yes", "vision": "yes", "stream": "yes"})
}

// A 400 that doesn't name the stream says nothing about streaming: stream
// stays unknown. One that names it is "no".
func TestCapsStreamRefusalNamesTheRequest(t *testing.T) {
	for _, tc := range []struct {
		name string
		msg  string
		want string
	}{
		{"unnamed", "bad request", ""},
		{"named", "streaming is not supported with this model", "no"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oneHome(t)
			v := probeVendor(t, nil, nil, func(w http.ResponseWriter) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"`+tc.msg+`"}}`)
			})
			p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
			rs := p.TestModelsWith(context.Background(), []string{"gpt-x"}, true)
			if len(rs) != 1 || !rs[0].OK {
				t.Fatalf("results %+v", rs)
			}
			want := map[string]string{"tools": "yes", "vision": "yes"}
			if tc.want != "" {
				want["stream"] = tc.want
			}
			capsOf(t, rs[0], want)
		})
	}
}

// A 2xx whose body is an error envelope is no answer about streaming, not
// a "no": a relay that answers every probe with one said nothing here.
func TestCapsStream200EnvelopeIsUnknown(t *testing.T) {
	oneHome(t)
	v := probeVendor(t, nil, nil, func(w http.ResponseWriter) {
		_, _ = io.WriteString(w, `{"error":{"message":"bad gateway"}}`)
	})
	p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
	rs := p.TestModelsWith(context.Background(), []string{"gpt-x"}, true)
	if len(rs) != 1 || !rs[0].OK {
		t.Fatalf("results %+v", rs)
	}
	capsOf(t, rs[0], map[string]string{"tools": "yes", "vision": "yes"})
}

// Vision is read from the 2xx answer: a colour is "yes", a refusal is
// "no", and an answer that settles neither leaves it unknown.
func TestCapsVisionReadsTheAnswer(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"colour", `{"choices":[{"message":{"content":"The image is white."}}]}`, "yes"},
		{"refusal", `{"choices":[{"message":{"content":"I'm sorry, I can't see images."}}]}`, "no"},
		{"vague", `{"choices":[{"message":{"content":"I see a picture."}}]}`, ""},
		{"empty", `{"choices":[{"message":{"content":""}}]}`, ""},
		{"envelope", `{"error":{"message":"bad gateway"}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oneHome(t)
			v := probeVendor(t, nil, func(w http.ResponseWriter) {
				_, _ = io.WriteString(w, tc.body)
			}, nil)
			p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
			rs := p.TestModelsWith(context.Background(), []string{"gpt-x"}, true)
			if len(rs) != 1 || !rs[0].OK {
				t.Fatalf("results %+v", rs)
			}
			want := map[string]string{"tools": "yes", "stream": "yes"}
			if tc.want != "" {
				want["vision"] = tc.want
			}
			capsOf(t, rs[0], want)
		})
	}
}

// A vision refusal served under 200 is not a model reading pictures: the
// answer says it, so vision is "no" and not "yes".
func TestCapsVisionRefusalIsNo(t *testing.T) {
	oneHome(t)
	v := probeVendor(t, nil, func(w http.ResponseWriter) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"抱歉，我无法查看图片。"}}]}`)
	}, nil)
	p := Provider{ID: "relay", Name: "Relay", Chat: v.srv.URL + "/v1", Key: "sk-x"}
	rs := p.TestModelsWith(context.Background(), []string{"gpt-x"}, true)
	if len(rs) != 1 || !rs[0].OK {
		t.Fatalf("results %+v", rs)
	}
	capsOf(t, rs[0], map[string]string{"tools": "yes", "vision": "no", "stream": "yes"})
}
