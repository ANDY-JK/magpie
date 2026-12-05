package gateway

import (
	"reflect"
	"testing"

	"github.com/tidwall/gjson"
)

// TestCarriedFieldsSurviveEveryProtocol sends one IR request through each
// protocol's builder and reads the body back with that protocol's parser.
// The IR's sampling fields beside temperature and top_p are seed,
// frequency_penalty, presence_penalty, top_k and logit_bias: each protocol
// keeps the ones its own API has a field for and drops the rest, the rest
// of the request unchanged. The fields are listed once and the table says
// which each protocol takes, so a carry that stops writing one, or a build
// that starts writing one its API has no field for, goes red.
//
// Responses has no seed, frequency_penalty, presence_penalty, top_k or
// logit_bias: a Responses body carries none of them (carryToResponses says
// why), and this case takes none.
func TestCarriedFieldsSurviveEveryProtocol(t *testing.T) {
	r := &Request{
		Model:            "m",
		MaxTokens:        128,
		Temp:             ptr(0.4),
		TopP:             ptr(0.9),
		Seed:             ptr(int64(42)),
		FrequencyPenalty: ptr(0.25),
		PresencePenalty:  ptr(0.5),
		TopK:             ptr(7),
		LogitBias:        map[string]float64{"123": -4},
		Stop:             []string{"</end>"},
		Messages:         []Message{{Role: "user", Parts: []Part{{Kind: Text, Text: "hi"}}}},
	}
	// The fields once, with the value the request carries and whether it
	// carries one.
	fields := []struct {
		name string
		get  func(*Request) (any, bool)
	}{
		{"seed", func(r *Request) (any, bool) {
			if r.Seed == nil {
				return nil, false
			}
			return *r.Seed, true
		}},
		{"frequency_penalty", func(r *Request) (any, bool) {
			if r.FrequencyPenalty == nil {
				return nil, false
			}
			return *r.FrequencyPenalty, true
		}},
		{"presence_penalty", func(r *Request) (any, bool) {
			if r.PresencePenalty == nil {
				return nil, false
			}
			return *r.PresencePenalty, true
		}},
		{"top_k", func(r *Request) (any, bool) {
			if r.TopK == nil {
				return nil, false
			}
			return *r.TopK, true
		}},
		{"logit_bias", func(r *Request) (any, bool) {
			if len(r.LogitBias) == 0 {
				return nil, false
			}
			return r.LogitBias, true
		}},
	}
	// wireDirect is where a field stands in a Chat, Messages or Responses
	// body: under its own name.
	wireDirect := func(field string) []string { return []string{field} }
	// wireGemini is where a field would stand in a Gemini body, in either
	// spelling a build might use.
	wireGemini := func(field string) []string {
		name := map[string]string{
			"seed":              "seed",
			"frequency_penalty": "frequencyPenalty",
			"presence_penalty":  "presencePenalty",
			"top_k":             "topK",
			"logit_bias":        "logit_bias",
		}[field]
		paths := []string{"generationConfig." + name}
		if field == "logit_bias" {
			paths = append(paths, "generationConfig.logitBias")
		}
		return paths
	}
	cases := []struct {
		name  string
		build func(*Request) ([]byte, error)
		parse func([]byte) (*Request, error)
		// takes names the carried fields this protocol's API has a field
		// for; every other one goes without.
		takes map[string]bool
		// wire says where a field would stand in this protocol's body, for
		// the fields it must not carry.
		wire func(string) []string
		// keepsStop is whether the protocol has stop words at all: a
		// Responses request has none.
		keepsStop bool
	}{
		{
			// Chat keeps seed, the two penalties and logit_bias; top_k is
			// no Chat field.
			name:      "chat",
			build:     func(r *Request) ([]byte, error) { return buildChat(r, "gpt-5.5", "api.openai.com", false), nil },
			parse:     parseChat,
			takes:     map[string]bool{"seed": true, "frequency_penalty": true, "presence_penalty": true, "logit_bias": true},
			wire:      wireDirect,
			keepsStop: true,
		},
		{
			// Messages keeps top_k alone: a Chat client's seed, penalties
			// and logit_bias have no Messages field.
			name:      "messages",
			build:     func(r *Request) ([]byte, error) { return buildAnthropic(r, "claude-sonnet-4-5"), nil },
			parse:     parseAnthropic,
			takes:     map[string]bool{"top_k": true},
			wire:      wireDirect,
			keepsStop: true,
		},
		{
			// Responses has none of the five.
			name:  "responses",
			build: func(r *Request) ([]byte, error) { return buildResponses(r, "gpt-5.5", "api.openai.com", false), nil },
			parse: parseResponses,
			takes: map[string]bool{},
			wire:  wireDirect,
		},
		{
			// Gemini's generationConfig keeps seed, the two penalties and
			// topK; a Chat client's logit_bias has no field there.
			name:      "gemini",
			build:     func(r *Request) ([]byte, error) { return buildGemini(r, "gemini-2.5-pro") },
			parse:     parseGemini,
			takes:     map[string]bool{"seed": true, "frequency_penalty": true, "presence_penalty": true, "top_k": true},
			wire:      wireGemini,
			keepsStop: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, err := tc.build(r)
			if err != nil {
				t.Fatal(err)
			}
			back, err := tc.parse(body)
			if err != nil {
				t.Fatalf("parse: %v\n%s", err, body)
			}
			for _, f := range fields {
				want, sent := f.get(r)
				if !sent {
					t.Fatalf("the request lost %s before its build", f.name)
				}
				got, has := f.get(back)
				switch {
				case tc.takes[f.name]:
					if !has || !reflect.DeepEqual(got, want) {
						t.Errorf("%s not carried: got %v (present %v), want %v\n%s", f.name, got, has, want, body)
					}
				case has:
					t.Errorf("%s carried to a protocol without the field: %v\n%s", f.name, got, body)
				}
				if !tc.takes[f.name] {
					for _, path := range tc.wire(f.name) {
						if v := gjson.GetBytes(body, path); v.Exists() {
							t.Errorf("%s carried to a protocol without the field: %s=%s\n%s", f.name, path, v.Raw, body)
						}
					}
				}
			}
			// the fields every protocol has stay as the request had them
			// (top_p is left out: Messages sends temperature or top_p, not
			// both; the stop words are kept by the protocols that have them)
			if back.Temp == nil || *back.Temp != *r.Temp || back.MaxTokens != r.MaxTokens ||
				(tc.keepsStop && !reflect.DeepEqual(back.Stop, r.Stop)) {
				t.Errorf("shared fields changed: temp=%v max=%d stop=%v", back.Temp, back.MaxTokens, back.Stop)
			}
		})
	}
}
