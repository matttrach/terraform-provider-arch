// Copyright matttrach 2026

package fragment_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/provider/fragment"
)

var importSchema = schema.Schema{Attributes: map[string]schema.Attribute{
	"id":        fragment.IDAttribute(),
	"name":      schema.StringAttribute{Required: true},
	"domain":    schema.StringAttribute{Required: true},
	"fragments": fragment.ListAttribute(),
	"drift":     fragment.DriftAttribute(),
}}

// deriveEntity derives the attributes of an entity-like resource from `domain/<domain>/<Name>.go#<Name>`.
func deriveEntity(parts []string, symbol string) (map[string]string, string, bool) {
	if len(parts) != 3 || parts[0] != "domain" {
		return nil, "", false
	}
	return map[string]string{"name": symbol, "domain": parts[1]},
		fragment.Ref{Path: "domain/" + parts[1] + "/" + symbol + ".go", Symbol: symbol}.ID(), true
}

func runImport(t *testing.T, id string) *resource.ImportStateResponse {
	t.Helper()
	resp := &resource.ImportStateResponse{State: tfsdk.State{
		Schema: importSchema,
		Raw:    tftypes.NewValue(importSchema.Type().TerraformType(context.Background()), nil),
	}}
	fragment.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp, "domain/<domain>/<Name>.go#<Name>", deriveEntity)
	return resp
}

func TestImportState(t *testing.T) {
	ctx := context.Background()

	t.Run("sets the derived attributes and id", func(t *testing.T) {
		resp := runImport(t, "domain/billing/Invoice.go#Invoice")
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		for attr, want := range map[string]string{"id": "domain/billing/Invoice.go#Invoice", "name": "Invoice", "domain": "billing"} {
			var got types.String
			resp.State.GetAttribute(ctx, path.Root(attr), &got)
			if got.ValueString() != want {
				t.Errorf("%s: expected %q, got %q", attr, want, got.ValueString())
			}
		}
	})

	t.Run("accepts backslashes", func(t *testing.T) {
		if resp := runImport(t, `domain\billing\Invoice.go#Invoice`); resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
	})

	for name, id := range map[string]string{
		"no symbol":            "domain/billing/Invoice.go",
		"wrong layer":          "adapters/billing/Invoice.go#Invoice",
		"file does not match":  "domain/billing/Other.go#Invoice",
		"wrong extension":      "domain/billing/Invoice.ts#Invoice",
		"not an exported name": "domain/billing/invoice.go#invoice",
		"empty":                "",
	} {
		t.Run("rejects "+name, func(t *testing.T) {
			resp := runImport(t, id)
			if !resp.Diagnostics.HasError() {
				t.Fatalf("expected an error for %q", id)
			}
			if got := resp.Diagnostics.Errors()[0].Detail(); !contains(got, "domain/<domain>/<Name>.go#<Name>") {
				t.Errorf("expected the error to name the expected format, got %q", got)
			}
		})
	}
}

type upgradeResource struct{}

func (upgradeResource) Metadata(context.Context, resource.MetadataRequest, *resource.MetadataResponse) {
}
func (upgradeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = importSchema
}
func (upgradeResource) Create(context.Context, resource.CreateRequest, *resource.CreateResponse) {}
func (upgradeResource) Read(context.Context, resource.ReadRequest, *resource.ReadResponse)       {}
func (upgradeResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {}
func (upgradeResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {}

func TestUpgradeState(t *testing.T) {
	ctx := context.Background()
	upgraders := fragment.UpgradeState(ctx, upgradeResource{})
	v0, ok := upgraders[0]
	if !ok {
		t.Fatal("expected an upgrader from version 0")
	}

	// State written by 0.1.0: no sha256 in the fragments and no drift.
	raw := `{"id":"domain/billing/Invoice.go#Invoice","name":"Invoice","domain":"billing",` +
		`"fragments":[{"path":"domain/billing/Invoice.go","symbol":"Invoice","start_line":3,"end_line":5}]}`
	resp := &resource.UpgradeStateResponse{State: tfsdk.State{
		Schema: importSchema,
		Raw:    tftypes.NewValue(importSchema.Type().TerraformType(ctx), nil),
	}}
	v0.StateUpgrader(ctx, resource.UpgradeStateRequest{RawState: &tfprotov6.RawState{JSON: []byte(raw)}}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}

	var name types.String
	resp.State.GetAttribute(ctx, path.Root("name"), &name)
	if name.ValueString() != "Invoice" {
		t.Errorf("expected name to be kept, got %q", name.ValueString())
	}
	var drift types.List
	resp.State.GetAttribute(ctx, path.Root("drift"), &drift)
	if !drift.IsNull() {
		t.Errorf("expected drift to be null, got %v", drift)
	}
	var fragments types.List
	resp.State.GetAttribute(ctx, path.Root("fragments"), &fragments)
	got := models(t, fragments)
	if len(got) != 1 || got[0].StartLine.ValueInt64() != 3 || !got[0].Sha256.IsNull() {
		t.Errorf("expected one fragment with lines kept and no sha256, got %+v", got)
	}

	t.Run("rejects state it cannot read", func(t *testing.T) {
		resp := &resource.UpgradeStateResponse{State: tfsdk.State{Schema: importSchema}}
		v0.StateUpgrader(ctx, resource.UpgradeStateRequest{RawState: &tfprotov6.RawState{JSON: []byte(`{"unknown":1}`)}}, resp)
		if !resp.Diagnostics.HasError() {
			t.Error("expected an error")
		}
	})
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
