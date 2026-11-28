package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// PluginView is one plugin an agent application has installed here. The
// library reads it from the folder that app keeps its plugins in and lists it
// read-only: it is the agent's plugin, not magpie's (magpie's own live on the
// Plugins page, another thing), and magpie neither installs nor removes one,
// each app having its own way.
type PluginView struct {
	// Name is the plugin's own name when its manifest says one, else the
	// folder it is in.
	Name string `json:"name"`
	// Version is its manifest's version, "" when the manifest says none.
	Version string `json:"version,omitempty"`
	// Agent is the agent application the plugin belongs to, AgentName its name.
	Agent     string `json:"agent"`
	AgentName string `json:"agentName"`
	// Path is where the plugin is.
	Path string `json:"path"`
}

// pluginManifests are the files an installed plugin names itself in, in the
// shapes the apps here use: Claude Code's plugin.json (also under
// .claude-plugin/), an editor extension's package.json, Zed's extension.json.
var pluginManifests = []string{
	"plugin.json",
	".claude-plugin/plugin.json",
	".codex-plugin/plugin.json",
	"package.json",
	"extension.json",
	"manifest.json",
}

const (
	// pluginWalkDepth bounds how deep below a plugin root a plugin may sit.
	// Claude Code's marketplaces/<market>/plugins/<name>/plugin.json is four.
	pluginWalkDepth = 5
	// pluginLimit bounds one root's list: an extensions folder can hold
	// hundreds, and the page needs a page, not a dump.
	pluginLimit = 200
)

// pluginsOf is the View's Plugins: each agent's own plugin folder read once,
// read-only. An agent with no folder declared, or none on this machine厮, adds
// nothing.
func pluginsOf(targets []*Target) []PluginView {
	out := []PluginView{}
	seen := map[string]bool{}
	for _, t := range targets {
		if t.Plugins == "" {
			continue
		}
		for _, p := range scanPlugins(t.Plugins) {
			if seen[p.path] {
				continue
			}
			seen[p.path] = true
			out = append(out, PluginView{
				Name:      p.name,
				Version:   p.version,
				Agent:     t.Agent.ID,
				AgentName: t.Agent.Name,
				Path:      p.path,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Agent != out[j].Agent {
			return out[i].Agent < out[j].Agent
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

type foundPlugin struct{ name, version, path string }

// scanPlugins reads root's plugins: every folder below it that holds one of
// pluginManifests is a plugin, and a plugin's own folder is not walked again.
// A root with no manifest anywhere is read as one plugin a direct child (the
// flat shape some apps keep), so either layout lists its plugins. A root that
// isn't there is no plugin at all.
func scanPlugins(root string) []foundPlugin {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out []foundPlugin
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if len(out) >= pluginLimit || depth > pluginWalkDepth {
			return
		}
		if name, version, ok := pluginManifest(dir); ok {
			out = append(out, foundPlugin{name: name, version: version, path: dir})
			return
		}
		kids, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range kids {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			walk(filepath.Join(dir, e.Name()), depth+1)
		}
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		walk(filepath.Join(root, e.Name()), 1)
	}
	if len(out) == 0 {
		// no manifest anywhere: the root's own children are the plugins
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			out = append(out, foundPlugin{name: e.Name(), path: filepath.Join(root, e.Name())})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].name) < strings.ToLower(out[j].name) })
	if len(out) > pluginLimit {
		out = out[:pluginLimit]
	}
	return out
}

// pluginManifest reads dir's manifest, when it has one: the plugin's name (its
// folder when the manifest names none) and version.
func pluginManifest(dir string) (name, version string, ok bool) {
	for _, m := range pluginManifests {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(m)))
		if err != nil {
			continue
		}
		var v map[string]any
		if json.Unmarshal(b, &v) != nil {
			continue
		}
		name, _ = v["name"].(string)
		version, _ = v["version"].(string)
		if name == "" {
			name = filepath.Base(dir)
		}
		return name, version, true
	}
	return "", "", false
}
