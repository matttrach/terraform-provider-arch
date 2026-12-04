// Copyright matttrach 2026

package arch_entity

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestEntityImportState(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		language string
		id       string
		want     map[string]string // the attributes the import sets; nil when it must be rejected
	}{
		{"go", "domain/billing/Invoice.go#Invoice", map[string]string{"name": "Invoice", "domain": "billing"}},
		{"typescript", "domain/billing/Invoice.ts#Invoice", map[string]string{"name": "Invoice", "domain": "billing"}},
		{"go", "domain/billing/Invoice.ts#Invoice", nil},
		{"go", "domain/Billing/Invoice.go#Invoice", nil},
		{"go", "application/Invoice.go#Invoice", nil},
	}
	for _, tc := range cases {
		t.Run(tc.language+" "+tc.id, func(t *testing.T) {
			r := &entityResource{language: tc.language}
			var s resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &s)
			resp := &resource.ImportStateResponse{State: tfsdk.State{
				Schema: s.Schema,
				Raw:    tftypes.NewValue(s.Schema.Type().TerraformType(ctx), nil),
			}}
			r.ImportState(ctx, resource.ImportStateRequest{ID: tc.id}, resp)
			if tc.want == nil {
				if !resp.Diagnostics.HasError() {
					t.Fatalf("expected %q to be rejected", tc.id)
				}
				return
			}
			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			tc.want["id"] = tc.id
			for attr, want := range tc.want {
				var got types.String
				resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root(attr), &got)...)
				if slashes(got.ValueString()) != want {
					t.Errorf("%s: expected %q, got %q", attr, want, got.ValueString())
				}
			}
		})
	}
}

func TestEntitySchemaVersion(t *testing.T) {
	ctx := context.Background()
	r := &entityResource{}
	var s resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &s)
	if s.Schema.Version != 1 {
		t.Errorf("expected schema version 1, got %d", s.Schema.Version)
	}
	if _, ok := r.UpgradeState(ctx)[0]; !ok {
		t.Error("expected an upgrader from version 0")
	}
}

// slashes normalizes Windows path separators in fragment IDs.
func slashes(id string) string {
	out := []byte(id)
	for i, c := range out {
		if c == '\\' {
			out[i] = '/'
		}
	}
	return string(out)
}
