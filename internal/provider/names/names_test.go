// Copyright matttrach 2026

package names_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/provider/names"
)

func TestIsExportedIdentifier(t *testing.T) {
	for name, want := range map[string]bool{
		"User":          true,
		"PaymentReader": true,
		"V2":            true,
		"user":          false,
		"":              false,
		"2Fast":         false,
		"Bad-Name":      false,
		"Bad Name":      false,
		"_Hidden":       false,
	} {
		if got := names.IsExportedIdentifier(name); got != want {
			t.Errorf("IsExportedIdentifier(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestIsPackageName(t *testing.T) {
	for name, want := range map[string]bool{
		"refunds":      true,
		"bird_photos":  true,
		"v2":           true,
		"Refunds":      false,
		"":             false,
		"2fast":        false,
		"bird-photos":  false,
		"_private":     false,
		"default":      false,
		"package":      false,
		"café":         false,
		"photo albums": false,
	} {
		if got := names.IsPackageName(name); got != want {
			t.Errorf("IsPackageName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestValidators(t *testing.T) {
	ctx := context.Background()
	run := func(v validator.String, value types.String) int {
		resp := &validator.StringResponse{}
		v.ValidateString(ctx, validator.StringRequest{Path: path.Root("name"), ConfigValue: value}, resp)
		return resp.Diagnostics.ErrorsCount()
	}
	if n := run(names.ExportedIdentifier(), types.StringValue("User")); n != 0 {
		t.Errorf("expected User to be valid, got %d errors", n)
	}
	if n := run(names.ExportedIdentifier(), types.StringValue("user")); n != 1 {
		t.Errorf("expected user to be invalid, got %d errors", n)
	}
	if n := run(names.PackageName(), types.StringValue("Refunds")); n != 1 {
		t.Errorf("expected Refunds to be invalid, got %d errors", n)
	}
	if n := run(names.PackageName(), types.StringUnknown()); n != 0 {
		t.Errorf("expected an unknown value to be skipped, got %d errors", n)
	}
	if n := run(names.PackageName(), types.StringNull()); n != 0 {
		t.Errorf("expected a null value to be skipped, got %d errors", n)
	}
	if n := run(names.OneOf("entity", "value_object"), types.StringValue("value_object")); n != 0 {
		t.Errorf("expected value_object to be valid, got %d errors", n)
	}
	if n := run(names.OneOf("entity", "value_object"), types.StringValue("aggregate")); n != 1 {
		t.Errorf("expected aggregate to be invalid, got %d errors", n)
	}
}
