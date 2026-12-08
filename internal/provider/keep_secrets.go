package provider

import (
	"maps"
	"regexp"
	"slices"
	"strings"
)

var secretHeader = regexp.MustCompile(`(?i)auth|key|token|secret|cookie|session|password`)

// SecretHeader reports whether a header or an environment variable by that
// name looks like it holds a key: what a backup without keys leaves empty.
func SecretHeader(name string) bool { return secretHeader.MatchString(name) }

// keyHost is raw's scheme and host, the place a key is sent: a path or a
// query is that host's own, and a URL typed without a scheme is https as
// normalize stores it. "" for no address, or one that doesn't parse.
func keyHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw != "" && !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	return SchemeHost(raw)
}

// keyHosts are the places saving p sends its key: each protocol's base (a
// preset's own where the editor leaves it out), its decision API, its model
// list and its balance URL.
func keyHosts(p Provider) map[string]bool {
	out := map[string]bool{}
	for _, raw := range []string{p.Base(Chat), p.Base(Responses), p.Base(Anthropic),
		p.Base(Gemini), p.Decide, p.ModelsURL, p.BalanceURL} {
		if h := keyHost(raw); h != "" {
			out[h] = true
		}
	}
	return out
}

// presetOwnsHost says host is one of the preset's own addresses: its
// endpoints or one of its region/plan choices, which the editor swaps
// without the user typing another host (a region moved, not the key sent
// somewhere new). A workspace placeholder in a Bailian address matches the
// host the editor fills in under the same scheme and suffix.
func presetOwnsHost(preset, host string) bool {
	pr := Preset(preset)
	if pr == nil {
		return false
	}
	urls := []string{pr.Chat, pr.Responses, pr.Anthropic, pr.Decide}
	for _, r := range pr.Regions {
		urls = append(urls, r.Chat, r.Responses, r.Anthropic, r.Decide)
	}
	for _, raw := range urls {
		if presetOwnsAddress(raw, host) {
			return true
		}
	}
	return false
}

// presetOwnsAddress says raw is host, or names it with a workspace
// placeholder: {WorkspaceId}.cn-beijing.maas.aliyuncs.com owns
// ws-1.cn-beijing.maas.aliyuncs.com. url.Parse refuses braces in a host,
// so the placeholder is stood in for a plain label before it is read.
func presetOwnsAddress(raw, host string) bool {
	if !strings.Contains(raw, WorkspaceID) {
		return keyHost(raw) == host
	}
	t := keyHost(strings.ReplaceAll(raw, WorkspaceID, "workspaceid"))
	i := strings.Index(t, "workspaceid")
	if i < 0 {
		return false
	}
	prefix, suffix := t[:i], t[i+len("workspaceid"):]
	if !strings.HasPrefix(suffix, ".") || strings.Contains(suffix, "/") {
		return false
	}
	// the placeholder is a label of its own: something stands there, and
	// what follows it is the preset's host
	return len(host) > len(prefix)+len(suffix) && strings.HasPrefix(host, prefix) && strings.HasSuffix(host, suffix)
}

// presetEndpointsOwned says p is on its preset's own protocol endpoints, not
// one the user put another host at: only then is a region/plan move the
// preset's own, and not a key sent somewhere new. The decision API is not a
// protocol endpoint: a custom one an editor leaves out is the preset's own
// again, and that is not the provider moving.
func presetEndpointsOwned(p Provider) bool {
	if Preset(p.Preset) == nil {
		return false
	}
	for _, raw := range []string{p.Base(Chat), p.Base(Responses), p.Base(Anthropic), p.Base(Gemini)} {
		if h := keyHost(raw); h != "" && !presetOwnsHost(p.Preset, h) {
			return false
		}
	}
	return true
}

// keyHostMoved says saving next sends the key somewhere old's key was sent
// and no longer goes: an endpoint's address was replaced, not merely
// added. A path or a query changed alone is the same host, and the key
// stays; so does it when the editor moved the provider among its own
// preset's region/plan addresses from the preset's own endpoints. An
// endpoint the save gives for the first time (a models list on another
// host, a balance URL, a decision API) keeps it too: the user typed that
// address in the same save, so it is not the old one the key was made for.
func KeyHostMoved(old, next Provider) bool {
	// a provider saved before its preset's vendor moved an endpoint is at
	// the one it is at now (moveEndpoints): read both through the same
	// normalize a load gives them, or an untouched provider's next save
	// looks like a host move. Clones, as normalize moves a key's plan and
	// adds APIs in the maps and slices the callers passed.
	old, next = normalize(old.clone()), normalize(next.clone())
	samePreset := old.Preset != "" && old.Preset == next.Preset
	presetMove := samePreset && presetEndpointsOwned(old)
	for _, ep := range [][2]string{
		{old.Base(Chat), next.Base(Chat)},
		{old.Base(Responses), next.Base(Responses)},
		{old.Base(Anthropic), next.Base(Anthropic)},
		{old.Base(Gemini), next.Base(Gemini)},
		{old.Decide, next.Decide},
		{old.ModelsURL, next.ModelsURL},
		{old.BalanceURL, next.BalanceURL},
	} {
		was, now := keyHost(ep[0]), keyHost(ep[1])
		if was == "" || now == "" || was == now {
			// not sent there before (a field the save adds), not sent
			// there now, or the same place: no old key left behind
			continue
		}
		if presetMove && presetOwnsHost(next.Preset, now) {
			// the preset's own address, not another host the user typed
			continue
		}
		return true
	}
	return false
}

// clearMovedSecrets drops from p the secrets that were old's when p's
// addresses move them to another host: a key made for one address is not
// sent to another. A secret p gives that old didn't have — a key typed for
// the new address in the same save — stays; only the values carried from
// old go — a secret header (X-Api-Key, Authorization) among them. A path
// or query changed alone is the same host, and keeps them.
func ClearMovedSecrets(p, old Provider) Provider {
	if !KeyHostMoved(old, p) {
		return p
	}
	was := make(map[string]bool, len(old.Keys)+1)
	if old.Key != "" {
		was[old.Key] = true
	}
	for _, k := range old.Keys {
		if k.Key != "" {
			was[k.Key] = true
		}
	}
	if p.Key != "" && was[p.Key] {
		p.Key, p.KeyName, p.KeyProtocol, p.KeyWeight, p.KeyPlan = "", "", "", 0, ""
	}
	p.Keys = slices.DeleteFunc(slices.Clone(p.Keys), func(k KeyAccount) bool { return was[k.Key] })
	if old.BalanceToken != "" && p.BalanceToken == old.BalanceToken {
		p.BalanceToken = ""
	}
	if old.SecretAccessKey != "" && p.SecretAccessKey == old.SecretAccessKey {
		p.SecretAccessKey = ""
		if p.AccessKeyID == old.AccessKeyID {
			p.AccessKeyID = ""
		}
	}
	// a key carried in a header (X-Api-Key, Authorization) is the old
	// address's too. A header the save gives a new value, or one old didn't
	// have, stays; a map of its own before anything is deleted, as p's may
	// be shared with the caller.
	cloned := false
	for k, v := range p.Headers {
		if !SecretHeader(k) || v == "" || old.Headers[k] != v {
			continue
		}
		if !cloned {
			p.Headers, cloned = maps.Clone(p.Headers), true
		}
		delete(p.Headers, k)
	}
	return p
}

// KeepSecrets is in, as sync or a restore brings it over here, with the
// secrets that didn't come along kept from here (#1821). keyless is that
// in came from a copy without keys: its keys and its secret headers are
// here's then. An AccessKey ID and Secret, or a balance token, that in
// hasn't at all are kept when it came without keys or with the key here
// has, the same account: a magpie from before access keys were synced
// (v0.1.1142), or one the key was never given on, sends a provider with
// its key and nothing else, and taking that whole wiped the Volcengine
// and Tencent plan cards' access keys on this computer. A key of its own
// is another account's, whose access key this one's isn't. One that names
// another scheme or host than here's keeps neither here's key nor a key it
// carried from here: a key made for one address is not sent to another,
// and the provider is keyless until the new host's key is given.
func KeepSecrets(in, here Provider, keyless bool) Provider {
	if KeyHostMoved(here, in) {
		return ClearMovedSecrets(in, here)
	}
	if keyless {
		in.Key, in.KeyName, in.Keys, in.KeyProtocol, in.KeyWeight, in.KeyPlan = here.Key, here.KeyName, here.Keys, here.KeyProtocol, here.KeyWeight, here.KeyPlan
		// the headers a copy without keys left out, in a map of its own:
		// in's may be shared with the list it came in
		cloned := false
		for k, v := range here.Headers {
			if _, ok := in.Headers[k]; ok || !SecretHeader(k) {
				continue
			}
			if !cloned {
				in.Headers, cloned = maps.Clone(in.Headers), true
				if in.Headers == nil {
					in.Headers = map[string]string{}
				}
			}
			in.Headers[k] = v
		}
	}
	if !keyless && (in.Key == "" || in.Key != here.Key) {
		return in
	}
	if in.BalanceToken == "" {
		in.BalanceToken = here.BalanceToken
	}
	if in.AccessKeyID == "" && in.SecretAccessKey == "" {
		in.AccessKeyID, in.SecretAccessKey = here.AccessKeyID, here.SecretAccessKey
	}
	return in
}
