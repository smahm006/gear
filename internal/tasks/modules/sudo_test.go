package modules

import (
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/yamlx"
)

func TestSudoSettingRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want string
	}{
		{name: "boolean true", yaml: "sudo: true\n", want: (&InvalidSudoValueError{Value: "true"}).Error()},
		{name: "number", yaml: "sudo: 5\n", want: (&InvalidSudoValueError{Value: "5"}).Error()},
		{name: "list", yaml: "sudo: [a, b]\n", want: (&InvalidSudoValueError{Value: ""}).Error()},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var wrapper struct {
				Sudo SudoSetting `yaml:"sudo"`
			}
			err := yamlx.Unmarshal("", []byte(tc.yaml), &wrapper)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("decode %q err = %v, want it to contain %q", tc.yaml, err, tc.want)
			}
		})
	}
}
