package render

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/smahm006/gear/internal/events"
)

// line is one JSON-lines record. Every event carries the run ID, a
// timestamp and elapsed time; playbook and play are tracked statefully
// from the events that announce them, since task-scoped events don't
// repeat that context themselves.
type line struct {
	Diagnostic      bool                         `json:"diagnostic,omitempty"`
	Iteration       int                          `json:"iteration,omitempty"`
	PredictedChange *bool                        `json:"predicted_change,omitempty"`
	Potential       bool                         `json:"potential,omitempty"`
	RunID           string                       `json:"run_id"`
	Time            time.Time                    `json:"time"`
	Elapsed         float64                      `json:"elapsed_seconds"`
	Kind            string                       `json:"kind"`
	Playbook        string                       `json:"playbook,omitempty"`
	Play            string                       `json:"play,omitempty"`
	Role            string                       `json:"role,omitempty"`
	Task            string                       `json:"task,omitempty"`
	Host            string                       `json:"host,omitempty"`
	Verdict         string                       `json:"verdict,omitempty"`
	Changes         []string                     `json:"changes,omitempty"`
	Command         string                       `json:"command,omitempty"`
	Stdout          string                       `json:"stdout,omitempty"`
	Stderr          string                       `json:"stderr,omitempty"`
	RC              *int                         `json:"rc,omitempty"`
	Message         string                       `json:"message,omitempty"`
	Error           string                       `json:"error,omitempty"`
	Ignored         bool                         `json:"ignored,omitempty"`
	Counts          map[string]events.HostCounts `json:"counts,omitempty"`
	Vars            map[string]interface{}       `json:"vars,omitempty"`
}

// JSONL writes one JSON object per event, off unless the caller wires it
// up - gear does so only when --log or GEAR_LOG is set.
type JSONL struct {
	enc       *json.Encoder
	runID     string
	start     time.Time
	verbosity int

	playbook, play string
}

// NewJSONL returns a JSONL writing to w, stamping every line with runID and
// an elapsed time measured from start. verbosity gates the same events
// Plain hides below -v (D22) - a log file honours the same threshold as
// the terminal, rather than always capturing everything.
func NewJSONL(w io.Writer, runID string, start time.Time, verbosity int) *JSONL {
	return &JSONL{enc: json.NewEncoder(w), runID: runID, start: start, verbosity: verbosity}
}

// Handle implements events.Sink.
func (j *JSONL) Handle(env events.Envelope) {
	l := line{
		RunID:   j.runID,
		Time:    env.Time,
		Elapsed: env.Time.Sub(j.start).Seconds(),
	}

	switch e := env.Event.(type) {
	case events.PlaybookStart:
		j.playbook = e.Playbook
		l.Kind = "playbook_start"
	case events.PlayStart:
		j.play = e.Play
		l.Kind = "play_start"
	case events.RoleStart:
		l.Role = e.Role
		l.Kind = "role_start"
	case events.TaskBanner:
		if e.Debug && j.verbosity < 1 {
			return
		}
		l.Kind = "task_banner"
		l.Role = e.Role
		l.Task = e.Task
	case events.NotificationPreview:
		l.Kind = "notification_preview"
		l.Host, l.Role, l.Task = e.Host, e.Role, e.Task
		l.Message = e.Name
		l.Potential = e.Potential
	case events.TaskCheckStatus:
		l.PredictedChange = e.PredictedChange
		l.Potential = e.Potential
		l.Message = e.Message
		l.Kind = "task_check_status"
		l.Host = e.Host
		l.Role = e.Role
		l.Task = e.Task
		l.Verdict = e.Verdict.String()
		l.Changes = e.Changes
	case events.TaskStatus:
		l.Kind = "task_status"
		l.Host = e.Host
		l.Role = e.Role
		l.Task = e.Task
		l.Verdict = e.Verdict.String()
		l.Changes = e.Changes
		l.Command = e.Command
		l.Stdout = e.Stdout
		l.Stderr = e.Stderr
		if e.Command != "" {
			l.RC = &e.RC
		}
	case events.TaskEcho:
		l.Kind = "task_echo"
		l.Iteration = e.Iteration
		l.Verdict = e.Verdict.String()
		l.Host = e.Host
		l.Role = e.Role
		l.Task = e.Task
		l.Message = e.Message
	case events.TaskDebug:
		if j.verbosity < 1 {
			return
		}
		l.Kind = "task_debug"
		l.Iteration = e.Iteration
		l.Verdict = e.Verdict.String()
		l.Host = e.Host
		l.Role = e.Role
		l.Task = e.Task
		l.Message = e.Message
		l.Vars, _ = jsonValue(e.Vars).(map[string]any)
	case events.TaskFailed:
		l.Diagnostic = e.Diagnostic
		l.Kind = "task_failed"
		l.Host = e.Host
		l.Role = e.Role
		l.Task = e.Task
		l.Message = e.Message
		l.Command = e.Command
		l.Stdout = e.Stdout
		l.Stderr = e.Stderr
		if e.Command != "" {
			l.RC = &e.RC
		}
		l.Ignored = e.Ignored
	case events.HostConnectFailed:
		l.Kind = "host_connect_failed"
		l.Role = e.Role
		l.Task = e.Task
		l.Host = e.Host
		l.Error = e.Err.Error()
	case events.Warning:
		l.Kind = "warning"
		l.Message = e.Message
	case events.Summary:
		j.play = ""
		l.Kind = "summary"
		l.Counts = e.Counts
	}

	l.Playbook = j.playbook
	l.Play = j.play

	// Encode errors are silently absorbed rather than bubbled, same as
	// every other renderer: log output falling behind a run must not
	// abort the run. Vars is the only field that can hold a value JSON
	// cannot represent, and jsonValue has already converted those.
	_ = j.enc.Encode(l)
}

// jsonValue converts the YAML values encoding/json rejects - mappings with
// non-string keys and non-finite floats - to text. One of them anywhere in
// a dump would otherwise drop the whole event from the log.
func jsonValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, nested := range v {
			out[key] = jsonValue(nested)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(v))
		for key, nested := range v {
			out[fmt.Sprint(key)] = jsonValue(nested)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, nested := range v {
			out[i] = jsonValue(nested)
		}
		return out
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Sprint(v)
		}
	}
	return value
}
