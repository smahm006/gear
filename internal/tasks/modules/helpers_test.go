package modules

import (
	"context"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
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

func execAssert(t *testing.T, m *Assert, vars map[string]interface{}) *exchange.TaskResponse {
	t.Helper()
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return resp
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
