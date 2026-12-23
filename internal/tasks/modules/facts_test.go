package modules

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/cmd"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/yamlx"
)

func decodeFacts(t *testing.T, doc string) (*Facts, error) {
	t.Helper()
	var holder struct {
		Facts *Facts `yaml:"facts"`
	}
	if err := yamlx.Unmarshal("", []byte(doc), &holder); err != nil {
		return nil, err
	}
	return holder.Facts, nil
}

func mustDecodeFacts(t *testing.T, doc string) *Facts {
	t.Helper()
	m, err := decodeFacts(t, doc)
	if err != nil {
		t.Fatalf("decodeFacts(%q): %v", doc, err)
	}
	return m
}

// debianConnFake answers the handful of discovery commands facts.go issues
// against a Debian 13 fixture, tracking every command it is asked to run
// so a test can assert exactly which ones a given gather subset triggers.
type debianConnFake struct {
	commands  []string
	osRelease string
	fail      map[string]string // command -> stderr, forces a nonzero exit
}

func newDebianConn() *debianConnFake {
	return &debianConnFake{
		osRelease: "PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\n" +
			"NAME=\"Debian GNU/Linux\"\n" +
			"VERSION_ID=\"13\"\n" +
			"ID=debian\n",
	}
}

func (d *debianConnFake) Execute(ctx context.Context, command string) *exchange.TaskResponse {
	d.commands = append(d.commands, command)
	resp := exchange.NewTaskResponse()
	if stderr, ok := d.fail[command]; ok {
		resp.CommandResult = &exchange.CommandResult{RC: 1, Err: stderr}
		return resp
	}

	uname, _ := cmd.Uname()
	hostname, _ := cmd.Hostname()
	fqdn, _ := cmd.FQDN()
	osRelease, _ := cmd.OSRelease()

	var out string
	switch command {
	case uname:
		out = "Linux 6.1.0-9-amd64 x86_64\n"
	case hostname:
		out = "web01\n"
	case fqdn:
		out = "web01.example.com\n"
	case osRelease:
		out = d.osRelease
	}
	resp.CommandResult = &exchange.CommandResult{RC: 0, Out: out}
	return resp
}

func TestFactsAcceptsEmptyMapping(t *testing.T) {
	m := mustDecodeFacts(t, "facts: {}\n")
	if len(m.Gather) != 10 {
		t.Fatalf("Gather = %v, want every field", m.Gather)
	}
}

func TestFactsAcceptsSingleGatherSelector(t *testing.T) {
	m := mustDecodeFacts(t, "facts:\n  gather: hostname\n")
	if len(m.Gather) != 1 || m.Gather[0] != "hostname" {
		t.Fatalf("Gather = %v, want [hostname]", m.Gather)
	}
}

func TestFactsAcceptsListGatherSelector(t *testing.T) {
	m := mustDecodeFacts(t, "facts:\n  gather: [hostname, arch]\n")
	if len(m.Gather) != 2 || m.Gather[0] != "hostname" || m.Gather[1] != "arch" {
		t.Fatalf("Gather = %v, want [hostname arch]", m.Gather)
	}
}

func TestFactsRejectsUnknownGatherName(t *testing.T) {
	_, err := decodeFacts(t, "facts:\n  gather: bogus\n")
	want := (&UnknownFactError{Name: "bogus"}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(bogus) = %v, want it to contain %q", err, want)
	}
}

func TestFactsNoImplicitDiscoveryAtLoadTime(t *testing.T) {
	// Decoding must never touch a connection - gather selection is pure
	// data until Query runs.
	if _, err := decodeFacts(t, "facts:\n  gather: [hostname]\n"); err != nil {
		t.Fatalf("decodeFacts: %v", err)
	}
}

func TestFactsQueryCoversAllD21FieldsFromDebianFixture(t *testing.T) {
	conn := newDebianConn()
	m := mustDecodeFacts(t, "facts: {}\n")
	req, err := m.Query(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if req.Type != exchange.IsMatched {
		t.Fatalf("Type = %v, want IsMatched", req.Type)
	}
	want := map[string]interface{}{
		"os_type":          "linux",
		"os_flavor":        "debian",
		"os_family":        "debian",
		"os_release":       "13",
		"os_release_major": "13",
		"os_release_minor": nil,
		"arch":             "x86_64",
		"kernel":           "6.1.0-9-amd64",
		"hostname":         "web01",
		"fqdn":             "web01.example.com",
	}
	if !slices.Equal(conn.commands, []string{"uname -srm", "cat /etc/os-release", "hostname", "hostname -f"}) {
		t.Errorf("commands = %v, want one read per source", conn.commands)
	}
	for field, value := range want {
		if got := req.Observed[field]; got != value {
			t.Errorf("Observed[%q] = %#v, want %#v", field, got, value)
		}
	}
}

func TestFactsMinimumCommandsForASingleGroupSubset(t *testing.T) {
	conn := newDebianConn()
	m := mustDecodeFacts(t, "facts:\n  gather: [os_type, arch]\n")
	if _, err := m.Query(context.Background(), conn, nil); err != nil {
		t.Fatalf("Query: %v", err)
	}
	if !slices.Equal(conn.commands, []string{"uname -srm"}) {
		t.Fatalf("commands = %v, want exactly the uname read", conn.commands)
	}
}

func TestFactsMinimumCommandsAcrossGroups(t *testing.T) {
	conn := newDebianConn()
	m := mustDecodeFacts(t, "facts:\n  gather: [arch, hostname]\n")
	if _, err := m.Query(context.Background(), conn, nil); err != nil {
		t.Fatalf("Query: %v", err)
	}
	if !slices.Equal(conn.commands, []string{"uname -srm", "hostname"}) {
		t.Fatalf("commands = %v, want exactly uname and hostname", conn.commands)
	}
}

func TestFactsSharesOneReadForEveryOSReleaseField(t *testing.T) {
	conn := newDebianConn()
	m := mustDecodeFacts(t, "facts:\n  gather: [os_flavor, os_family, os_release, os_release_major, os_release_minor]\n")
	if _, err := m.Query(context.Background(), conn, nil); err != nil {
		t.Fatalf("Query: %v", err)
	}
	if !slices.Equal(conn.commands, []string{"cat /etc/os-release"}) {
		t.Fatalf("commands = %v, want a single shared os-release read", conn.commands)
	}
}

func TestFactsUpdatesOnlyRequestedKeys(t *testing.T) {
	conn := newDebianConn()
	m := mustDecodeFacts(t, "facts:\n  gather: [hostname]\n")
	req, err := m.Query(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if _, ok := req.Observed["arch"]; ok {
		t.Fatalf("Observed = %v, want arch absent since it was not requested", req.Observed)
	}
	if req.Observed["hostname"] != "web01" {
		t.Fatalf("Observed[hostname] = %v, want web01", req.Observed["hostname"])
	}
}

func TestFactsPartialRefreshRetainsOtherFields(t *testing.T) {
	conn := newDebianConn()
	m := mustDecodeFacts(t, "facts:\n  gather: [hostname]\n")
	vars := map[string]interface{}{
		"gear_facts": map[string]interface{}{"arch": "x86_64", "hostname": "stale"},
	}
	req, err := m.Query(context.Background(), conn, vars)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if req.Observed["arch"] != "x86_64" {
		t.Fatalf("Observed[arch] = %v, want the previously gathered value retained", req.Observed["arch"])
	}
	if req.Observed["hostname"] != "web01" {
		t.Fatalf("Observed[hostname] = %v, want the refreshed value", req.Observed["hostname"])
	}
}

func TestFactsMissingMinorReleaseIsNil(t *testing.T) {
	conn := newDebianConn()
	m := mustDecodeFacts(t, "facts:\n  gather: [os_release_minor]\n")
	req, err := m.Query(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if v, ok := req.Observed["os_release_minor"]; !ok || v != nil {
		t.Fatalf("Observed[os_release_minor] = %#v, want an explicit nil", v)
	}
}

func TestFactsQuotedOSReleaseValuesAreUnquoted(t *testing.T) {
	conn := newDebianConn()
	conn.osRelease = `ID="debian"
VERSION_ID="12"
`
	m := mustDecodeFacts(t, "facts:\n  gather: [os_flavor, os_release]\n")
	req, err := m.Query(context.Background(), conn, nil)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if req.Observed["os_flavor"] != "debian" || req.Observed["os_release"] != "12" {
		t.Fatalf("Observed = %v, want unquoted debian/12", req.Observed)
	}
}

func TestFactsFailedReadReturnsError(t *testing.T) {
	conn := newDebianConn()
	command, _ := cmd.Uname()
	conn.fail = map[string]string{command: "uname: command not found"}
	m := mustDecodeFacts(t, "facts:\n  gather: [arch]\n")
	if _, err := m.Query(context.Background(), conn, nil); err == nil {
		t.Fatal("Query: want an error from the failed read")
	}
}

func TestFactsIsUnchangedByDefault(t *testing.T) {
	conn := newDebianConn()
	m := mustDecodeFacts(t, "facts: {}\n")
	req, resp, err := engine.RunTask(context.Background(), conn, m, nil, false)
	if err != nil {
		t.Fatalf("RunTask: %v", err)
	}
	if req.Type != exchange.IsMatched || resp.Type != exchange.Validated {
		t.Fatalf("req.Type = %v, resp.Type = %v, want IsMatched/Validated", req.Type, resp.Type)
	}
}

func TestFactsUsableInCheckMode(t *testing.T) {
	conn := newDebianConn()
	m := mustDecodeFacts(t, "facts:\n  gather: [hostname]\n")
	req, resp, err := engine.RunTask(context.Background(), conn, m, nil, true)
	if err != nil {
		t.Fatalf("RunTask: %v", err)
	}
	if resp.Type != exchange.Validated || !resp.CheckMode {
		t.Fatalf("resp = %+v, want a validated check-mode response", resp)
	}
	if resp.Fields["hostname"] != "web01" {
		t.Fatalf("Fields[hostname] = %v, want web01 - facts still reads under --check", resp.Fields["hostname"])
	}
	if req.Type != exchange.IsMatched {
		t.Fatalf("req.Type = %v, want IsMatched", req.Type)
	}
}

func TestFactsIsNotPassive(t *testing.T) {
	// D2: facts is the one control module that needs a real connection,
	// so unlike set it must not opt into PassiveModule.
	if engine.Passive(&Facts{Gather: []string{"hostname"}}) {
		t.Fatal("Facts must not report itself passive")
	}
}

func TestFactsGathersRuntimeFacts(t *testing.T) {
	m := mustDecodeFacts(t, "facts: {gather: hostname}")
	_, resp, err := engine.RunTask(t.Context(), newDebianConn(), m, nil, false)
	if err != nil || resp.Fields["hostname"] != "web01" {
		t.Fatalf("RunTask = %v, %v, want hostname", resp, err)
	}
}

var _ connection.Connection = (*debianConnFake)(nil)
