package modules

import (
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/templatex"
	"github.com/smahm006/gear/internal/yamlx"
)

func decodeAssert(t *testing.T, doc string) (*Assert, error) {
	t.Helper()
	var holder struct {
		Assert *Assert `yaml:"assert"`
	}
	err := yamlx.Unmarshal("", []byte(doc), &holder)
	if err != nil {
		return nil, err
	}
	return holder.Assert, nil
}

func mustDecodeAssert(t *testing.T, doc string) *Assert {
	t.Helper()
	m, err := decodeAssert(t, doc)
	if err != nil {
		t.Fatalf("decodeAssert(%q): %v", doc, err)
	}
	return m
}

func decodeDebug(t *testing.T, doc string) (*Debug, error) {
	t.Helper()
	var holder struct {
		Debug *Debug `yaml:"debug"`
	}
	err := yamlx.Unmarshal("", []byte(doc), &holder)
	if err != nil {
		return nil, err
	}
	return holder.Debug, nil
}

func mustDecodeDebug(t *testing.T, doc string) *Debug {
	t.Helper()
	m, err := decodeDebug(t, doc)
	if err != nil {
		t.Fatalf("decodeDebug(%q): %v", doc, err)
	}
	return m
}

func decodeEcho(t *testing.T, doc string) (*Echo, error) {
	t.Helper()
	var holder struct {
		Echo *Echo `yaml:"echo"`
	}
	err := yamlx.Unmarshal("", []byte(doc), &holder)
	if err != nil {
		return nil, err
	}
	return holder.Echo, nil
}

func mustDecodeEcho(t *testing.T, doc string) *Echo {
	t.Helper()
	m, err := decodeEcho(t, doc)
	if err != nil {
		t.Fatalf("decodeEcho(%q): %v", doc, err)
	}
	return m
}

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

// mustDecodeFail requires a valid decoded fail module.
func mustDecodeFail(t *testing.T, doc string) *Fail {
	t.Helper()
	var holder struct {
		Fail *Fail `yaml:"fail"`
	}
	if err := yamlx.Unmarshal("", []byte(doc), &holder); err != nil {
		t.Fatalf("Unmarshal(%q): %v", doc, err)
	}
	return holder.Fail
}

func decodeItems(t *testing.T, doc string) *ItemsSpec {
	t.Helper()
	holder, err := decodeItemsErr(t, doc)
	if err != nil {
		t.Fatalf("Unmarshal(%q): %v", doc, err)
	}
	return holder
}

func decodeItemsErr(t *testing.T, doc string) (*ItemsSpec, error) {
	t.Helper()
	var holder struct {
		Items *ItemsSpec `yaml:"items"`
	}
	err := yamlx.Unmarshal("", []byte(doc), &holder)
	return holder.Items, err
}

func decodeAnd(t *testing.T, doc string) (*And, error) {
	t.Helper()
	var holder struct {
		And *And `yaml:"and"`
	}
	err := yamlx.Unmarshal("", []byte(doc), &holder)
	return holder.And, err
}

func decodeSet(t *testing.T, doc string) (*Set, error) {
	t.Helper()
	var holder struct {
		Set *Set `yaml:"set"`
	}
	err := yamlx.Unmarshal("", []byte(doc), &holder)
	if err != nil {
		return nil, err
	}
	return holder.Set, nil
}

func mustDecodeSet(t *testing.T, doc string) *Set {
	t.Helper()
	m, err := decodeSet(t, doc)
	if err != nil {
		t.Fatalf("decodeSet(%q): %v", doc, err)
	}
	return m
}

func mustShell(t *testing.T, cmd string) *Shell {
	t.Helper()
	m, err := NewShell(cmd)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	return m
}

// runModule evaluates m against vars and runs the resulting action the way the
// engine does outside check mode.
func runModule(t *testing.T, m engine.Module, conn connection.Connection, vars map[string]any) (*exchange.TaskRequest, *exchange.TaskResponse, error) {
	t.Helper()
	action, err := m.Evaluate(templatex.NewResolver("", vars, secrets.NewRegistry()), nil)
	if err != nil {
		return nil, nil, err
	}
	return engine.RunTask(t.Context(), conn, action, false)
}
