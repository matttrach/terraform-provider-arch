// Copyright matttrach 2026

package validator

import (
	"strings"
	"testing"
)

func TestValidateModule(t *testing.T) {
	testCases := []struct {
		name     string
		language string
		module   string
		wantErr  string // "" means valid
	}{
		{"Empty module is the target in Go", "go", "", ""},
		{"Empty module is the target in TypeScript", "typescript", "", ""},
		{"Go import path", "go", "example.com/billing", ""},
		{"Go import path with a subdirectory", "go", "github.com/acme/mono/services/billing", ""},
		{"Go import path with a trailing slash", "go", "example.com/billing/", `module "example.com/billing/" is not a valid Go import path`},
		{"Go import path with a space", "go", "example.com/bill ing", `module "example.com/bill ing" is not a valid Go import path`},
		{"Go import path with a relative element", "go", "../billing", `module "../billing" is not a valid Go import path`},
		{"npm package", "typescript", "billing", ""},
		{"Scoped npm package", "typescript", "@acme/billing", ""},
		{"npm package with upper case", "typescript", "Billing", `module "Billing" is not a valid npm package name`},
		{"npm package with a subpath", "typescript", "billing/domain", `module "billing/domain" is not a valid npm package name`},
		{"npm package starting with a dot", "typescript", ".billing", `module ".billing" is not a valid npm package name`},
		{"Relative path is not a package", "typescript", "../billing", `module "../billing" is not a valid npm package name`},
		{"npm package that is too long", "typescript", strings.Repeat("a", 215), "is not a valid npm package name"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateModule(tc.language, tc.module)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Errorf("ValidateModule(%q, %q) = %v; want nil", tc.language, tc.module, err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Errorf("ValidateModule(%q, %q) = %v; want an error containing %q", tc.language, tc.module, err, tc.wantErr)
			}
		})
	}
}
