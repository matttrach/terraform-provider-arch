// Copyright matttrach 2026

package validator

import (
	"fmt"
	"regexp"

	"golang.org/x/mod/module"
)

// npmPackageName matches a valid npm package name, scoped (@scope/name) or not, as
// validate-npm-package-name accepts it for new packages.
var npmPackageName = regexp.MustCompile(`^(?:@[a-z0-9~-][a-z0-9._~-]*/)?[a-z0-9~-][a-z0-9._~-]*$`)

// ValidateModule checks the module a use case or adapter imports its ports from: a Go import
// path in Go, an npm package name in TypeScript. An empty module means the target itself and
// is always valid.
func ValidateModule(language string, mod string) error {
	if mod == "" {
		return nil
	}
	if language == "typescript" {
		if len(mod) > 214 || !npmPackageName.MatchString(mod) {
			return fmt.Errorf("module %q is not a valid npm package name", mod)
		}
		return nil
	}
	if err := module.CheckImportPath(mod); err != nil {
		return fmt.Errorf("module %q is not a valid Go import path: %w", mod, err)
	}
	return nil
}
