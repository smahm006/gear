package modules

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/commands"
	"github.com/smahm006/gear/internal/connection"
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

		req, resp, err := runModule(t, m, conn, nil)

		if err != nil {
			t.Fatalf("runModule: %v", err)
		}
		if len(m.Gather) != 10 {
			t.Errorf("Gather = %v, want every field", m.Gather)
		}
		if req.Type != exchange.NeedsPassive {
			t.Errorf("Type = %v, want NeedsPassive", req.Type)
		}
		if !slices.Equal(conn.commands, []string{"uname -srm", "cat /etc/os-release", "hostname", "hostname -f"}) {
			t.Errorf("commands = %v, want one read per source", conn.commands)
		}
		if slices.ContainsFunc(conn.captures, func(c connection.Capture) bool { return c.Mode != connection.CaptureComplete }) {
			t.Errorf("captures = %v, want every observation complete", conn.captures)
		}
		if !maps.Equal(resp.Fields, want) {
			t.Errorf("Fields = %#v, want %#v", resp.Fields, want)
		}
	})

	t.Run("required sources only", func(t *testing.T) {
		conn := newDebianConn()
		m := mustDecodeFacts(t, "facts:\n  gather: [arch, hostname]\n")

		_, resp, err := runModule(t, m, conn, nil)

		if err != nil {
			t.Fatalf("runModule: %v", err)
		}
		if !slices.Equal(m.Gather, []string{"arch", "hostname"}) {
			t.Errorf("Gather = %v, want [arch hostname]", m.Gather)
		}
		if !slices.Equal(conn.commands, []string{"uname -srm", "hostname"}) {
			t.Errorf("commands = %v, want exactly uname and hostname", conn.commands)
		}
		if want := map[string]interface{}{"arch": "x86_64", "hostname": "web01"}; !maps.Equal(resp.Fields, want) {
			t.Errorf("Fields = %#v, want %#v", resp.Fields, want)
		}
	})

	t.Run("partial refresh", func(t *testing.T) {
		conn := newDebianConn()
		m := mustDecodeFacts(t, "facts:\n  gather: [hostname]\n")
		vars := map[string]interface{}{
			"gear_facts": map[string]interface{}{"arch": "x86_64", "hostname": "stale"},
		}

		_, resp, err := runModule(t, m, conn, vars)

		if err != nil {
			t.Fatalf("runModule: %v", err)
		}
		if resp.Fields["arch"] != "x86_64" {
			t.Errorf("Fields[arch] = %v, want the previously gathered value retained", resp.Fields["arch"])
		}
		if resp.Fields["hostname"] != "web01" {
			t.Errorf("Fields[hostname] = %v, want the refreshed value", resp.Fields["hostname"])
		}
		if got := vars["gear_facts"].(map[string]any)["hostname"]; got != "stale" {
			t.Errorf("gear_facts.hostname = %v, want the attempt's variables untouched", got)
		}
	})

	uname, _ := commands.Uname()
	hostname, _ := commands.Hostname()
	for _, tc := range []struct {
		name     string
		conn     *debianConnFake
		terminal bool
	}{
		{name: "later read exits nonzero", conn: &debianConnFake{fail: map[string]string{hostname: "denied"}}},
		{name: "unparsable output", conn: &debianConnFake{out: map[string]string{uname: "Linux\n"}}},
		{name: "missing command result", conn: &debianConnFake{missing: uname}, terminal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := mustDecodeFacts(t, "facts:\n  gather: [arch, hostname]\n")

			_, resp, err := runModule(t, m, tc.conn, nil)

			if tc.terminal {
				if err == nil {
					t.Fatal("runModule: want a terminal error")
				}
				return
			}
			if err != nil {
				t.Fatalf("runModule: %v", err)
			}
			if resp.Type != exchange.Failed || resp.Message == "" || resp.Fields != nil {
				t.Errorf("response = %+v, want a described failure without partial facts", resp)
			}
		})
	}
}
