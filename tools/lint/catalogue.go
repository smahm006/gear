package main

// Changes to the test infrastructure catalogue need owner approval.
const sharedData = "tests/system/testdata/deployment/"

var approvedMains = map[string]bool{
	"cmd/gear/main_test.go":          true,
	"tests/integration/main_test.go": true,
	"tests/system/main_test.go":      true,
}

var approvedSupport = map[string]bool{
	"cmd/gear/helpers_test.go":                true,
	"examples/doubles_test.go":                true,
	"examples/fixtures_test.go":               true,
	"examples/helpers_test.go":                true,
	"internal/connection/doubles_test.go":     true,
	"internal/connection/fixtures_test.go":    true,
	"internal/connection/helpers_test.go":     true,
	"internal/engine/doubles_test.go":         true,
	"internal/engine/fixtures_test.go":        true,
	"internal/engine/helpers_test.go":         true,
	"internal/events/doubles_test.go":         true,
	"internal/events/render/helpers_test.go":  true,
	"internal/expression/doubles_test.go":     true,
	"internal/expression/fixtures_test.go":    true,
	"internal/inventory/fixtures_test.go":     true,
	"internal/playbook/doubles_test.go":       true,
	"internal/playbook/fixtures_test.go":      true,
	"internal/playbook/helpers_test.go":       true,
	"internal/roles/fixtures_test.go":         true,
	"internal/tasks/doubles_test.go":          true,
	"internal/tasks/fixtures_test.go":         true,
	"internal/tasks/helpers_test.go":          true,
	"internal/tasks/modules/doubles_test.go":  true,
	"internal/tasks/modules/fixtures_test.go": true,
	"internal/tasks/modules/helpers_test.go":  true,
	"internal/templatex/helpers_test.go":      true,
	"internal/variables/fixtures_test.go":     true,
	"tests/integration/doubles_test.go":       true,
	"tests/integration/fixtures_test.go":      true,
	"tests/integration/helpers_test.go":       true,
	"tests/system/fixtures_test.go":           true,
	"tests/system/helpers_test.go":            true,
}
