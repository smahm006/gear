package variables

// Runtime holds one host's assignments across plays.
type Runtime map[string]any

// Save keeps independent snapshots for later plays and the current play.
// Extra variables mask assignments in the current view.
func (r Runtime) Save(values, effective, extra map[string]any) {
	for key, value := range values {
		r[key] = Copy(value)
		if _, masked := extra[key]; !masked {
			effective[key] = Copy(value)
		}
	}
}

// View overlays effective values on a private set of defaults. Runtime
// assignments replace entire mappings, including any inherited defaults.
func (r Runtime) View(defaults, effective map[string]any) map[string]any {
	for key := range r {
		delete(defaults, key)
	}
	Overlay(defaults, effective)
	return defaults
}
