// Package render holds the Sinks that turn an events.Bus stream into
// output: Plain for the terminal, JSONL for --log/GEAR_LOG.
package render

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/smahm006/gear/internal/events"
)

// Plain renders events as human-readable text, gated by verbosity:
//
//	0   banners, per-host status, failures
//	-v  adds the command that ran
//	-vv adds the query-time verdict and which fields differ
//	-vvv adds full stdout and stderr
//
// Failures always render in full, at every level.
type Plain struct {
	w, warnings io.Writer
	verbosity   int
	task        string
	role        string
}

// NewPlain returns a Plain writing to w at the given verbosity count (0-3).
func NewPlain(w, warnings io.Writer, verbosity int) *Plain {
	return &Plain{w: w, warnings: warnings, verbosity: verbosity}
}

// Handle implements events.Sink.
func (p *Plain) Handle(env events.Envelope) {
	switch e := env.Event.(type) {
	case events.PlaybookStart:
		fmt.Fprintf(p.w, "PLAYBOOK [%s]\n", e.Playbook)
	case events.PlayStart:
		fmt.Fprintf(p.w, "PLAY [%s]\n", e.Play)
	case events.RoleStart:
		fmt.Fprintf(p.w, "ROLE [%s]\n", e.Role)
	case events.TaskBanner:
		if e.Debug && p.verbosity < 1 {
			return
		}
		p.task, p.role = e.Task, e.Role
		fmt.Fprintf(p.w, "TASK [%s]\n", e.Task)
	case events.NotificationPreview:
		kind := "predicted"
		if e.Potential {
			kind = "potential"
		}
		fmt.Fprintf(p.w, "  %s: %s notification %q\n", p.label(e.Host, e.Role, e.Task), kind, e.Name)
	case events.TaskCheckStatus:
		p.handleCheckStatus(e)
	case events.TaskStatus:
		p.handleStatus(e)
	case events.TaskEcho:
		fmt.Fprintf(p.w, "  %s: %s\n", p.presentationLabel(e.Host, e.Role, e.Task, e.Iteration), e.Message)
	case events.TaskDebug:
		p.handleDebug(e)
	case events.TaskFailed:
		p.handleFailed(e)
	case events.HostConnectFailed:
		fmt.Fprintf(p.w, "  %s: connection failed: %v\n", p.label(e.Host, e.Role, e.Task), e.Err)
	case events.Warning:
		fmt.Fprintln(p.warnings, "warning:", e.Message)
	case events.Summary:
		p.handleSummary(e)
	}
}

func (p *Plain) handleCheckStatus(e events.TaskCheckStatus) {
	if p.verbosity < 2 {
		return
	}
	fmt.Fprintf(p.w, "  %s: check %s%s (%s)\n", p.label(e.Host, e.Role, e.Task), e.Verdict, changesSuffix(e.Changes), e.Outcome())
	if e.Message != "" {
		fmt.Fprintf(p.w, "    %s\n", e.Message)
	}
}

func (p *Plain) handleStatus(e events.TaskStatus) {
	fmt.Fprintf(p.w, "  %s: %s%s\n", p.label(e.Host, e.Role, e.Task), e.Verdict, changesSuffix(e.Changes))
	if p.verbosity >= 1 && e.Command != "" {
		fmt.Fprintf(p.w, "    $ %s\n", e.Command)
	}
	if p.verbosity >= 3 {
		writeOutput(p.w, e.Stdout, e.Stderr, e.Truncation)
	}
}

func (p *Plain) presentationLabel(host, role, task string, iteration int) string {
	label := p.label(host, role, task)
	if iteration == 0 {
		return label
	}
	return fmt.Sprintf("%s [iteration %d]", label, iteration)
}

func (p *Plain) handleDebug(e events.TaskDebug) {
	if p.verbosity < 1 {
		return
	}
	label := p.presentationLabel(e.Host, e.Role, e.Task, e.Iteration)
	if e.Verdict == events.VerdictSkipped {
		fmt.Fprintf(p.w, "  %s: skipped\n", label)
		return
	}
	fmt.Fprintf(p.w, "  %s: DEBUG\n", label)
	if e.Message != "" {
		fmt.Fprintf(p.w, "    %s\n", e.Message)
		return
	}
	for _, name := range slices.Sorted(maps.Keys(e.Vars)) {
		fmt.Fprintf(p.w, "    %s: %v\n", name, e.Vars[name])
	}
}

func (p *Plain) handleFailed(e events.TaskFailed) {
	label := "FAILED"
	if e.Ignored {
		label = "FAILED (ignored)"
	}
	fmt.Fprintf(p.w, "  %s: %s: %s\n", p.label(e.Host, e.Role, e.Task), label, e.Message)
	if e.Command != "" {
		fmt.Fprintf(p.w, "    $ %s\n", e.Command)
	}
	writeOutput(p.w, e.Stdout, e.Stderr, e.Truncation)
}

func (p *Plain) handleSummary(e events.Summary) {
	fmt.Fprintln(p.w, "SUMMARY")
	for _, host := range slices.Sorted(maps.Keys(e.Counts)) {
		c := e.Counts[host]
		fmt.Fprintf(p.w, "  %-20s ok=%d changed=%d failed=%d skipped=%d potential=%d\n",
			host, c.OK, c.Changed, c.Failed, c.Skipped, c.Potential)
	}
}

func changesSuffix(changes []string) string {
	if len(changes) == 0 {
		return ""
	}
	return " (" + strings.Join(changes, ", ") + ")"
}

func writeOutput(w io.Writer, stdout, stderr string, truncation events.Truncation) {
	if truncation.StdoutOmitted {
		truncation.StdoutDiscarded = 0
	}
	writeStream(w, "stdout", stdout, truncation.StdoutDiscarded)
	writeStream(w, "stderr", stderr, truncation.StderrDiscarded)
}

// writeStream prints the notice on its own line, after the data it describes.
func writeStream(w io.Writer, name, data string, discarded int) {
	if data != "" {
		// A bounded prefix can end inside a character.
		fmt.Fprintf(w, "    %s: %s\n", name, strings.ToValidUTF8(data, "\uFFFD"))
	}
	if discarded > 0 {
		fmt.Fprintf(w, "    ... [%s truncated %d bytes]\n", name, discarded)
	}
}

// In host order, a host may finish a task after a later banner was printed.
func (p *Plain) label(host, role, task string) string {
	if (role == "" && task == "") || (role == p.role && task == p.task) {
		return host
	}
	if role != "" {
		task = role + "/" + task
	}
	return host + " [" + task + "]"
}
