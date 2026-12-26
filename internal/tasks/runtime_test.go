package tasks

import (
	"slices"
	"testing"

	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/variables"
)

func TestSetRegistration(t *testing.T) {
	t.Run("extra variables mask", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		hosts := map[string]*inventory.Host{"localhost": rs.Status.Hosts["localhost"]}
		extra := variables.Sources{Extra: map[string]any{"greeting": "cli-wins"}}
		rs.Status = state.NewRunStatus(hosts, extra, rs.Runtime)
		ts := mustDecodeTasks(t, "- !set\n  vars:\n    greeting: hi\n")

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if got := rs.Status.HostVariables["localhost"]["greeting"]; got != "cli-wins" {
			t.Fatalf("greeting = %#v, want the CLI extra-var to keep masking the save", got)
		}
		if got := rs.Runtime["localhost"]["greeting"]; got != "hi" {
			t.Fatalf("Runtime[greeting] = %#v, want the assignment itself to persist independently", got)
		}
	})

	t.Run("swaps and saves", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		ts := mustDecodeTasks(t, `
- !set
  vars: {a: 1, b: 2, config: {old: true}}
- !set
  vars: {a: "{{ .b }}", b: "{{ .a }}", config: {new: true}}
  save: swap
- !set
  vars: {a: 3}
  report: {failed: true}
  and: {errors: ignore}
  save: rejected
- !set
  vars: {changed: custom}
  save: result
`)

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatal(err)
		}
		v := rs.Runtime["localhost"]
		config, _ := v["config"].(map[string]any)
		swap, _ := v["swap"].(map[string]any)
		rejected, _ := v["rejected"].(map[string]any)
		result, _ := v["result"].(map[string]any)
		if v["a"] != 2 || v["b"] != 1 || swap["a"] != 2 || swap["b"] != 1 {
			t.Errorf("runtime = %v, want swapped values in host and save", v)
		}
		if host := rs.Status.HostVariables["localhost"]; host["a"] != 2 || host["b"] != 1 {
			t.Errorf("host variables = %v, want swapped values", host)
		}
		if len(config) != 1 || config["new"] != true {
			t.Errorf("config = %v, want only new=true", config)
		}
		if host, _ := rs.Status.HostVariables["localhost"]["config"].(map[string]any); len(host) != 1 || host["new"] != true {
			t.Errorf("host config = %v, want only new=true", host)
		}
		if rejected["failed"] != true {
			t.Errorf("rejected = %v, want saved failure", rejected)
		}
		if v["changed"] != "custom" || result["changed"] != false {
			t.Errorf("runtime = %v, want distinct variable and outcome", v)
		}
	})
}

func TestFactsRegistration(t *testing.T) {
	t.Run("commits successful reads", func(t *testing.T) {
		stubDiscovery(t)
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		ts := mustDecodeTasks(t, `
- !facts {gather: hostname, save: first}
- !facts {gather: arch, with: {condition: "false"}, save: skipped}
- !facts {gather: arch, report: {failed: true}, and: {errors: ignore}, save: rejected}
`)
		more := mustDecodeTasks(t, "- !facts {gather: arch}")

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatal(err)
		}
		v := rs.Runtime["localhost"]
		facts, _ := v["gear_facts"].(map[string]any)
		if len(facts) != 1 || facts["hostname"] != "web01" {
			t.Errorf("facts = %v, want only the original hostname", facts)
		}
		first, _ := v["first"].(map[string]any)
		skipped, _ := v["skipped"].(map[string]any)
		rejected, _ := v["rejected"].(map[string]any)
		if first["hostname"] != "web01" || first["changed"] != false || skipped["skipped"] != true || rejected["failed"] != true {
			t.Errorf("runtime = %v, want successful, skipped and failed saves", v)
		}
		if err := more.Run(t.Context(), rs); err != nil {
			t.Fatal(err)
		}
		facts, _ = rs.Status.HostVariables["localhost"]["gear_facts"].(map[string]any)
		if facts["hostname"] != "web01" || facts["arch"] == nil {
			t.Errorf("facts = %v, want hostname retained beside arch", facts)
		}
	})

	t.Run("check mode", func(t *testing.T) {
		stubDiscovery(t)
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		rs.ParsedFlags.CheckMode = true
		ts := mustDecodeTasks(t, "- !facts {gather: hostname, save: result}")

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatal(err)
		}
		vars := rs.Status.HostVariables["localhost"]
		facts, _ := vars["gear_facts"].(map[string]any)
		result, _ := vars["result"].(map[string]any)
		if facts["hostname"] != "web01" || result["hostname"] != "web01" || result["changed"] != false {
			t.Errorf("facts = %v, result = %v, want unchanged discovery of web01", facts, result)
		}
	})
}

func TestSensitiveRegistration(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "localhost")
	first := mustDecodeTasks(t, `
- !set
  vars:
    password: demo-token
    nested: {label: [deep-token], count: 8080, enabled: true}
    typed: '{{ split "typed-token,other-token" "," }}'
  output: {sensitive: true}
  report: {failed: 'ne .password "demo-token"'}
  save: credentials
- !set {vars: {copy: "{{ .password }}"}}
- !set {vars: {password: replaced}}
`).Scoped("", nil, nil, nil, nil)
	later := mustDecodeTasks(t, `
- !echo {msg: "{{ .copy }} {{ .credentials.password }} {{ index .nested.label 0 }} {{ index .typed 0 }}", save: said}
- !echo {msg: "label {{ .nested.count }} {{ .nested.enabled }}"}
`).Scoped("", nil, nil, nil, nil)

	err := first.Run(t.Context(), rs)
	if err == nil {
		err = later.Run(t.Context(), rs)
	}
	rs.Stop()

	if err != nil {
		t.Fatal(err)
	}
	var messages []string
	for _, event := range sink.events() {
		if e, ok := event.(events.TaskEcho); ok {
			messages = append(messages, e.Message)
		}
	}
	want := []string{"******** ******** ******** ********", "label 8080 true"}
	if !slices.Equal(messages, want) {
		t.Errorf("messages = %q, want %q", messages, want)
	}
	said, _ := rs.Runtime["localhost"]["said"].(map[string]any)
	if got := said["msg"]; got != "demo-token demo-token deep-token typed-token" {
		t.Errorf("saved msg = %v, want the real values", got)
	}
}

func TestSensitiveRetries(t *testing.T) {
	for _, tt := range []struct {
		name string
		// succeeds is the attempt that exits zero.
		succeeds int
	}{
		{name: "final success", succeeds: 2},
		{name: "exhausted", succeeds: 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sink := &eventSinkSpy{}
			rs := newTestRunState(t, sink, "localhost")
			rs.Status.HostVariables["localhost"]["dir"] = t.TempDir()
			rs.Status.HostVariables["localhost"]["succeeds"] = tt.succeeds
			// Each attempt prints a different value and exits by its number.
			ts := mustDecodeTasks(t, `
- !shell
  cmd: 'echo x >> {{ .dir }}/n; n=$(wc -l < {{ .dir }}/n); echo attempt-$n; test $n -ge {{ .succeeds }}'
  output: {sensitive: true}
  and: {retry: 1, delay: 0, errors: ignore}
  save: result
- !echo {msg: "attempt-1 then {{ .result.out }}"}
`).Scoped("", nil, nil, nil, nil)

			err := ts.Run(t.Context(), rs)
			rs.Stop()

			if err != nil {
				t.Fatal(err)
			}
			result, _ := rs.Runtime["localhost"]["result"].(map[string]any)
			if result["failed"] != (tt.succeeds > 2) || result["out"] != "attempt-2\n" || result["attempts"] != 2 {
				t.Errorf("saved result = %v, want the second attempt with failed=%t", result, tt.succeeds > 2)
			}
			var messages []string
			var commands int
			for _, event := range sink.events() {
				switch e := event.(type) {
				case events.TaskEcho:
					messages = append(messages, e.Message)
				case events.TaskStatus:
					commands++
					if e.Stdout != "" {
						t.Error("successful attempt published sensitive stdout")
					}
				case events.TaskFailed:
					commands++
					if e.Stdout != "" || !e.Ignored {
						t.Error("failed attempt exposed stdout or lost its ignored status")
					}
				}
			}
			if commands != 1 {
				t.Errorf("published %d command outcomes, want only the final attempt", commands)
			}
			// The first attempt's value was discarded, so it stays unmasked.
			if want := []string{"attempt-1 then ********\n"}; !slices.Equal(messages, want) {
				t.Errorf("messages = %q, want %q", messages, want)
			}
		})
	}
}
