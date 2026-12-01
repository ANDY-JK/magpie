// Package doctor is the Doctor page: the gateway's safety, performance and
// load, this machine's own load and the models' health, in five second-level
// tabs (verdict, security, performance, host, models). It reads what the
// window already has (the providers list, the ledger, the busy table, the
// process sampler, the masking summary, the caller keys and the plugin
// list) and changes nothing: every change belongs to the page that owns it.
package doctor

import "github.com/yetone/magpie/internal/pluginrt"

func init() {
	pluginrt.Register(pluginrt.Manifest{
		ID: "doctor", API: "^1", Requires: []string{"window"},
		Name: "Doctor", Sub: "Safety, performance and load of the gateway, this machine and the models",
		Parts:  []pluginrt.Part{{Slot: "nav.page", Key: "doctor"}},
		Client: []string{"i18n.js", "client.js"},
	})
}
