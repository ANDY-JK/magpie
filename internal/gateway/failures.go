package gateway

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/failwords"
	"github.com/yetone/magpie/internal/plugin"
)

// The words a plugin or a vendor uses to end a turn nobody is at fault for
// live in internal/failwords: the failure classifier, the stream's error hint
// and the ranking's failure kinds read that one place, so a new plugin's cut
// or a vendor's maintenance wording is added there, not in three files.

// textCallCode is the stable mark in an error's JSON code; the message can be
// translated, the code cannot.
const textCallCode = failwords.TextCallCode

// retryableCut says a message is a plugin's cut or a vendor's maintenance
// notice: the turn is asked again, nobody rests. It is the one predicate
// shared by failure() and cutHints.write.
func retryableCut(msg string) bool { return failwords.RetryableCut(msg) }

// rawHasCutHint says a raw chunk might carry one of those events; when it
// doesn't, cutHints.write can return the bytes untouched without parsing.
func rawHasCutHint(b []byte) bool { return failwords.HasCutHint(b) }

// hostQuitWords are the local plugin host's own errors, as internal/plugin
// worded them when it quits, is already gone, or a write to it fails. They
// say nothing of the vendor or the account: the host restarts by itself
// (scenario-5). The sentinels say it first (hostFailedErr); these words are
// the fallback for an error worded elsewhere, and must not be the only way
// a host failure is recognized.
var hostQuitWords = []string{
	"the local plugin host quit",
	"the plugin host quit",
	"the plugin host is gone",
	"writing to the plugin host",
}

// hostFailed says body is the local plugin host's own failure, not a
// vendor's and not the account's.
func hostFailed(body []byte) bool {
	for _, w := range hostQuitWords {
		if bytes.Contains(body, []byte(w)) {
			return true
		}
	}
	return false
}

// hostFailedErr says err is the local plugin host's own failure by its
// sentinel, whatever words it carries: internal/plugin exports ErrHostGone
// and ErrHostQuit, and wraps them around a host that is gone, quit, or could
// not be written to. This is read before hostQuitWords, so a host that words
// its failure differently stays the host's rather than reading as a vendor's
// or the account's.
func hostFailedErr(err error) bool {
	return errors.Is(err, plugin.ErrHostGone) || errors.Is(err, plugin.ErrHostQuit)
}

// hostFailedAny says one of errs is the local plugin host's own failure by
// its sentinel, whatever words it carries: the error a reply's stream ended
// on says so even when the message is not the host's usual one.
func hostFailedAny(errs ...error) bool {
	for _, err := range errs {
		if hostFailedErr(err) {
			return true
		}
	}
	return false
}

// hostRestarting is what the agent is told when the plugin host quit: the
// host restarts by itself, and the request is asked again once it is back.
// The host's own words are kept after it, in parentheses, for a report.
const hostRestarting = "the local plugin host quit and is restarting"

// hostErr says err is the plugin host's own failure, with what the agent
// should be told; another error is returned as it came. The host's error
// stays wrapped, so a caller that reads it still recognizes the host
// (scenario-5). The sentinel is read first; the older wording is matched
// after it, for an error from elsewhere (a remote magpie, an older host).
func hostErr(err error) error {
	if err == nil || !hostFailedErr(err) && !hostFailed([]byte(err.Error())) {
		return err
	}
	return fmt.Errorf("%s (%w)", hostRestarting, err)
}

// noticeSaid says a 2xx reply's whole text is one vendor maintenance/upgrade
// announcement (failwords.NoticeSaid): no second sentence and no code block,
// and the sentence must be the whole reply, not a mention inside an answer.
func noticeSaid(said string) bool { return failwords.NoticeSaid(said) }

// noticeMost is the longest one vendor maintenance announcement can be: the
// sentence's own words plus the room noticeSentence leaves between them,
// with room to spare. Text longer than this cannot become one.
const noticeMost = 200

// noticeStarts are how a maintenance announcement begins, as noticeSentence
// writes it, with the required word after a verb kept: a normal answer that
// starts with the same verb ("正在升级依赖…") is then no beginning, while a
// reply whose first words are a prefix of one, or that begins with one, may
// still become the announcement once more of it comes.
var noticeStarts = func() []string {
	out := []string{"开始更新版本", "更新版本", "暂停服务", "服务暂停"}
	for _, noun := range []string{"系统", "服务", "版本", "平台"} {
		out = append(out,
			"正在升级"+noun, "正在更新"+noun, "升级"+noun, "更新"+noun,
			noun+"正在升级", noun+"正在更新", noun+"升级", noun+"更新")
	}
	return out
}()

// noticeSubjects and noticeVerbs begin an English announcement
// (noticeSentence's "the service is updating …", "the site will be down for
// maintenance …"): a text may still become one while it is a prefix of one
// of their pairings or begins with one.
var noticeSubjects = []string{"the service", "service", "the site", "site", "the server", "server", "the system", "system", "the api", "api"}
var noticeVerbs = []string{" is", " are", " will be"}

// noticeCouldBe says the text a reply has said so far may still become one
// whole vendor maintenance announcement (noticeSaid) once more of it comes.
// It is deliberately coarse: a false yes only holds a reply's first words
// until the next event or noticeHold, while a false no lets a notice split
// across deltas go to the agent as the answer (77625's sentence, gw-2).
func noticeCouldBe(said string) bool {
	if said == "" || strings.Contains(said, "```") || strings.Contains(said, "\n") {
		return false
	}
	if utf8.RuneCountInString(said) > noticeMost {
		return false
	}
	// one sentence: an end inside the text leaves a second one, and a notice
	// is one sentence.
	if strings.ContainsAny(strings.TrimRight(said, "。！？.!?"), "。！？.!?") {
		return false
	}
	s := strings.ToLower(strings.TrimSpace(said))
	// the vendor's tag before the sentence: digits with no separator
	// ("77625开始…"), or its ASCII name and colon ("Orca: 开始…").
	if digits := digitPrefix(s); digits > 0 && digits <= 24 {
		s = strings.TrimSpace(s[digits:])
		if s == "" {
			return true // the tag alone, so far
		}
	} else if colon := strings.IndexAny(s, "：:"); colon > 0 && colon <= 24 && asciiTag(s[:colon]) {
		s = strings.TrimSpace(s[colon+1:])
		if s == "" {
			return true
		}
	}
	for _, start := range noticeStarts {
		if strings.HasPrefix(start, s) || strings.HasPrefix(s, start) {
			return true
		}
	}
	for _, subject := range noticeSubjects {
		for _, verb := range noticeVerbs {
			start := subject + verb
			if strings.HasPrefix(start, s) {
				return true
			}
			if rest, ok := strings.CutPrefix(s, start); ok && noticeEnglishAfter(rest) {
				return true
			}
		}
	}
	return false
}

// noticeEnglishAfter says the words after an English announcement's subject
// and verb may still be its own: "updating"/"updated" …, or "down for
// maintenance". A text that says something else there ("the service is
// great") is a reply, not a notice.
func noticeEnglishAfter(rest string) bool {
	if rest == "" {
		return true
	}
	for _, said := range []string{
		" updating", " updated", " upgrading", " upgraded",
		" being updating", " being updated", " being upgrading", " being upgraded",
		" down for maintenance",
	} {
		if strings.HasPrefix(said, rest) || strings.HasPrefix(rest, said) {
			return true
		}
	}
	return false
}

// digitPrefix is how many digits s begins with.
func digitPrefix(s string) int {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i
}

// asciiTag is whether s could be the name before an announcement's colon:
// a letter, then letters, digits, '.', '_' or '-'.
func asciiTag(s string) bool {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}
