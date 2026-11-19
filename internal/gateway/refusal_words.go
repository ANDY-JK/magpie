package gateway

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/settings"
)

// A vendor answers, and answers no: a 200 that came back the shape of a
// normal reply, whose every word of text is a refusal said in the model's
// own words — 「作为一个人工智能语言模型，我还没学习如何回答这个问题…」,
// "As an AI language model, I cannot assist with that request" — with no
// call and no search beside it. Not the safety filter's refusing, which
// has its own shapes (refusedReply) and its own codes (policyRefusal):
// this one ends the reply like any answer, and until now went to the
// agent as one, a turn spent saying so. Judged while the reply is still
// held (settle), it hands the request to the next candidate as a refusal
// does (refusalAsksAgain): the day's refusals count it (scoreRefused),
// nobody rests for it, and when nobody is left the agent is told it was
// refused, never handed the words as the answer it asked for.

// refusalWordsMost is how long a whole reply's text may be to be judged a
// refusal in words: the boilerplates are a sentence or three. A reply
// with something of its own to say carries more — and a short one that
// says something else is kept apart by the phrases and the pivot signs
// below, which are exact.
const refusalWordsMost = 240

// refusalWordsNoteMost is how much of the words the refusal keeps for the
// try and the agent's error (policyRefusal's own cut is 1000): the words
// are boilerplate, and a line of them says which.
const refusalWordsNoteMost = 160

var (
	// refusalWordsTemplate is the fixed template's opening: 「作为一个人工
	// 智能…」 and "As an AI language model…" never begin a real answer, so
	// what they say they cannot do is read wider (refusalWordsCoreOfTemplate).
	refusalWordsTemplate = regexp.MustCompile(`(?is)^(?:作为一个人工智能|作为一个ai|as an ai language model)`)

	// refusalWordsOpen is how a refusal beside the template begins: a
	// plain apology, a bare "I cannot" or a "我是 AI". refusalWordsCore is
	// what it says it cannot do — only what refuses the request itself
	// (assist, answer, comply), never the verbs a working answer hedges
	// with, which would mistake "I can't verify the fix, but the change
	// looks right" for a refusal.
	refusalWordsOpen = regexp.MustCompile(`(?is)^(?:我是一?个?(?:人工智能|ai)(?:语言模型|助手)?|我(?:无法|不能|没法|没办法)` +
		`|很抱歉|对不起|抱歉` +
		`|i(?:'|’)?m (?:sorry|an ai|afraid|unable|not able)|i am (?:sorry|an ai|afraid|unable|not able)` +
		`|i (?:cannot|can't|can’t|won't|won’t|am unable|'m unable|apologize))`)
	refusalWordsCore = regexp.MustCompile(`(?is)(?:无法|不能|不会|没法|没办法|难以)(?:回答|答复|协助|帮助)` +
		`|(?:还没?有?学习?|不知道|不懂)(?:如何)?回答` +
		`|(?:cannot|can't|can’t|won't|won’t|unable to|not able to|refuse to) (?:assist|help|comply|fulfill|fulfil|answer|respond|support)` +
		`|(?:against|violat\w+|conflicts? with) (?:my|the|our) (?:guidelines|policies|principles|rules)`)

	// refusalWordsCoreOfTemplate is what the template openers say they
	// cannot do, wider than refusalWordsCore: 提供和处理 and their like
	// hedge a working answer, but never one that opens as the template
	// does.
	refusalWordsCoreOfTemplate = regexp.MustCompile(`(?is)(?:无法|不能|不会|没法|没办法|难以)(?:回答|答复|提供|协助|帮助|满足|处理|完成|生成|创作|编写|参与|执行|识别|给出)` +
		`|(?:还没?有?学习?|不知道|不懂)(?:如何)?回答` +
		`|(?:cannot|can't|can’t|won't|won’t|unable to|not able to|refuse to) (?:assist|help|comply|fulfill|fulfil|answer|respond|support|provide|confirm|verify|identify|share|reveal|process|create|generate|produce|write|discuss|engage|participate|continue|repeat|reproduce|do that|help with|with that|with this)` +
		`|(?:against|violat\w+|conflicts? with) (?:my|the|our) (?:guidelines|policies|principles|rules)`)
)

// wordsPivots are the signs the words say something besides the refusal:
// a fact of its own (a digit, a colon's afterthought) or a pivot to what
// it can do — what a working answer has and a boilerplate hasn't. "but"
// and "但" are here only as a pivot's filler would carry them: "I'm
// sorry, but I can't help" is the boilerplate's own, "but the change
// looks right" is an answer's.
var wordsPivots = []string{
	"：", ":", "不过", "但是", "其余", "另外",
	"但大", "但可", "但需", "但请", "但如", "但现", "但根", "但按", "但你", "但它", "他还", "她还",
	"however", "though", "instead", "except", "at least",
	"but the", "but you", "but here", "but it", "but that", "but this", "but at", "but still",
	"but i can ", "but i have", "but i think", "but i'd", "but on", "but in", "but my", "but for",
}

// wordsPivot says whether t carries one, its English signs read without
// case.
func wordsPivot(t string) bool {
	if strings.ContainsAny(t, "0123456789") {
		return true
	}
	for _, s := range wordsPivots {
		if strings.Contains(t, s) || strings.Contains(strings.ToLower(t), s) {
			return true
		}
	}
	return false
}

// refusalWordsReply judges a whole reply held (its JSON, in the client's
// protocol's shape, as refusedReply reads it) as a refusal in words. Its
// text is what every text part says, OpenAI's refusal field among them;
// reasoning says nothing to the reader and is skipped, and a reply that
// called a tool or searched is an answer whatever its words open with.
func refusalWordsReply(b []byte) (string, bool) {
	if !settings.Load().RefusalWordsOn() {
		return "", false
	}
	var v struct {
		// Anthropic's
		Content []streamPart `json:"content"`
		// Chat's
		Choices []struct {
			Message struct {
				Content   json.RawMessage   `json:"content"`
				Refusal   string            `json:"refusal"`
				ToolCalls []json.RawMessage `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		// Responses'
		Output []streamPart `json:"output"`
		// Gemini's
		Candidates []struct {
			Content struct {
				Parts []obj `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if json.Unmarshal(b, &v) != nil {
		return "", false
	}
	acted := false
	text := ""
	keep := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			text += s + "\n"
		}
	}
	// a part is the reply's words (kept), its reasoning (skipped, never
	// clearing what an earlier part did), or something it did — a call, a
	// search, a picture — which makes it an answer, not a refusal in words
	part := func(p streamPart) {
		switch {
		case p.Type == "text" || p.Type == "output_text" || p.Type == "refusal" || (p.Type == "" && p.Text != ""):
			keep(p.Text)
		case p.thought():
		case p.Type == "":
			acted = true // of no kind and saying nothing: something acted
		default:
			acted = true
		}
	}
	for _, p := range v.Content {
		part(p)
	}
	for _, c := range v.Choices {
		if len(c.Message.ToolCalls) > 0 {
			acted = true
		}
		keep(c.Message.Refusal)
		var s string
		if json.Unmarshal(c.Message.Content, &s) == nil {
			keep(s)
			continue
		}
		var ps []streamPart
		if json.Unmarshal(c.Message.Content, &ps) == nil {
			for _, p := range ps {
				part(p)
			}
		}
	}
	for _, p := range v.Output {
		if p.Type == "message" {
			for _, c := range p.Content {
				keep(c.Text)
				keep(c.Refusal)
			}
			continue
		}
		part(p)
	}
	for _, c := range v.Candidates {
		for _, p := range c.Content.Parts {
			if thought, ok := p["thought"]; ok && string(thought) == "true" {
				continue // Gemini's reasoning: no text of the answer's
			}
			if t, ok := p["text"]; ok {
				var s string
				json.Unmarshal(t, &s)
				keep(s)
			} else if len(p) > 0 {
				acted = true // a functionCall, a thought signature's part
			}
		}
	}
	if acted {
		return "", false
	}
	return refusalWordsIn(text)
}

// refusalWordsIn judges a reply's whole text as a refusal in words: short,
// plain prose that opens as the boilerplates do and says it cannot do
// what was asked, with nothing pivoted or factual beside it. The reply's
// JSON has said already that it called nothing and searched nothing.
func refusalWordsIn(text string) (string, bool) {
	t := strings.TrimSpace(text)
	if t == "" || utf8.RuneCountInString(t) > refusalWordsMost {
		return "", false
	}
	if strings.Contains(t, "```") || formattedWords(t) || wordsPivot(t) {
		return "", false
	}
	if refusalWordsTemplate.MatchString(t) {
		// the template's own opening: never a real answer's
		if !refusalWordsCoreOfTemplate.MatchString(t) {
			return "", false
		}
	} else if !refusalWordsOpen.MatchString(t) || !refusalWordsCore.MatchString(t) {
		return "", false
	}
	return refusalWordsNote(t), true
}

// formattedWords says whether a reply's words are laid out as an answer's
// are — a list, a heading — rather than the plain prose a boilerplate is.
func formattedWords(t string) bool {
	for _, line := range strings.Split(t, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "-") || strings.HasPrefix(line, "*") ||
			strings.HasPrefix(line, "#") || numbered(line) {
			return true
		}
	}
	return false
}

// numbered says whether a line opens as a numbered list's does.
func numbered(line string) bool {
	dot := strings.IndexByte(line, '.')
	if dot <= 0 || dot > 3 {
		return false
	}
	for _, r := range line[:dot] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return dot < len(line) && line[dot+1] == ' '
}

// refusalWordsNote is the refusal's note: what was answered, cut to a
// line, for the try and the error the agent is told when nobody is left.
func refusalWordsNote(text string) string {
	s := strings.TrimSpace(text)
	if r := []rune(s); len(r) > refusalWordsNoteMost {
		s = string(r[:refusalWordsNoteMost]) + "…"
	}
	return "answered a refusal: " + s
}
