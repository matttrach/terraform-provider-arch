// Copyright matttrach 2026

// Package names validates, at plan time, the names that become identifiers or packages in the
// generated code, so a bad name fails `terraform validate` instead of the staging verification.
package names

import (
	"context"
	"fmt"
	"go/token"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// IsExportedIdentifier reports whether name can be an exported Go identifier, which is also a
// valid TypeScript class or interface name.
func IsExportedIdentifier(name string) bool {
	return token.IsIdentifier(name) && token.IsExported(name)
}

// IsPackageName reports whether name can be both a Go package name and a directory: a lowercase
// ASCII letter followed by lowercase letters, digits or underscores, and not a Go keyword.
func IsPackageName(name string) bool {
	if name == "" || name[0] < 'a' || name[0] > 'z' || token.IsKeyword(name) {
		return false
	}
	for _, c := range name {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

// ExportedIdentifier validates that a string attribute is an exported identifier.
func ExportedIdentifier() validator.String {
	return stringCheck{
		check: IsExportedIdentifier,
		desc:  "must be an exported identifier: a letter A-Z followed by letters, digits or underscores",
	}
}

// PackageName validates that a string attribute is a package name.
func PackageName() validator.String {
	return stringCheck{
		check: IsPackageName,
		desc:  "must be a package name: a letter a-z followed by lowercase letters, digits or underscores, and not a Go keyword",
	}
}

// OneOf validates that a string attribute is one of the values.
func OneOf(values ...string) validator.String {
	return stringCheck{
		check: func(s string) bool { return slices.Contains(values, s) },
		desc:  "must be one of " + strings.Join(values, ", "),
	}
}

type stringCheck struct {
	check func(string) bool
	desc  string
}

func (v stringCheck) Description(context.Context) string         { return v.desc }
func (v stringCheck) MarkdownDescription(context.Context) string { return v.desc }

func (v stringCheck) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if value := req.ConfigValue.ValueString(); !v.check(value) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Name", fmt.Sprintf("%q %s.", value, v.desc))
	}
}
