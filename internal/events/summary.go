package events

// HostCounts tallies one host's task outcomes over a run.
type HostCounts struct {
	OK      int
	Changed int
	Failed  int
	Skipped int
	// Potential counts check-mode shell previews whose predicted change
	// could not be ruled out (D6) - distinct from Skipped, an ordinary
	// preview or condition skip, and from Changed, a predicted change
	// backed by query evidence.
	Potential int
}

// Tally accumulates per-host outcomes in delivery order.
type Tally struct {
	hosts map[string]*HostCounts
}

// NewTally returns an empty Tally.
func NewTally() *Tally {
	return &Tally{hosts: make(map[string]*HostCounts)}
}

// Record adds one outcome for host to the tally.
func (t *Tally) Record(host string, v Verdict) {
	c, ok := t.hosts[host]
	if !ok {
		c = &HostCounts{}
		t.hosts[host] = c
	}
	switch v {
	case VerdictOK:
		c.OK++
	case VerdictChanged:
		c.Changed++
	case VerdictFailed:
		c.Failed++
	case VerdictSkipped:
		c.Skipped++
	case VerdictPotential:
		c.Potential++
	}
}

// Counts returns a snapshot of every host's HostCounts.
func (t *Tally) Counts() map[string]HostCounts {
	out := make(map[string]HostCounts, len(t.hosts))
	for host, c := range t.hosts {
		out[host] = *c
	}
	return out
}

// Summary renders the tally as the Summary event.
func (t *Tally) Summary() Summary {
	return Summary{Counts: t.Counts()}
}

// Handle counts predicted changes in check mode and actual changes otherwise.
func (t *Tally) Handle(env Envelope) {
	switch e := env.Event.(type) {
	case TaskEcho:
		t.Record(e.Host, e.Verdict)
	case TaskDebug:
		t.Record(e.Host, e.Verdict)
	case TaskStatus:
		t.Record(e.Host, e.Verdict)
	case TaskFailed:
		if !e.Diagnostic {
			t.Record(e.Host, VerdictFailed)
		}
	case HostConnectFailed:
		t.Record(e.Host, VerdictFailed)
	case TaskCheckStatus:
		t.Record(e.Host, e.Outcome())
	}
}
