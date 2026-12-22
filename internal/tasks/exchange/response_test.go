package exchange

import (
	"errors"
	"testing"
)

func TestBuildResultChangedVerdicts(t *testing.T) {
	for _, respType := range []Response{Created, Modified, Removed, Executed} {
		resp := &TaskResponse{Type: respType}
		result, err := BuildResult(&TaskRequest{Type: NeedsCreation}, resp)
		if err != nil {
			t.Fatalf("BuildResult(%v): %v", respType, err)
		}
		if result["changed"] != true {
			t.Errorf("changed = %v, want true for %v", result["changed"], respType)
		}
		if result["failed"] != false || result["skipped"] != false {
			t.Errorf("failed/skipped = %v/%v, want false/false for %v", result["failed"], result["skipped"], respType)
		}
	}
}

func TestBuildResultValidatedIsUnchanged(t *testing.T) {
	result, err := BuildResult(&TaskRequest{Type: IsMatched}, &TaskResponse{Type: Validated})
	if err != nil {
		t.Fatalf("BuildResult: %v", err)
	}
	if result["changed"] != false {
		t.Errorf("changed = %v, want false for a matched result", result["changed"])
	}
}

func TestBuildResultCheckModePreviewReportsPredictedChange(t *testing.T) {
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
	changes, _ := result["changes"].([]string)
	if len(changes) != 1 || changes[0] != "mode" {
		t.Errorf("changes = %v, want [mode]", result["changes"])
	}
}

func TestBuildResultConditionSkipNeverClaimsChange(t *testing.T) {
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
}

func TestBuildResultIncludesModuleFieldsAtTheSameLevel(t *testing.T) {
	resp := &TaskResponse{Type: Executed, Fields: map[string]interface{}{"rc": 0, "out": "hi"}}
	result, err := BuildResult(&TaskRequest{Type: Execute}, resp)
	if err != nil {
		t.Fatalf("BuildResult: %v", err)
	}
	if result["rc"] != 0 || result["out"] != "hi" {
		t.Errorf("result = %#v, want rc/out alongside changed/failed/skipped", result)
	}
}

func TestBuildResultRejectsModuleFieldCollidingWithReservedName(t *testing.T) {
	resp := &TaskResponse{Type: Executed, Fields: map[string]interface{}{"changed": "oops"}}
	_, err := BuildResult(&TaskRequest{Type: Execute}, resp)
	var reserved *ReservedFieldError
	if !errors.As(err, &reserved) {
		t.Fatalf("BuildResult err = %v, want *ReservedFieldError", err)
	}
}

func TestBuildResultRejectsModuleFieldInGearNamespace(t *testing.T) {
	resp := &TaskResponse{Type: Executed, Fields: map[string]interface{}{"gear_sudo": "oops"}}
	_, err := BuildResult(&TaskRequest{Type: Execute}, resp)
	var reserved *ReservedFieldError
	if !errors.As(err, &reserved) {
		t.Fatalf("BuildResult err = %v, want *ReservedFieldError", err)
	}
}

func TestBuildResultOmitsEmptyOptionalFields(t *testing.T) {
	result, err := BuildResult(&TaskRequest{Type: IsMatched}, &TaskResponse{Type: Validated})
	if err != nil {
		t.Fatalf("BuildResult: %v", err)
	}
	for _, field := range []string{"changes", "msg", "skip_reason", "check_mode"} {
		if _, present := result[field]; present {
			t.Errorf("result[%s] = %v, want absent on an ordinary unchanged result", field, result[field])
		}
	}
}
