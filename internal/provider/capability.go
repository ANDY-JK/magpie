package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/redact"
)

// A model's test can say what it can do besides answer (TestModelsWith):
// whether it calls a tool, reads a picture and streams its answer. Each is
// one more small request to the endpoint the model's test went to, with
// the same URL, headers and key, so a capability is the endpoint's answer
// and nothing magpie configured. Only the endpoints a test goes to
// directly are asked: a sign-in reached through its agent's API, a
// translated one and a decision model have no endpoint of their own to ask
// (ModelTest). A capability the answer didn't settle has no key at all, as
// a refusal for auth or a rate limit says nothing about the model.

// capProbeTool is the tool a capability probe requires the model to call.
const capProbeTool = "magpie_probe"

// capPNG is a 1×1 transparent PNG: the smallest picture a vision probe can
// send.
const capPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4//8/AwAI/AL+p5qgoAAAAABJRU5ErkJggg=="

// capRead is how much of a capability probe's answer is read: a few KB,
// enough for its first events or its error, never a whole stream.
const capRead = 32 << 10

// withCaps is r with what model can do, when r answered on proto's
// endpoint and caps was asked, and with what it says it is when identity
// was asked. A test that failed has nothing to probe: the endpoint is not
// answering.
func (p Provider) withCaps(ctx context.Context, r Result, proto Protocol, upstream, client string, caps, identity bool) Result {
	if !r.OK {
		return r
	}
	if caps {
		r.Caps = p.capsOn(ctx, proto, upstream, client)
	}
	if identity {
		r.Identity = p.capIdentity(ctx, proto, upstream, client)
		if r.Identity != "" {
			// the verdict is Go's, so the window and the kept record read
			// the same comparison (review relay-5)
			r.IdentityMatch = CompareIdentity(r.Model, r.Identity)
		}
	}
	return r
}

// capsOn is what the model answered on proto's endpoint can do, each "yes"
// or "no" where the endpoint answered about it and no key where it was
// refused for another reason. Each probe follows the model's own test, one
// after the other, so a slow endpoint spends at most three more waits.
func (p Provider) capsOn(ctx context.Context, proto Protocol, upstream, client string) map[string]string {
	out := map[string]string{}
	for _, c := range []struct {
		name  string
		probe func(context.Context, Protocol, string, string) string
	}{
		{"tools", p.capTools},
		{"vision", p.capVision},
		{"stream", p.capStream},
	} {
		if proto == Gemini && c.name == "stream" {
			// Google answers generateContent whole; a streamed answer is
			// another method (streamGenerateContent), not this endpoint's
			continue
		}
		if said := c.probe(ctx, proto, upstream, client); said != "" {
			out[c.name] = said
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// capBody is url and body for one capability probe of model on proto's
// endpoint: the smallest request tinyBody sends for it, changed by change,
// then in the shape the backend takes (tinyShape), asked as client asks
// when one is named (TestAs).
func capBody(q Provider, proto Protocol, upstream, client string, change func(map[string]any)) (string, []byte) {
	url, raw := tinyBody(q, proto, upstream)
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return url, []byte(raw)
	}
	change(m)
	b, err := json.Marshal(m)
	if err != nil {
		return url, []byte(raw)
	}
	url, shaped := tinyShape(q, proto, upstream, url, string(b))
	if client != "" {
		shaped = asClient(client, proto, shaped)
	}
	return url, []byte(shaped)
}

// capAnswer sends one capability probe as any probe goes out, through
// probeHeaders, and reports its status with the beginning of its answer.
// stop ends the read once the answer holds what the caller looks for, so
// an open stream is never read to its end; a 2xx answer with no stop is
// not read at all, while an error's words are read whole (they come as one
// small body). A request that couldn't be made or signed is no answer.
func capAnswer(ctx context.Context, p Provider, proto Protocol, url string, body []byte, stop func([]byte) bool) (status int, said []byte) {
	ctx, cancel := context.WithTimeout(ctx, testWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, nil
	}
	if err := probeHeaders(ctx, p, proto, url, req, body); err != nil {
		return 0, nil
	}
	res, err := p.Do(http.DefaultClient, req)
	if err != nil {
		return 0, nil
	}
	defer res.Body.Close()
	status = res.StatusCode
	if status < 200 || status >= 300 {
		said, _ = io.ReadAll(io.LimitReader(res.Body, capRead))
		return status, said
	}
	if stop == nil {
		return status, nil
	}
	said = make([]byte, 0, 4096)
	chunk := make([]byte, 4096)
	for len(said) < capRead {
		n, err := res.Body.Read(chunk)
		said = append(said, chunk[:n]...)
		if n == 0 && err == nil {
			// no progress: a body that answers nothing is not waited on
			break
		}
		if stop(said) || err != nil {
			break
		}
	}
	return status, said
}

// capTools asks model to call one tool, which it must, and says "yes" when
// its answer holds that call — a tool call is only evidence when it names
// the tool the probe offered, not when the words or another call merely
// mention one. An answer in words is "no"; an answer that said nothing (no
// words, no call; or one stopped at its length) is asked once more with
// tool_choice auto, and a second such answer is unknown. A refusal of the
// request itself (400, 422) is "no" only when it names tools, tool_choice
// or function — what a vendor that takes no tools sends; another refusal
// says nothing about the model.
func (p Provider) capTools(ctx context.Context, proto Protocol, upstream, client string) string {
	if p.OpenCodeFree(upstream) {
		// OpenCode's free tier is asked with its own tools in place of any
		// offered (zenFreeProbe): whether it takes tools isn't this probe's
		// to answer, so it says nothing
		return ""
	}
	probe := func(required bool) (string, []byte) {
		return capBody(p, proto, upstream, client, func(m map[string]any) {
			schema := map[string]any{"type": "object", "properties": map[string]any{}}
			const about = "A probe. Call it with no arguments."
			capTokens(m, 64)
			switch proto {
			case Chat:
				m["tools"] = []any{map[string]any{"type": "function", "function": map[string]any{"name": capProbeTool, "description": about, "parameters": schema}}}
				if required {
					m["tool_choice"] = "required"
				} else {
					m["tool_choice"] = "auto"
				}
			case Responses:
				m["tools"] = []any{map[string]any{"type": "function", "name": capProbeTool, "description": about, "parameters": schema}}
				if required {
					m["tool_choice"] = "required"
				} else {
					m["tool_choice"] = "auto"
				}
			case Anthropic:
				m["tools"] = []any{map[string]any{"name": capProbeTool, "description": about, "input_schema": schema}}
				if required {
					m["tool_choice"] = map[string]any{"type": "any"}
				} else {
					m["tool_choice"] = map[string]any{"type": "auto"}
				}
			case Gemini:
				m["tools"] = []any{map[string]any{"functionDeclarations": []any{map[string]any{"name": capProbeTool, "description": about, "parameters": schema}}}}
				mode := "AUTO"
				if required {
					mode = "ANY"
				}
				m["toolConfig"] = map[string]any{"functionCallingConfig": map[string]any{"mode": mode}}
			}
		})
	}
	// the whole answer is read: the call's name is what settles it, and it
	// comes after the key that says the answer holds a call
	whole := func([]byte) bool { return false }
	url, body := probe(true)
	ctx, b := p.tested(ctx, string(body))
	status, said := capAnswer(ctx, p, proto, url, b, whole)
	if status >= 200 && status < 300 {
		if probeUnansweredBody(proto, said) != "" {
			return ""
		}
		if capToolCalled(proto, said) {
			return "yes"
		}
		if !capToolsUnsettled(proto, said) {
			return "no"
		}
		url, body = probe(false)
		ctx, b = p.tested(ctx, string(body))
		status, said = capAnswer(ctx, p, proto, url, b, whole)
		if status >= 200 && status < 300 {
			if probeUnansweredBody(proto, said) != "" {
				return ""
			}
			if capToolCalled(proto, said) {
				return "yes"
			}
			if capToolsUnsettled(proto, said) {
				return ""
			}
			return "no"
		}
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		if capNamesTools(said) {
			return "no"
		}
	}
	return ""
}

// capToolCalled says a whole answer holds a tool call named capProbeTool,
// in each API's shape: Chat's tool_calls[].function.name, Anthropic's
// tool_use name, Responses' function_call name and Gemini's functionCall
// name.
func capToolCalled(proto Protocol, b []byte) bool {
	var v struct {
		Choices []struct {
			Message struct {
				ToolCalls []struct {
					Function struct {
						Name string `json:"name"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Content []struct {
			Type string `json:"type"`
			Name string `json:"name"`
		} `json:"content"`
		Output []struct {
			Type string `json:"type"`
			Name string `json:"name"`
		} `json:"output"`
		Candidates []struct {
			Content struct {
				Parts []struct {
					FunctionCall struct {
						Name string `json:"name"`
					} `json:"functionCall"`
					FunctionCallSnake struct {
						Name string `json:"name"`
					} `json:"function_call"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if json.Unmarshal(b, &v) != nil {
		return false
	}
	switch proto {
	case Chat:
		for _, c := range v.Choices {
			for _, t := range c.Message.ToolCalls {
				if t.Function.Name == capProbeTool {
					return true
				}
			}
		}
	case Anthropic:
		for _, c := range v.Content {
			if c.Type == "tool_use" && c.Name == capProbeTool {
				return true
			}
		}
	case Responses:
		for _, o := range v.Output {
			if o.Type == "function_call" && o.Name == capProbeTool {
				return true
			}
		}
	case Gemini:
		for _, c := range v.Candidates {
			for _, p := range c.Content.Parts {
				if p.FunctionCall.Name == capProbeTool || p.FunctionCallSnake.Name == capProbeTool {
					return true
				}
			}
		}
	}
	return false
}

// capToolsUnsettled says a 2xx tool answer settles nothing: no call, and
// either no words at all or a reply stopped at its length before any came.
func capToolsUnsettled(proto Protocol, b []byte) bool {
	if capToolCalled(proto, b) {
		return false
	}
	if capText(proto, b) == "" {
		return true
	}
	return capTruncated(proto, b)
}

// capTruncated says the answer's stop says it was cut short or filtered
// before it said anything that matters.
func capTruncated(proto Protocol, b []byte) bool { return probeTruncatedFinish(proto, b) != "" }

// capToolWords are what a refusal names when it is about tool use:
// tools, tool_choice, tool_calls or function, in English or Chinese.
var capToolWords = regexp.MustCompile(`(?i)\b(?:tools?|tool_choice|tool_calls?|functions?|function_call)\b|工具|函数`)

// capNamesTools says a refusal names the tools or tool_choice it was sent.
func capNamesTools(b []byte) bool { return capToolWords.Match(b) }

// capVision asks model what color a 1×1 picture is, and reads its answer: a
// colour named is "yes", a refusal to look is "no", and an answer that
// settles neither (vague, empty, an envelope) leaves vision unknown. A 400
// or 422 that names the picture is "no" — the vendor turning an image away
// for what it is — while a refusal for another reason says nothing.
func (p Provider) capVision(ctx context.Context, proto Protocol, upstream, client string) string {
	const ask = "What color is this image?"
	const data = "data:image/png;base64," + capPNG
	url, body := capBody(p, proto, upstream, client, func(m map[string]any) {
		// a word's room, or a model that thinks first spends it before the
		// picture is looked at
		capTokens(m, 64)
		switch proto {
		case Chat:
			m["messages"] = []any{map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "text", "text": ask},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": data}},
			}}}
		case Responses:
			m["input"] = []any{map[string]any{"type": "message", "role": "user", "content": []any{
				map[string]any{"type": "input_text", "text": ask},
				map[string]any{"type": "input_image", "image_url": data},
			}}}
		case Anthropic:
			m["messages"] = []any{map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "text", "text": ask},
				map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": capPNG}},
			}}}
		case Gemini:
			m["contents"] = []any{map[string]any{"role": "user", "parts": []any{
				map[string]any{"text": ask},
				map[string]any{"inline_data": map[string]any{"mime_type": "image/png", "data": capPNG}},
			}}}
		}
	})
	ctx, b := p.tested(ctx, string(body))
	// the answer is read whole: its words are the evidence, where a 2xx
	// alone is not (a relay answered "yes" to every probe under 200)
	status, said := capAnswer(ctx, p, proto, url, b, func([]byte) bool { return false })
	switch {
	case status >= 200 && status < 300:
		if probeUnansweredBody(proto, said) != "" {
			return ""
		}
		answer := capText(proto, said)
		switch {
		case capDescribesColour(answer):
			return "yes"
		case capRefusesPicture(answer):
			return "no"
		}
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		if capNamesImage(said) {
			return "no"
		}
	}
	return ""
}

// capColourWord names a colour in an answer: the probe's 1×1 picture is
// transparent, which models also name as white or clear.
var capColourWord = regexp.MustCompile(`(?i)\b(?:white|black|red|green|blue|yellow|orange|purple|pink|brown|gr[ae]y|transparent)\b|白色|黑色|红色|绿色|蓝色|黄色|橙色|紫色|粉色|灰色|透明`)

// capDescribesColour says an answer names a colour: that is the picture
// read.
func capDescribesColour(said string) bool { return capColourWord.MatchString(said) }

// capRefusalWords say the model refused to look at the picture, in plain
// words and in Chinese. "Sorry" alone isn't one: an answer can apologise
// and then say the colour.
var capRefusalWords = []string{
	"can't see", "cannot see", "can not see", "can't view", "cannot view",
	"unable to see", "unable to view", "not able to see", "not able to view",
	"don't have the ability", "do not have the ability",
	"don't have access to images", "do not have access to images",
	"didn't receive an image", "did not receive an image",
	"无法查看", "无法看到", "看不到", "不能查看", "不支持图片", "没有图片", "未收到图片", "抱歉",
}

// capRefusesPicture says an answer refuses to read the picture it was sent.
func capRefusesPicture(said string) bool {
	l := strings.ToLower(said)
	for _, w := range capRefusalWords {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

// capNamesImage says a refusal names the picture it was sent (image,
// vision, media, picture): a model that doesn't read pictures is turned
// away for that, where one turned away for another reason leaves vision
// unknown. "Content" alone is too common in refusals that aren't about a
// picture to be counted.
func capNamesImage(b []byte) bool {
	b = bytes.ToLower(b)
	for _, word := range []string{"image", "vision", "media", "picture"} {
		if bytes.Contains(b, []byte(word)) {
			return true
		}
	}
	return false
}

// capTokens gives m room for n tokens, whatever its API calls the field: a
// probe's answer is a tool call or a word, and a model that thinks first
// would spend a request's 16 before it got there.
func capTokens(m map[string]any, n int) {
	for _, k := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens"} {
		if _, ok := m[k]; ok {
			m[k] = n
		}
	}
	if gc, ok := m["generationConfig"].(map[string]any); ok {
		gc["maxOutputTokens"] = n
	}
}

// capStream asks model to stream its answer: a 2xx whose events come as
// server-sent events is "yes", a 200 answered whole is "no", and a request
// the vendor turns away (400, 422) is "no" only when the refusal names the
// stream — another refusal says nothing about streaming. A 2xx that is an
// error or a page is no answer about streaming either. Gemini is never
// asked (capsOn): it streams at another method.
func (p Provider) capStream(ctx context.Context, proto Protocol, upstream, client string) string {
	url, body := capBody(p, proto, upstream, client, func(m map[string]any) { m["stream"] = true })
	ctx, b := p.tested(ctx, string(body))
	isEvent := func(b []byte) bool { return bytes.Contains(b, []byte("data:")) || bytes.Contains(b, []byte("event:")) }
	status, said := capAnswer(ctx, p, proto, url, b, isEvent)
	if status >= 200 && status < 300 {
		if isEvent(said) {
			return "yes"
		}
		if probeUnansweredBody(proto, said) != "" {
			return ""
		}
		return "no"
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		if capNamesStream(said) {
			return "no"
		}
	}
	return ""
}

// capStreamWords are what a refusal names when it is about streaming.
var capStreamWords = regexp.MustCompile(`(?i)\bstream(?:ing|s)?\b|\bstream_options\b|流式`)

// capNamesStream says a refusal names the stream it was asked for.
func capNamesStream(b []byte) bool { return capStreamWords.Match(b) }

// capIdentityAsk is the one question an identity probe puts: the model's own
// name. It is a self-report, not proof — a relay can answer any name — so
// the window shows it labelled for what it is.
const capIdentityAsk = "Reply with only the name of the model you are, nothing else."

// capIdentity asks the model its own name and returns the first words of its
// answer, cut short. "" when the endpoint refused or said nothing usable.
func (p Provider) capIdentity(ctx context.Context, proto Protocol, upstream, client string) string {
	url, body := capBody(p, proto, upstream, client, func(m map[string]any) {
		capTokens(m, 64)
		switch proto {
		case Chat:
			m["messages"] = []any{map[string]any{"role": "user", "content": capIdentityAsk}}
		case Responses:
			m["input"] = []any{map[string]any{"type": "message", "role": "user", "content": []any{
				map[string]any{"type": "input_text", "text": capIdentityAsk},
			}}}
		case Anthropic:
			m["messages"] = []any{map[string]any{"role": "user", "content": capIdentityAsk}}
		case Gemini:
			m["contents"] = []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": capIdentityAsk}}}}
		}
	})
	ctx, b := p.tested(ctx, string(body))
	// read the whole (small) answer: its words are the reply, not a marker
	status, said := capAnswer(ctx, p, proto, url, b, func([]byte) bool { return false })
	if status < 200 || status >= 300 {
		return ""
	}
	return capText(proto, said)
}

// capText pulls the model's words out of a whole, unstreamed answer in each
// API's shape, folds them, and cuts them to 120 runes.
func capText(proto Protocol, b []byte) string {
	var v map[string]any
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	var node any
	switch proto {
	case Chat:
		node = digPath(v, "choices", 0, "message", "content")
	case Responses:
		if t, ok := v["output_text"].(string); ok {
			return cleanSaid(t)
		}
		node = digPath(v, "output", 0, "content")
	case Anthropic:
		node = digPath(v, "content")
	case Gemini:
		node = digPath(v, "candidates", 0, "content", "parts")
	}
	return cleanSaid(textOf(node))
}

// digPath walks v by keys: a string is a map key, an int a slice index.
func digPath(v any, keys ...any) any {
	cur := v
	for _, k := range keys {
		switch kk := k.(type) {
		case string:
			m, ok := cur.(map[string]any)
			if !ok {
				return nil
			}
			cur = m[kk]
		case int:
			a, ok := cur.([]any)
			if !ok || kk >= len(a) {
				return nil
			}
			cur = a[kk]
		}
	}
	return cur
}

// textOf is the words a content node holds: a string, or a part with a text.
func textOf(node any) string {
	switch n := node.(type) {
	case string:
		return n
	case []any:
		for _, it := range n {
			if m, ok := it.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					return t
				}
			}
		}
	case map[string]any:
		if t, ok := n["text"].(string); ok {
			return t
		}
	}
	return ""
}

// cleanSaid folds an answer's whitespace and cuts it to 120 runes.
func cleanSaid(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 120 {
		s = string(r[:120]) + "…"
	}
	return s
}

// ModelCaps is what a model can do besides answer, as a Test capabilities
// run settled it and providers.json keeps it: each "yes" or "no" the
// endpoint's answer said, and "" where it said nothing — a probe refused
// for auth or a rate limit says nothing about the model. Spelled tools,
// vision and stream, as Result.Caps is.
type ModelCaps struct {
	Tools  string `json:"tools,omitempty"`
	Vision string `json:"vision,omitempty"`
	Stream string `json:"stream,omitempty"`
	// Identity is the model's last self-report (a full test's or a
	// background probe's), kept beside the letters so the Doctor can show
	// it after a restart without the browser's own store. IdentityMatch is
	// CompareIdentity's verdict: "same", "different" or "unknown".
	Identity      string `json:"identity,omitempty"`
	IdentityMatch string `json:"identityMatch,omitempty"`
}

// settled says the model was given letters at all: an empty one is a model
// the run asked nothing of, or whose probes all said nothing. An identity
// alone is not letters: the agents' lists carry the letters only.
func (c ModelCaps) settled() bool {
	return c.Tools != "" || c.Vision != "" || c.Stream != ""
}

// known says what was kept of the model is worth keeping: letters or a
// self-report.
func (c ModelCaps) known() bool { return c.settled() || c.Identity != "" }

// normalCaps is caps as it is kept: each letter the endpoint said, "yes" or
// "no" — anything else is a word it didn't settle, no letter — and the
// self-report with the verdict Go reaches on it; a model with neither left
// out, nil for none. The self-report is washed as it is kept: a vendor may
// echo the key a probe was signed with in it, and whoever sent it (a
// probe, the window's page) the key goes before it is kept.
func normalCaps(caps map[string]ModelCaps) map[string]ModelCaps {
	var out map[string]ModelCaps
	for id, c := range caps {
		if c.Tools != "yes" && c.Tools != "no" {
			c.Tools = ""
		}
		if c.Vision != "yes" && c.Vision != "no" {
			c.Vision = ""
		}
		if c.Stream != "yes" && c.Stream != "no" {
			c.Stream = ""
		}
		c.Identity = redact.Scrub(strings.TrimSpace(c.Identity))
		if c.Identity == "" {
			c.IdentityMatch = ""
		} else {
			c.IdentityMatch = CompareIdentity(id, c.Identity)
		}
		if !c.known() {
			continue
		}
		if out == nil {
			out = make(map[string]ModelCaps, len(caps))
		}
		out[id] = c
	}
	return out
}

// SetCaps keeps what a Test capabilities run settled of the provider id's
// models, by model id, beside what was kept of the others: a model the run
// settled nothing of keeps its letters. What the run said now is what is
// kept for it — but a run that asked no identity (Test capabilities) says
// nothing about it, and keeps the self-report that was kept. The letters
// are saved with the provider (Provider.Caps), so the agent pickers' rows
// and the Routing page's members read them after a restart too; a model gone
// from the picks takes its letters with it at the save's capsWith.
func SetCaps(id string, caps map[string]ModelCaps) error {
	got := normalCaps(caps)
	if len(got) == 0 {
		return nil
	}
	p, err := Find(id)
	if err != nil {
		return err
	}
	return mutate(func(f *file) (bool, error) {
		i := slices.IndexFunc(f.Providers, func(q Provider) bool { return q.ID == p.ID })
		var q *Provider
		if i >= 0 {
			q = &f.Providers[i]
		} else {
			// a signed-in account with nothing kept of it yet: the record
			// Save would make for it, with the letters the run settled
			f.Providers = append(f.Providers, Provider{ID: p.ID})
			q = &f.Providers[len(f.Providers)-1]
		}
		merged := make(map[string]ModelCaps, len(q.Caps)+len(got))
		for mid, c := range q.Caps {
			merged[mid] = c
		}
		for mid, c := range got {
			was, ok := q.Caps[mid]
			if c.Identity == "" && ok {
				// the run didn't ask: its silence isn't an empty report
				c.Identity, c.IdentityMatch = was.Identity, was.IdentityMatch
			}
			if !c.settled() && ok {
				// a model the run settled nothing of keeps its letters: an
				// identity alone is not a letter, and the Doctor's full run
				// sends one for every model it asked, those whose probes
				// all said nothing among them
				c.Tools, c.Vision, c.Stream = was.Tools, was.Vision, was.Stream
			}
			merged[mid] = c
		}
		next := capsWith(Provider{Caps: merged, Models: q.Models, Delisted: q.Delisted}, q)
		if maps.Equal(q.Caps, next) {
			return false, nil
		}
		q.Caps = next
		return true, nil
	})
}
