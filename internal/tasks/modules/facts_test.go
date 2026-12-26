package modules

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/commands"
	"github.com/smahm006/gear/internal/exchange"
)

func TestFactsDecoding(t *testing.T) {
	t.Run("unknown field", func(t *testing.T) {
		want := (&UnknownFactError{Name: "bogus"}).Error()

		_, err := decodeFacts(t, "facts:\n  gather: bogus\n")

		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("decodeFacts(gather: bogus) = %v, want it to contain %q", err, want)
		}
	})
}

func TestFactsQuery(t *testing.T) {
	t.Run("every field", func(t *testing.T) {
		conn := newDebianConn()
		m := mustDecodeFacts(t, "facts: {}\n")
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

		result, err := m.Query(t.Context(), conn, nil)

		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		req, _, err := result.Resolve()
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if len(m.Gather) != 10 {
			t.Errorf("Gather = %v, want every field", m.Gather)
		}
		if req.Type != exchange.NeedsNothing {
			t.Errorf("Type = %v, want NeedsNothing", req.Type)
		}
		if !slices.Equal(conn.commands, []string{"uname -srm", "cat /etc/os-release", "hostname", "hostname -f"}) {
			t.Errorf("commands = %v, want one read per source", conn.commands)
		}
		if !maps.Equal(req.Observed, want) {
			t.Errorf("Observed = %#v, want %#v", req.Observed, want)
		}
	})

	t.Run("required sources only", func(t *testing.T) {
		conn := newDebianConn()
		m := mustDecodeFacts(t, "facts:\n  gather: [arch, hostname]\n")

		result, err := m.Query(t.Context(), conn, nil)

		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		req, _, err := result.Resolve()
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if !slices.Equal(m.Gather, []string{"arch", "hostname"}) {
			t.Errorf("Gather = %v, want [arch hostname]", m.Gather)
		}
		if !slices.Equal(conn.commands, []string{"uname -srm", "hostname"}) {
			t.Errorf("commands = %v, want exactly uname and hostname", conn.commands)
		}
		if want := map[string]interface{}{"arch": "x86_64", "hostname": "web01"}; !maps.Equal(req.Observed, want) {
			t.Errorf("Observed = %#v, want %#v", req.Observed, want)
		}
	})

	t.Run("partial refresh", func(t *testing.T) {
		conn := newDebianConn()
		m := mustDecodeFacts(t, "facts:\n  gather: [hostname]\n")
		vars := map[string]interface{}{
			"gear_facts": map[string]interface{}{"arch": "x86_64", "hostname": "stale"},
		}

		result, err := m.Query(t.Context(), conn, vars)

		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		req, _, err := result.Resolve()
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if req.Observed["arch"] != "x86_64" {
			t.Errorf("Observed[arch] = %v, want the previously gathered value retained", req.Observed["arch"])
		}
		if req.Observed["hostname"] != "web01" {
			t.Errorf("Observed[hostname] = %v, want the refreshed value", req.Observed["hostname"])
		}
	})

	t.Run("failed read", func(t *testing.T) {
		conn := newDebianConn()
		command, _ := commands.Uname()
		conn.fail = map[string]string{command: "uname: command not found"}
		m := mustDecodeFacts(t, "facts:\n  gather: [arch]\n")

		_, err := m.Query(t.Context(), conn, nil)

		if err == nil {
			t.Fatal("Query: want an error from the failed read")
		}
	})
}
