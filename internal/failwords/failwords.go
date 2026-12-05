// Package failwords is the words a failed turn is read by, kept in one leaf
// so every reader says the same thing: the gateway's failure classifier and
// its stream hints (internal/gateway), the capability probe's "is this an
// answer" test (internal/provider), and the ranking's failure kinds
// (internal/usageapi). A plugin's cut or a vendor's maintenance wording is
// added here, not in each package; a consumer that keeps a different list is
// how one sentence was spared on one page and charged on the other (arch-1).
//
// It imports no magpie package: callers pass the words they already have,
// and a body that may escape non-ASCII is decoded by the caller (the
// gateway's wordsOf) before it gets here.
package failwords

import (
	"bytes"
	"regexp"
	"strings"
)

var (
	// cutWords: a plugin's own error for the turn its upstream's stream
	// died mid-call or its model wrote a call as text where no tools were
	// offered (plugins#38, #579, #2873; OrcaTerm's TEXT_CALL). "can't be
	// read" is not one: that block is whole, the model's doing. The stable
	// code is matched bare too: the log keeps it as the record's ErrType
	// ("text_tool_call"), with the vendor's message alone as Error, so a
	// reader of the log has no JSON around it to match.
	cutWords = regexp.MustCompile(`(?i)tool call, written as text, was cut short|native tool call has no name; it is not sent on as a tool|text_tool_call|wrote a tool call as text;[^"]{0,200}can't be run`)
	// noticeWords: a vendor's maintenance/upgrade wording an error carries
	// (77625's "开始更新版本啦，所以稍候再来吧！" is also served as a 200,
	// which noticeSentence reads). The generic words an ordinary answer may
	// use — 系统维护, under maintenance, temporarily unavailable — belong
	// here, where a reader tests an error, not in the 2xx test.
	noticeWords = regexp.MustCompile(`(?i)开始更新版本|更新版本.{0,20}稍候|系统维护|正在升级|服务升级|暂停服务|down for maintenance|under maintenance|service is (?:updating|upgrading)|temporarily unavailable`)
	// noticeSentence: a 2xx reply that is nothing but one vendor
	// maintenance/upgrade announcement, whole: "77625开始更新版本啦，所以稍候
	// 再来吧！". The words alone are not enough — "正在升级依赖，请稍候" and
	// "The site will be under maintenance tonight." are the user's work, and
	// noticeWords alone took them for notices. The sentence must run from
	// the first word to the last, with the vendor's numeric tag or ASCII
	// name and colon allowed in front, and end on the invitation to come
	// back.
	noticeSentence = regexp.MustCompile(`(?i)^(?:[0-9]{1,24}|[a-z][a-z0-9._-]{0,23}[：:] )?(?:` +
		`开始更新版本[^。！？.!?\n]{0,20}稍候(?:再来|再试|再试一次)?[吧哦啊呀]?` +
		`|更新版本(?:啦|了)?[^。！？.!?\n]{0,20}稍候(?:再来|再试|再试一次)?[吧哦啊呀]?` +
		`|(?:正在)?(?:升级|更新)(?:系统|服务|版本|平台)[^。！？.!?\n]{0,12}请?稍候(?:再试)?[吧哦]?` +
		`|(?:系统|服务|版本|平台)(?:正在)?(?:升级|更新)[^。！？.!?\n]{0,12}请?稍候(?:再试)?[吧哦]?` +
		`|(?:暂停服务|服务暂停)[^。！？.!?\n]{0,12}请?稍候(?:再试)?[吧哦]?` +
		`|(?:the )?(?:service|site|server|system|api) (?:is|are|will be) (?:being )?(?:updat|upgrad)(?:ed|ing)[^.!?\n]{0,40}(?:please )?(?:try again|come back|check back|retry)(?: later| soon| shortly)?` +
		`|(?:the )?(?:service|site|server|system|api) (?:is|will be) down for maintenance[^.!?\n]{0,30}(?:please )?(?:try again|come back|check back|retry)(?: later| soon| shortly)?` +
		`)[。！？.!?]?$`)
	// tooLongWords matches how vendors say a request is more than the model's
	// context holds: OpenAI's context_length_exceeded, Anthropic's "prompt is
	// too long", Volcengine's "Input exceeds the context limit", "maximum
	// context length", "context window"… and the second line, as pi
	// (packages/ai/src/utils/overflow.ts) collected them: Gemini's
	// "input token count … exceeds the maximum",
	// xAI's "maximum prompt length is", Groq's "reduce the length of the
	// messages", OpenRouter's "maximum allowed input length", Together's
	// "longer than the model's context length", llama.cpp's "available
	// context size", LM Studio's "greater than the context length", Copilot's
	// "prompt token count of", MiniMax's "context window exceeds limit",
	// Kimi's "exceeded model token limit", DS4's "configured context size",
	// z.ai's "Prompt too long" / "Prompt exceeds max length" and
	// model_context_window_exceeded, Ollama's "exceeded max context length",
	// DashScope's "Range of input length should be", "token limit exceeded",
	// a relay's own cap on one request's input, "Input token exceed the limit"
	// (#2445: B.ai, under the model's window, which another member holds).
	// "Context window is full" is how Kiro-backed relays (kiro.rs,
	// kiro2claude) say Kiro's CONTENT_LENGTH_EXCEEDS_THRESHOLD, a 400
	// (ergou0954_54426 on Discord, through a new-api relay).
	// The third line is Chinese that names the input rather than the context
	// (#4420, MYCF711): a group member's 400 "内容太长了，请精简输入或开启新对话",
	// z.ai's code 1261 "Prompt 超长", iFlytek Spark's 10907 "token数量超过上限。
	// 对话历史+问题的字数太多，需要精简输入", and "输入长度超过限制" /
	// "输入内容超过模型最大token数". Each names what was sent (内容, 输入,
	// 提示词, prompt…) beside its length, so "名称超出最大长度" (a field) or
	// "输出过长" (the reply) isn't taken; bare "token数量超过上限" isn't either,
	// as a day's allowance is said so too.
	// A relay's own cap on one request's context, under the model's window, is
	// one too: relaymoor's 400 "Free tier context limit is 272K. Shorten your
	// prompt or upgrade to Plus / Pro." (zcode's group/never-stuck). Another
	// member, or this one's paid tier, may hold the request, so the group asks
	// the next rather than ending the turn on a plain 400.
	tooLongWords = regexp.MustCompile(`(?i)context_length_exceeded|prompt is too long|input is too long|(exceeds?|exceeded|over|beyond)( the)?( model'?s?)?( maximum)? context|context (length|limit|window) (exceeded|is exceeded)|context (window )?(is )?full\b|maximum context length|too many (input |prompt )?tokens|上下文(长度)?(超|过长)|超(过|出)(了)?(模型)?(的)?(最大)?上下文` +
		`|input token count.*exceeds the maximum|maximum prompt length is \d|reduce the length of the messages|maximum allowed input length|longer than the model'?s context length|available context size|greater than the context length|prompt token count of [\d,]+ exceeds the limit|context window exceeds limit|exceeded model token limit|configured context size|prompt too long|prompt exceeds max length|context_window_exceeded|exceeded (max |maximum )?context length|range of input length should be|token limit exceeded|input tokens? (count )?(exceeds?|exceeded) (the )?(max(imum)? )?limit` +
		`|(内容|输入|文本|提示词?|prompt|问题|对话|消息)(内容|文本)?(长度)?\s*(太长|过长|超长)|字数(太多|过多)` +
		`|(内容|输入|文本|提示词?|prompt|问题|对话|消息)[^，。,.;；!！]{0,12}超(过|出)[^，。,.;；!！]{0,12}(长度|token|令牌|字数)` +
		`|(输入|提示词?|prompt)\s*的?\s*(长度|token|令牌|字数)[^，。,.;；!！]{0,8}超(过|出)` +
		`|context limit (is|of) \d+(\.\d+)? ?[kKmM]?\b`)
	// paceWords say a limit on how fast or how much, not on one prompt's size,
	// in Chinese too (#4420): "内容太长，已达到速率限制" is the momentary cap.
	paceWords = regexp.MustCompile(`(?i)rate.?limit|per (minute|hour|day)|\bTP[MD]\b|please wait|try again later|throttl|速率|频繁|频率|限流|并发|每(秒|分钟|小时|天|日)|稍后(再试|重试)`)
	// cutHintSeeds are the words that make a raw event worth parsing for a
	// retry hint. cutWords/noticeWords decide; these only skip the common
	// case cheaply.
	cutHintSeeds = [][]byte{[]byte("cut short"), []byte("can't be run"), []byte(TextCallCode)}
	// noticeSeeds are the words that make an event of a reply that has
	// begun worth reading as a possible maintenance notice (NoticeSaid):
	// every shape noticeSentence names has one of them, and a seed missing
	// would let that notice go on as the answer.
	noticeSeeds = [][]byte{
		[]byte("更新版本"), []byte("升级"), []byte("更新"),
		[]byte("暂停服务"), []byte("服务暂停"),
		[]byte("maintenance"), []byte("updat"), []byte("upgrad"),
	}
)

// TextCallCode is the stable mark in an error's JSON code; the message can be
// translated, the code cannot.
const TextCallCode = "text_tool_call"

// Cut says a message is a plugin's cut: the turn its upstream's stream died
// mid-call, or a tool call written as text where no tools were offered.
func Cut(msg string) bool { return msg != "" && cutWords.MatchString(msg) }

// Notice says a message carries a vendor's maintenance/upgrade wording.
func Notice(msg string) bool { return msg != "" && noticeWords.MatchString(msg) }

// CutBytes is Cut for a body already in memory, without a string copy.
func CutBytes(body []byte) bool { return cutWords.Match(body) }

// NoticeBytes is Notice for a body already in memory, without a string copy.
func NoticeBytes(body []byte) bool { return noticeWords.Match(body) }

// RetryableCut says a message is a plugin's cut or a vendor's maintenance
// notice: the turn is asked again, nobody rests. It is the one predicate
// shared by the gateway's failure() and its stream's retry hint.
func RetryableCut(msg string) bool { return Cut(msg) || Notice(msg) }

// NoticeSaid says a 2xx reply's whole text is one vendor maintenance/upgrade
// announcement (noticeSentence): no second sentence and no code block, and
// the sentence must be the whole reply, not a mention inside an answer. A
// tool call is not a notice either; the caller reads that from the reply's
// shape before this.
func NoticeSaid(said string) bool {
	if said == "" || strings.Contains(said, "```") {
		return false
	}
	// one sentence: an end inside the text leaves a second one, a trailing
	// one is the announcement's own.
	if strings.ContainsAny(strings.TrimRight(said, "。！？.!?"), "。！？.!?") {
		return false
	}
	return noticeSentence.MatchString(strings.TrimSpace(said))
}

// MayNotice says an event may be a vendor maintenance notice, by the words
// its shapes carry, before it is read as JSON at all.
func MayNotice(ev []byte) bool {
	for _, w := range noticeSeeds {
		if bytes.Contains(ev, w) {
			return true
		}
	}
	return false
}

// HasCutHint says a raw chunk might carry one of those events; when it
// doesn't, a stream writer can return the bytes untouched without parsing.
// The seeds skip the common cases cheaply; the regexps are the final word,
// so a family whose words are neither seed (Qoder's "no name") still gets
// its retry hint — the pre-filter must not decide differently from the
// predicate it guards.
func HasCutHint(b []byte) bool {
	for _, seed := range cutHintSeeds {
		if bytes.Contains(b, seed) {
			return true
		}
	}
	return cutWords.Match(b) || noticeWords.Match(b)
}

// Overflow says a refused request was too long for the model — a request
// error (400, 413, 422) whose words say so (tooLongWords). A caller that
// reads a body must decode its escaped strings first (the gateway's
// wordsOf).
func Overflow(status int, msg string) bool {
	if status != 400 && status != 413 && status != 422 {
		return false
	}
	return tooLong(status, msg)
}

// tooLong is whether a vendor's error says the conversation no longer fits.
// One about max_tokens is left alone: the reply's allowance, not the
// conversation, is what is too big there, and compacting won't help. Nor is
// a rate limit, however it counts ("Too many tokens, please wait", Bedrock's;
// "tokens per minute"): told the prompt is too long, Claude Code compacts,
// and again after the next one, until it gives up as thrashing.
func tooLong(status int, msg string) bool {
	if status < 400 || status >= 500 || status == 429 {
		return false
	}
	m := strings.ToLower(msg)
	if strings.Contains(m, "max_tokens") || strings.Contains(m, "max_output_tokens") || strings.Contains(m, "max_completion_tokens") {
		return false
	}
	if paceWords.MatchString(msg) {
		return false
	}
	return tooLongWords.MatchString(msg)
}
