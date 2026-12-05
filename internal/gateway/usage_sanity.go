package gateway

// usageSanityFactor is how far past the local estimate a vendor's count
// may go before it is taken for a lie: a relay that lost or invented a
// chunk can count ten times the request, not a hundred. The floors let a
// vendor's own hidden system prompt, tool overhead and a short reply
// through: a small request's 300 counted tokens are ordinary, not a lie.
const (
	usageSanityFactor      = 10
	usageSanityPromptFloor = 4096
	usageSanityOutputFloor = 500
)

// usageSanity reads a reply's counted usage against what the request and
// the reply magpie forwarded could hold. outBytes is the reply's bytes as
// they went to the client, the first callBodyLimit of them. promptEstimate
// is estimate(req), plus what the reply said it counted of earlier
// requests (Deferred, which the current body doesn't hold); outBytes/4
// plus the reasoning the reply counted stands for its output (a reasoning
// reply need not forward its thinking). A request with an image or a file
// leaves the prompt unjudged: estimate counts no image, and a real vision
// prompt is many times the text's tokens. A count beyond the factor, and
// past the floor, is suspect: sane is then cut to the local estimates for
// scoring, and the record is marked SuspectUsage so a key's window counts
// the local bounds, not the vendor's number (#relay-1).
func usageSanity(req *Request, call Call, outBytes int) (sane Usage, promptEstimate, outputEstimate int, suspect bool) {
	sane = call.Usage.billed()
	judgePrompt := !requestHasMedia(req)
	if judgePrompt {
		promptEstimate = max(estimate(req), 1)
	}
	outputEstimate = max(outBytes/4, 1)
	if d := call.Usage.Deferred; d != nil {
		if judgePrompt {
			promptEstimate += d.Input + d.CacheRead + d.CacheWrite
		}
		outputEstimate += d.Output
	}
	// a reasoning reply may not forward its thinking, and its counted
	// output includes it: the vendor's own count of it is what the reply
	// may hold
	outputEstimate += sane.Reasoning
	// a cache read is the vendor's own cached prefix — a system prompt,
	// the turns before — which may be many times the request's new text
	// without being a lie: affinity reads it as the cache it is. What the
	// request itself stands for is judged: a relay inventing a count
	// inflates the input, not the cache.
	prompt := sane.Input + sane.CacheWrite
	if judgePrompt && prompt > promptEstimate*usageSanityFactor && prompt > usageSanityPromptFloor {
		suspect = true
	}
	if sane.Output > outputEstimate*usageSanityFactor && sane.Output > usageSanityOutputFloor {
		suspect = true
	}
	if suspect {
		sane = clampUsage(sane, promptEstimate, outputEstimate)
	}
	return sane, promptEstimate, outputEstimate, suspect
}

// requestHasMedia says the request carries an image or a file, which
// estimate doesn't count as tokens: a vision prompt's count can be many
// times the text's without being a lie.
func requestHasMedia(req *Request) bool {
	for _, m := range req.Messages {
		for _, p := range m.Parts {
			if p.Kind == Image || p.Kind == File || len(p.Images) > 0 {
				return true
			}
		}
	}
	return false
}

// clampUsage cuts u's prompt and output to the local estimates, keeping
// the prompt's cache split in proportion. It is what a suspect call is
// scored and budgeted at; the record keeps the vendor's numbers beside
// them.
func clampUsage(u Usage, promptEstimate, outputEstimate int) Usage {
	prompt := u.Input + u.CacheRead + u.CacheWrite
	if promptEstimate > 0 && prompt > promptEstimate {
		u.Input = u.Input * promptEstimate / prompt
		u.CacheRead = u.CacheRead * promptEstimate / prompt
		u.CacheWrite = u.CacheWrite * promptEstimate / prompt
		if sum := u.Input + u.CacheRead + u.CacheWrite; sum < promptEstimate {
			u.Input += promptEstimate - sum
		}
		if u.CacheWrite1h > u.CacheWrite {
			u.CacheWrite1h = u.CacheWrite
		}
	}
	if outputEstimate > 0 && u.Output > outputEstimate {
		u.Output = outputEstimate
		if u.Reasoning > u.Output {
			u.Reasoning = u.Output
		}
	}
	return u
}
