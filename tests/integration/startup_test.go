//go:build integration

package integration_test

import (
	"slices"
	"strings"
	"testing"
)

// TestPartialStartupCleanup checks that a failed batch removes what it had
// already started. The parent's label sweep would otherwise hide a leak.
func TestPartialStartupCleanup(t *testing.T) {
	env := loadSuiteEnv(t)
	missing_image := "gear-integration-test/does-not-exist"
	specs := []roleImage{
		{role: "rollback-good", image: env.Image},
		{role: "rollback-bad", image: missing_image},
	}
	before, err := suiteContainers(env.Label)
	if err != nil {
		t.Fatal(err)
	}

	_, start_err := startTargets(env.Label, "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA test", specs)

	// The docker arguments are part of the error, so naming the image rules
	// out an earlier failure.
	if start_err == nil || !strings.Contains(start_err.Error(), missing_image) {
		t.Fatalf("startTargets = %v, want a failure creating %s", start_err, missing_image)
	}
	after, err := suiteContainers(env.Label)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(before)
	slices.Sort(after)
	if !slices.Equal(before, after) {
		t.Fatalf("containers after a failed batch = %v, want unchanged from %v", after, before)
	}
}
