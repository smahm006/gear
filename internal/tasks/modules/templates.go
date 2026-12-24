package modules

import (
	"fmt"

	"github.com/smahm006/gear/internal/templatex"
)

// validateTemplate rejects a malformed parameter at load time. It is only
// rendered once a host's variables exist.
func validateTemplate(field, text string) error {
	if err := templatex.ValidateSyntax(text); err != nil {
		return fmt.Errorf("%s: %w", field, err)
	}
	return nil
}
