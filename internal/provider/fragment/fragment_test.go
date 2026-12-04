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
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	"github.com/matttrach/terraform-provider-arch/internal/provider/fragment"
)

func setup(t *testing.T) (*code_client.MemoryCodeClient, []fragment.Ref) {
	t.Helper()
	client := &code_client.MemoryCodeClient{}
	for _, name := range []string{"User", "Account"} {
		if err := client.WriteEntity("/root/domain/billing/"+name+".go", "go", ir.Entity{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	return client, []fragment.Ref{
		{Path: "domain/billing/User.go", Symbol: "User"},
		{Path: "domain/billing/Account.go", Symbol: "Account"},
	}
}

func models(t *testing.T, list types.List) []fragment.Model {
	t.Helper()
	var out []fragment.Model
	if d := list.ElementsAs(context.Background(), &out, false); d.HasError() {
		t.Fatal(d)
	}
	return out
}

func strings(t *testing.T, list types.List) []string {
	t.Helper()
	var out []string
	if d := list.ElementsAs(context.Background(), &out, false); d.HasError() {
		t.Fatal(d)
	}
	return out
}

func TestLocateRecordsDigests(t *testing.T) {
	ctx := context.Background()
	client, refs := setup(t)
	list, found, diags := fragment.Locate(ctx, client, "/root", refs)
	if diags.HasError() || !found {
		t.Fatalf("found=%v diags=%v", found, diags)
	}
	for _, m := range models(t, list) {
		if len(m.Sha256.ValueString()) != 64 {
			t.Errorf("%s: expected a sha256, got %q", m.Symbol, m.Sha256.ValueString())
		}
	}
}

func TestRefresh(t *testing.T) {
	ctx := context.Background()

	t.Run("no drift when the code is unchanged", func(t *testing.T) {
		client, refs := setup(t)
		prior, _, _ := fragment.Locate(ctx, client, "/root", refs)
		list, drift, found, diags := fragment.Refresh(ctx, client, "/root", refs, prior)
		if diags.HasError() || !found {
			t.Fatalf("found=%v diags=%v", found, diags)
		}
		if got := strings(t, drift); len(got) != 0 {
			t.Errorf("expected no drift, got %v", got)
		}
		if !list.Equal(prior) {
			t.Errorf("expected fragments to be unchanged")
		}
	})

	t.Run("reports an edited fragment and keeps its recorded digest", func(t *testing.T) {
		client, refs := setup(t)
		prior, _, _ := fragment.Locate(ctx, client, "/root", refs)
		client.Tamper("/root/domain/billing/Account.go", "Account")

		list, drift, found, diags := fragment.Refresh(ctx, client, "/root", refs, prior)
		if diags.HasError() || !found {
			t.Fatalf("found=%v diags=%v", found, diags)
		}
		if got := strings(t, drift); len(got) != 1 || got[0] != "domain/billing/Account.go#Account" {
			t.Errorf("expected Account to drift, got %v", got)
		}
		if !list.Equal(prior) {
			t.Errorf("expected the recorded digest to be kept so the drift persists")
		}

		// A second refresh against the refreshed state still reports the drift.
		_, drift, _, _ = fragment.Refresh(ctx, client, "/root", refs, list)
		if got := strings(t, drift); len(got) != 1 {
			t.Errorf("expected the drift to persist, got %v", got)
		}
	})

	t.Run("adopts the current digest when none was recorded", func(t *testing.T) {
		client, refs := setup(t)
		client.Tamper("/root/domain/billing/User.go", "User")
		list, drift, found, _ := fragment.Refresh(ctx, client, "/root", refs, types.ListNull(fragment.ObjectType))
		if !found {
			t.Fatal("expected the fragments to be found")
		}
		if got := strings(t, drift); len(got) != 0 {
			t.Errorf("expected no drift without a recorded digest, got %v", got)
		}
		for _, m := range models(t, list) {
			if m.Sha256.ValueString() == "" {
				t.Errorf("%s: expected the current digest to be recorded", m.Symbol)
			}
		}
	})

	t.Run("not found when a fragment is missing", func(t *testing.T) {
		client, refs := setup(t)
		prior, _, _ := fragment.Locate(ctx, client, "/root", refs)
		_ = client.Remove("/root/domain/billing/User.go", "User")
		_, _, found, diags := fragment.Refresh(ctx, client, "/root", refs, prior)
		if found || diags.HasError() {
			t.Errorf("expected not found without an error, got found=%v diags=%v", found, diags)
		}
	})
}

var testSchema = schema.Schema{Attributes: map[string]schema.Attribute{
	"id":        fragment.IDAttribute(),
	"fragments": fragment.ListAttribute(),
	"drift":     fragment.DriftAttribute(),
}}

type testModel struct {
	ID        types.String `tfsdk:"id"`
	Fragments types.List   `tfsdk:"fragments"`
	Drift     types.List   `tfsdk:"drift"`
}

func newState(t *testing.T, m *testModel) tfsdk.State {
	t.Helper()
	s := tfsdk.State{Schema: testSchema, Raw: tftypes.NewValue(testSchema.Type().TerraformType(context.Background()), nil)}
	if m != nil {
		if d := s.Set(context.Background(), m); d.HasError() {
			t.Fatal(d)
		}
	}
	return s
}

func TestModifyPlan(t *testing.T) {
	ctx := context.Background()
	client, refs := setup(t)
	fragments, _, _ := fragment.Locate(ctx, client, "/root", refs)
	drifted, _ := types.ListValueFrom(ctx, types.StringType, []string{refs[0].ID()})

	run := func(t *testing.T, state, plan *testModel) *resource.ModifyPlanResponse {
		t.Helper()
		st := newState(t, state)
		pl := newState(t, plan)
		req := resource.ModifyPlanRequest{State: st, Plan: tfsdk.Plan{Schema: testSchema, Raw: pl.Raw}}
		resp := &resource.ModifyPlanResponse{Plan: req.Plan}
		fragment.ModifyPlan(ctx, req, resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		return resp
	}

	t.Run("plans regeneration when the state has drift", func(t *testing.T) {
		m := &testModel{ID: types.StringValue(refs[0].ID()), Fragments: fragments, Drift: drifted}
		resp := run(t, m, m)
		var got types.List
		resp.Plan.GetAttribute(ctx, path.Root("fragments"), &got)
		if !got.IsUnknown() {
			t.Errorf("expected fragments to be unknown, got %v", got)
		}
		resp.Plan.GetAttribute(ctx, path.Root("drift"), &got)
		if !got.Equal(fragment.NoDrift()) {
			t.Errorf("expected drift to be planned empty, got %v", got)
		}
		if resp.Diagnostics.WarningsCount() != 1 {
			t.Errorf("expected one warning, got %v", resp.Diagnostics)
		}
	})

	t.Run("leaves the plan alone without drift", func(t *testing.T) {
		m := &testModel{ID: types.StringValue(refs[0].ID()), Fragments: fragments, Drift: fragment.NoDrift()}
		resp := run(t, m, m)
		var got types.List
		resp.Plan.GetAttribute(ctx, path.Root("fragments"), &got)
		if !got.Equal(fragments) {
			t.Errorf("expected fragments to be kept, got %v", got)
		}
		if len(resp.Diagnostics) != 0 {
			t.Errorf("expected no diagnostics, got %v", resp.Diagnostics)
		}
	})

	t.Run("leaves creates and destroys alone", func(t *testing.T) {
		m := &testModel{ID: types.StringValue(refs[0].ID()), Fragments: fragments, Drift: drifted}
		if resp := run(t, nil, m); len(resp.Diagnostics) != 0 {
			t.Errorf("create: expected no diagnostics, got %v", resp.Diagnostics)
		}
		if resp := run(t, m, nil); len(resp.Diagnostics) != 0 {
			t.Errorf("destroy: expected no diagnostics, got %v", resp.Diagnostics)
		}
	})
}
