package variables

import "fmt"

// HostInput carries the resolved inventory values and their original layers.
type HostInput struct {
	Name   string
	Values map[string]any
	Layers []map[string]any
}

// File preserves load order and source context for conflict warnings.
type File struct {
	Path   string
	Values map[string]any
}

// Sources groups the per-play inputs in increasing precedence.
type Sources struct {
	Files         []File
	Inline, Extra map[string]any
}

// Resolved holds a host's effective variables and conflict warnings.
type Resolved struct {
	Values   map[string]any
	Warnings []DuplicateWarning
}

// Resolve applies each file separately. Pre-merging files can
// resurrect a weaker mapping when an intervening value cleared it.
func (p Sources) Resolve(host HostInput, runtime map[string]any) *Resolved {
	layers := NewLayers()
	layers.Apply(host.Values, TierHostVars, fmt.Sprintf("host %q", host.Name))
	for _, file := range p.Files {
		layers.Apply(file.Values, TierVarsFiles, fmt.Sprintf("vars_files %q", file.Path))
	}
	layers.Apply(p.Inline, TierPlayVars, "play vars")
	layers.Apply(runtime, TierRuntime, "runtime")
	layers.Apply(p.Extra, TierExtraVars, "extra-vars")
	return &layers.Resolved
}

// ScopedDefaults drops defaults masked by a scalar, list or null in any
// intermediate layer. The final host view alone cannot reveal these resets.
func (p Sources) ScopedDefaults(host HostInput, defaults map[string]any) map[string]any {
	out := Merge(defaults)
	if len(out) == 0 {
		return out
	}
	for _, layer := range host.Layers {
		pruneDefaults(out, layer)
	}
	pruneDefaults(out, host.Values)
	for _, file := range p.Files {
		pruneDefaults(out, file.Values)
	}
	return out
}

func pruneDefaults(defaults, layer map[string]any) {
	for key, value := range defaults {
		override, found := layer[key]
		if !found {
			continue
		}
		base, base_ok := value.(map[string]any)
		overlay, overlay_ok := override.(map[string]any)
		if base_ok && overlay_ok {
			pruneDefaults(base, overlay)
		} else {
			delete(defaults, key)
		}
	}
}
