package provider

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/failwords"
)

// probeRead is how much of a non-streamed 2xx answer a test reads when it
// looks for the evidence that the body is no answer: an error envelope, a
// vendor's maintenance notice or something that isn't the API's reply at
// all. A real answer's first words come well inside it.
const probeRead = 64 << 10

// probeEvidence says why a 2xx body is no answer, and "" when it may be
// one. A relay that answers every request with an error under 200 was a
// green test and a false "tools: no, vision: yes" before this (review
// relay-3): the endpoint has to have said something, in the API's shape.
//
// It is a minimal reading of the gateway's errorReply and noticeReply. The
// maintenance words are failwords.NoticeSaid, the same ones the gateway
// reads; provider must not import gateway.
func probeEvidence(proto Protocol, b []byte) string {
	if why := probeUnansweredBody(proto, b); why != "" {
		return why
	}
	if reason := probeTruncatedReply(proto, b); reason != "" {
		return "the endpoint answered 200 with no reply (" + reason + ")"
	}
	return ""
}

// probeUnansweredBody says why a 2xx body is not an answer at all: empty,
// a web page or other markup, an error envelope, or one maintenance
// announcement. "" when the body may be the model's answer.
func probeUnansweredBody(proto Protocol, b []byte) string {
	t := bytes.TrimSpace(bytes.TrimLeft(bytes.TrimSpace(b), "\ufeff"))
	switch {
	case len(t) == 0:
		return "the endpoint answered 200 with an empty body"
	case t[0] == '<':
		if said, ok := WebPage(t); ok {
			return "the endpoint answered 200 with " + said
		}
		if said := MarkupText(t); said != "" {
			return "the endpoint answered 200 with markup, not an API reply: “" + said + "”"
		}
		return "the endpoint answered 200 with markup, not an API reply"
	}
	if said, ok := probeErrorEnvelope(t); ok {
		return said
	}
	said := capText(proto, t)
	if said == "" && t[0] != '{' && t[0] != '[' {
		// a body in no JSON shape may be the notice itself
		said = string(t)
	}
	if probeNoticeSaid(said) {
		return "the vendor said it is updating: " + said
	}
	return ""
}

// probeErrorEnvelope says whether a whole 2xx body is only an error:
// OpenAI's and Gemini's {"error":{…}} and a Responses object whose error is
// set, with no reply beside it. It is the gateway's errorReply, narrowed to
// what a probe needs.
func probeErrorEnvelope(b []byte) (string, bool) {
	var v struct {
		Error      json.RawMessage   `json:"error"`
		Choices    []json.RawMessage `json:"choices"`
		Content    []json.RawMessage `json:"content"`
		Candidates []json.RawMessage `json:"candidates"`
		Output     []json.RawMessage `json:"output"`
		Status     string            `json:"status"`
	}
	if len(b) == 0 || b[0] != '{' || json.Unmarshal(b, &v) != nil || !probeCarries(v.Error) {
		return "", false
	}
	if len(v.Choices)+len(v.Content)+len(v.Candidates) > 0 {
		return "", false
	}
	if len(v.Output) > 0 && v.Status != "failed" {
		return "", false
	}
	return APIError(b, "the upstream reported an error"), true
}

// probeCarries says a JSON value is there and not null.
func probeCarries(raw json.RawMessage) bool {
	s := bytes.TrimSpace(raw)
	return len(s) > 0 && string(s) != "null"
}

// probeTruncatedReply says the 2xx body carries no words and no tool call,
// and its finish reason says the reply was cut short or filtered before
// any: a stop of "length" with nothing said is no evidence the model
// answered. "" when the body held a reply, or its stop is ordinary.
func probeTruncatedReply(proto Protocol, b []byte) string {
	if capText(proto, b) != "" || capToolCalled(proto, b) {
		return ""
	}
	return probeTruncatedFinish(proto, b)
}

// probeTruncatedFinish says the answer's stop was length or a filter, as
// "finish_reason: length" for the test's words; "" for an ordinary stop or
// a body that doesn't parse. It doesn't read the answer's words.
func probeTruncatedFinish(proto Protocol, b []byte) string {
	var v struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		StopReason string `json:"stop_reason"`
		Status     string `json:"status"`
		Incomplete struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
		Candidates []struct {
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
	}
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	switch proto {
	case Chat:
		if len(v.Choices) > 0 && probeTruncatedReason(v.Choices[0].FinishReason) {
			return "finish_reason: " + v.Choices[0].FinishReason
		}
	case Anthropic:
		if probeTruncatedReason(v.StopReason) {
			return "stop_reason: " + v.StopReason
		}
	case Responses:
		if v.Status == "incomplete" && probeTruncatedReason(v.Incomplete.Reason) {
			return "incomplete: " + v.Incomplete.Reason
		}
	case Gemini:
		if len(v.Candidates) > 0 && probeTruncatedReason(v.Candidates[0].FinishReason) {
			return "finishReason: " + v.Candidates[0].FinishReason
		}
	}
	return ""
}

func probeTruncatedReason(reason string) bool {
	switch strings.ToLower(reason) {
	case "length", "max_tokens", "max_output_tokens", "content_filter",
		"safety", "recitation", "blocklist", "prohibited_content":
		return true
	}
	return false
}

// probeNoticeSaid says said is one whole maintenance announcement: no
// second sentence and no code block, as the gateway's noticeSaid reads a
// 2xx reply (failwords.NoticeSaid).
func probeNoticeSaid(said string) bool { return failwords.NoticeSaid(said) }
