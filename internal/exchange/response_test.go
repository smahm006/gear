package exchange

import (
	"errors"
	"testing"
)

func TestBuildResult(t *testing.T) {
	for _, tc := range []struct {
		name   string
		resp   Response
		fields map[string]interface{}
	}{
		{name: "created", resp: Created},
		{name: "modified", resp: Modified},
		{name: "removed", resp: Removed},
		{name: "executed", resp: Executed, fields: map[string]interface{}{"rc": 0, "out": "hi"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &TaskResponse{Type: tc.resp, Fields: tc.fields}

			result, err := BuildResult(&TaskRequest{Type: NeedsCreation}, resp)

			if err != nil {
				t.Fatalf("BuildResult(%v): %v", tc.resp, err)
			}
			if result["changed"] != true {
				t.Errorf("changed = %v, want true", result["changed"])
			}
			if result["failed"] != false || result["skipped"] != false {
				t.Errorf("failed/skipped = %v/%v, want false/false", result["failed"], result["skipped"])
			}
			for name, want := range tc.fields {
				if result[name] != want {
					t.Errorf("result[%s] = %v, want %v", name, result[name], want)
				}
			}
		})
	}

	t.Run("matched", func(t *testing.T) {
		req, resp := &TaskRequest{Type: NeedsNothing}, &TaskResponse{Type: Validated}

		result, err := BuildResult(req, resp)

		if err != nil {
			t.Fatalf("BuildResult: %v", err)
		}
		if result["changed"] != false {
			t.Errorf("changed = %v, want false for a matched result", result["changed"])
		}
		for _, field := range []string{"changes", "msg", "skip_reason", "check_mode"} {
			if _, present := result[field]; present {
				t.Errorf("result[%s] = %v, want absent on an ordinary unchanged result", field, result[field])
			}
		}
	})

	t.Run("check preview", func(t *testing.T) {
		req := &TaskRequest{Type: NeedsModification, Changes: []string{"mode"}}
		resp := &TaskResponse{Type: Skipped, SkipReason: SkipCheckMode, CheckMode: true, Changes: req.Changes}

		result, err := BuildResult(req, resp)

		if err != nil {
			t.Fatalf("BuildResult: %v", err)
		}
		if result["changed"] != true {
			t.Error("changed = false, want true - check mode found a difference it would have fixed")
		}
		if result["skipped"] != true {
			t.Error("skipped = false, want true - check mode never actually wrote anything")
		}
		if result["check_mode"] != true {
			t.Errorf("check_mode = %v, want true", result["check_mode"])
		}
		if result["skip_reason"] != "check_mode" {
			t.Errorf("skip_reason = %v, want check_mode", result["skip_reason"])
		}
		changes, _ := result["changes"].([]any)
		if len(changes) != 1 || changes[0] != "mode" {
			t.Errorf("changes = %v, want [mode]", result["changes"])
		}
	})

	t.Run("failed discovery", func(t *testing.T) {
		resp := &TaskResponse{Type: Failed, Message: "unreadable", Fields: map[string]interface{}{"state": "unknown"}}

		result, err := BuildResult(nil, resp)

		if err != nil {
			t.Fatalf("BuildResult: %v", err)
		}
		if result["failed"] != true || result["changed"] != false || result["skipped"] != false {
			t.Errorf("result = %v, want failed, unchanged and not skipped", result)
		}
		if result["msg"] != "unreadable" || result["state"] != "unknown" {
			t.Errorf("result = %v, want the message and fields kept", result)
		}
	})

	t.Run("condition skip", func(t *testing.T) {
		resp := &TaskResponse{Type: Skipped, SkipReason: SkipCondition}

		result, err := BuildResult(nil, resp)

		if err != nil {
			t.Fatalf("BuildResult: %v", err)
		}
		if result["changed"] != false {
			t.Error("changed = true, want false - a condition skip never queried, so it cannot predict anything")
		}
		if result["skipped"] != true {
			t.Error("skipped = false, want true")
		}
		if result["skip_reason"] != "condition" {
			t.Errorf("skip_reason = %v, want condition", result["skip_reason"])
		}
		if _, present := result["changes"]; present {
			t.Errorf("changes = %v, want absent - nothing was ever queried", result["changes"])
		}
	})

	for _, tc := range []struct {
		name  string
		field string
	}{
		{name: "reserved name", field: "changed"},
		{name: "gear namespace", field: "gear_sudo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &TaskResponse{Type: Executed, Fields: map[string]interface{}{tc.field: "oops"}}

			_, err := BuildResult(&TaskRequest{Type: NeedsExecution}, resp)

			var reserved *ReservedFieldError
			if !errors.As(err, &reserved) {
				t.Fatalf("BuildResult err = %v, want *ReservedFieldError", err)
			}
		})
	}
}
