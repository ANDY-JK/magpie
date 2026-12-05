package provider

import (
	"regexp"
	"strings"
)

// CompareIdentity says whether a model's self-report (self) agrees with the
// label it was asked as (sent): "same", "different" or "unknown". It is a
// self-report, not proof — a relay can answer any name — so "different"
// only says the answer and the label name two different models.
//
// The comparison is by family (gpt, claude, gemini, glm, …), version
// (5.5, 4o, 3.5) and size/tier (mini, flash, 72b, opus, sonnet, high).
// A shared family is not enough: gpt-5.5 answered as GPT-4o is a different
// model, and so is GPT-5.5-mini answered as GPT-5.5. An answer that names
// no model at all ("I am an AI assistant") is unknown, never different.
func CompareIdentity(sent, self string) string {
	s, q := identityOf(sent), identityOf(self)
	if s.flat != "" && s.flat == q.flat {
		return "same"
	}
	if !s.any() || !q.any() {
		return "unknown"
	}
	if !q.named() {
		// the answer names no family, version, size or tier: a word alone
		// ("Hello") settles nothing; one the label repeats is the model
		if s.shares(q) {
			return "same"
		}
		return "unknown"
	}
	if !s.named() {
		// the label is a name no family/version/tier splits (a custom
		// alias): it agrees only when the answer repeats one of its words
		if s.shares(q) {
			return "same"
		}
		return "different"
	}
	if len(s.family) > 0 && len(q.family) > 0 && !sameIdentSet(s.family, q.family) {
		return "different"
	}
	if len(s.version) > 0 && len(q.version) > 0 && !sameIdentSet(s.version, q.version) {
		return "different"
	}
	// a size or tier the answer names must be the label's: GPT-5.5-mini is
	// not GPT-5.5, and Claude Sonnet is not Claude Opus. The label's tier
	// with none in the answer settles nothing: "I am Claude" doesn't say
	// it isn't Opus.
	if len(q.size) > 0 {
		if !sameIdentSet(s.size, q.size) {
			return "different"
		}
	} else if len(s.size) > 0 {
		return "unknown"
	}
	if len(q.tier) > 0 {
		if !sameIdentSet(s.tier, q.tier) {
			return "different"
		}
	} else if len(s.tier) > 0 {
		return "unknown"
	}
	return "same"
}

// identSet is what one label or answer names: its words folded, its family,
// version, size and tier tokens, and whatever is left as a name.
type identSet struct {
	flat    string
	family  map[string]bool
	version map[string]bool
	size    map[string]bool
	tier    map[string]bool
	name    map[string]bool
}

func newIdentSet() identSet {
	return identSet{
		family:  map[string]bool{},
		version: map[string]bool{},
		size:    map[string]bool{},
		tier:    map[string]bool{},
		name:    map[string]bool{},
	}
}

// named says the label or answer names a model, not only a bare word.
func (s identSet) named() bool {
	return len(s.family)+len(s.version)+len(s.size)+len(s.tier) > 0
}

func (s identSet) any() bool { return s.named() || len(s.name) > 0 }

// shares says s and q have a word of any kind in common.
func (s identSet) shares(q identSet) bool {
	sets := []map[string]bool{s.family, s.version, s.size, s.tier, s.name}
	those := []map[string]bool{q.family, q.version, q.size, q.tier, q.name}
	for _, a := range sets {
		for _, b := range those {
			for w := range a {
				if b[w] {
					return true
				}
			}
		}
	}
	return false
}

func sameIdentSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for w := range a {
		if !b[w] {
			return false
		}
	}
	return true
}

// identityOf folds a label or an answer into its words and its tokens.
func identityOf(s string) identSet {
	out := newIdentSet()
	out.flat = identityFlat(s)
	// the version's parts, in order: claude-opus-4-5's 4 and 5 make 4.5,
	// where qwen2.5-72b's 72b is its size, not a version
	var parts []string
	for _, w := range strings.Fields(out.flat) {
		w = strings.Trim(w, ".")
		if w == "" || identGeneric[w] {
			continue
		}
		if family, ok := identFamilies[w]; ok {
			out.family[family] = true
			continue
		}
		if identSizeWord.MatchString(w) {
			out.size[w] = true
			continue
		}
		if family, rest, ok := splitFamily(w); ok {
			out.family[family] = true
			if identSizeWord.MatchString(rest) {
				out.size[rest] = true
			} else if !identDateish(rest) {
				parts = append(parts, rest)
			}
			continue
		}
		if m := identVersionWord.FindStringSubmatch(w); m != nil {
			if !identDateish(m[1]) {
				parts = append(parts, m[1])
			}
			continue
		}
		if identTiers[w] {
			out.tier[w] = true
			continue
		}
		if len([]rune(w)) > 1 {
			out.name[w] = true
		}
	}
	if v := identityVersion(parts); v != "" {
		out.version[v] = true
	}
	return out
}

// identityVersion folds a label's version parts into one: 4 and 5 are
// 4.5, 5.5 is 5.5, and 4o keeps its o (the o is a variant, not a word).
func identityVersion(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	nums := make([]string, 0, len(parts))
	suffix := ""
	for _, p := range parts {
		for len(p) > 0 && p[len(p)-1] >= 'a' && p[len(p)-1] <= 'z' {
			suffix = p[len(p)-1:]
			p = p[:len(p)-1]
		}
		if p != "" {
			nums = append(nums, p)
		}
	}
	return strings.Join(nums, ".") + suffix
}

// identityFlat lowercases s, drops release dates, joins a version written
// with single-digit dashes (claude-opus-4-5 is 4.5) and folds every other
// separator but a dot into a space, so "Claude-Opus-4-5" and "Claude Opus
// 4.5" read alike while qwen2.5-72b keeps its size apart.
func identityFlat(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = identDate.ReplaceAllString(s, " ")
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '-' && i > 0 && i+1 < len(s) && isIdentDigit(s[i-1]) && isIdentDigit(s[i+1]) {
			j := i + 1
			for j < len(s) && isIdentDigit(s[j]) {
				j++
			}
			if j == i+2 {
				b.WriteByte('.')
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return strings.Join(strings.FieldsFunc(b.String(), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.')
	}), " ")
}

func isIdentDigit(c byte) bool { return c >= '0' && c <= '9' }

// splitFamily splits a family and its version written together ("qwen2.5",
// "llama3", "deepseekv3.2") into the family and the rest.
func splitFamily(w string) (family, rest string, ok bool) {
	if m := identFamilyVersion.FindStringSubmatch(w); m != nil {
		if f, ok := identFamilies[m[1]]; ok {
			return f, m[2], true
		}
	}
	if m := identFamilyVVersion.FindStringSubmatch(w); m != nil {
		if f, ok := identFamilies[m[1]]; ok {
			return f, m[2], true
		}
	}
	return "", "", false
}

// identDateish says a numeric token is a date or snapshot, not a version:
// 20251101, 2025.11.01 and gpt-4-0613's 0613 are the vendor's release
// stamp, not the model.
func identDateish(v string) bool {
	digits := 0
	for _, r := range v {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r != '.':
			return false
		}
	}
	return digits >= 4
}

var (
	identDate           = regexp.MustCompile(`(?:19|20)\d{2}[-.]?\d{2}[-.]?\d{2}`)
	identVersionWord    = regexp.MustCompile(`^v?(\d+(?:\.\d+)*[a-z]?)$`)
	identSizeWord       = regexp.MustCompile(`^\d+(?:\.\d+)?[bm]$`)
	identFamilyVersion  = regexp.MustCompile(`^([a-z]+)(\d+(?:\.\d+)*[a-z]?)$`)
	identFamilyVVersion = regexp.MustCompile(`^([a-z]+)v(\d+(?:\.\d+)*[a-z]?)$`)
)

// identFamilies folds the ways a family is written to one word.
var identFamilies = map[string]string{
	"gpt": "gpt", "chatgpt": "gpt", "codex": "gpt",
	"claude":  "claude",
	"gemini":  "gemini",
	"gemma":   "gemma",
	"glm":     "glm",
	"qwen":    "qwen",
	"llama":   "llama",
	"mistral": "mistral", "mixtral": "mistral",
	"deepseek": "deepseek",
	"grok":     "grok",
	"kimi":     "kimi",
	"doubao":   "doubao",
	"ernie":    "ernie",
	"minimax":  "minimax",
	"yi":       "yi",
	"phi":      "phi",
	"command":  "command",
	"nova":     "nova",
	"o1":       "o1",
	"o3":       "o3",
	"o4":       "o4",
}

// identTiers are the size/level words a model's name carries.
var identTiers = map[string]bool{
	"mini": true, "nano": true, "small": true, "medium": true,
	"flash": true, "lite": true, "air": true, "turbo": true,
	"pro": true, "max": true, "plus": true, "ultra": true,
	"sonnet": true, "opus": true, "haiku": true,
	"thinking": true, "reasoner": true,
	"high": true, "low": true, "base": true,
}

// identGeneric are the words an answer uses about itself rather than about
// a model: "I am a large language model trained by OpenAI" names none.
var identGeneric = map[string]bool{
	"i": true, "am": true, "an": true, "a": true, "the": true,
	"is": true, "it": true, "its": true, "as": true, "this": true,
	"that": true, "you": true, "your": true, "here": true,
	"ai": true, "assistant": true, "language": true, "model": true,
	"large": true, "llm": true, "chatbot": true, "bot": true,
	"based": true, "powered": true, "built": true, "made": true,
	"trained": true, "created": true, "developed": true,
	"from": true, "by": true, "with": true, "and": true, "of": true, "to": true,
	"my": true, "name": true, "called": true, "known": true,
	"version": true, "release": true, "preview": true,
	"openai": true, "anthropic": true, "google": true, "deepmind": true,
	"meta": true, "microsoft": true, "zhipu": true, "z.ai": true,
	"alibaba": true, "baidu": true, "tencent": true, "bytedance": true,
	"moonshot": true, "xai": true, "nvidia": true, "amazon": true,
	"aws": true, "cohere": true,
}
