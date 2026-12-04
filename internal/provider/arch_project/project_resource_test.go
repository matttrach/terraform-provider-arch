// Copyright matttrach 2026

package arch_project

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/catalog"
	pc "github.com/matttrach/terraform-provider-arch/internal/provider/project_client"
	"github.com/matttrach/terraform-provider-arch/internal/provider/provider_data"
)

const target = "/target"

func TestProjectResourceMetadata(t *testing.T) {
	res := resource.MetadataResponse{}
	(&projectResource{}).Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "arch"}, &res)
	if res.TypeName != "arch_project" {
		t.Errorf("got %q", res.TypeName)
	}
}

func TestProjectResourceSchema(t *testing.T) {
	s := projectSchema(t)
	for _, computed := range []string{"id", "files", "versions", "install"} {
		if !s.Attributes[computed].IsComputed() {
			t.Errorf("expected %s to be computed", computed)
		}
	}
	if !s.Attributes["module"].IsRequired() {
		t.Error("expected module to be required")
	}
	if a, ok := s.Attributes["module"].(schema.StringAttribute); !ok || len(a.PlanModifiers) == 0 {
		t.Error("expected module to require replacement")
	}
	if a, ok := s.Attributes["workspaces"].(schema.ListAttribute); !ok || len(a.PlanModifiers) == 0 {
		t.Error("expected workspaces to require replacement")
	}
	if a, ok := s.Attributes["install"].(schema.BoolAttribute); !ok || len(a.PlanModifiers) == 0 || a.Default == nil {
		t.Error("expected install to default and require replacement")
	}
}

func TestProjectResourceConfigure(t *testing.T) {
	r := &projectResource{}
	resp := resource.ConfigureResponse{}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: &provider_data.ProviderData{TargetPath: target, Language: "go"}}, &resp)
	if resp.Diagnostics.HasError() || r.targetPath != target || r.language != "go" {
		t.Errorf("configure: %+v %v", r, resp.Diagnostics)
	}
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: "nope"}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Error("expected an error for unexpected provider data")
	}
}

func TestProjectResourceCreate(t *testing.T) {
	t.Run("go", func(t *testing.T) {
		client := &pc.MemoryProjectClient{}
		r := &projectResource{targetPath: target, language: "go", projectClient: client}
		state := create(t, r, model(t, "example.com/birds", nil, true))
		if state.ID.ValueString() != "example.com/birds" {
			t.Errorf("id: got %s", state.ID)
		}
		if got := files(t, state); len(got) != 1 || got[0].Path != "go.mod" || got[0].SHA256 == "" {
			t.Errorf("files: got %v", got)
		}
		if got := versions(t, state); got["go"] != catalog.Go {
			t.Errorf("versions: got %v", got)
		}
		if len(client.Installed) != 0 {
			t.Error("a Go project has nothing to install")
		}
	})

	t.Run("typescript installs and records every file", func(t *testing.T) {
		client := &pc.MemoryProjectClient{}
		r := &projectResource{targetPath: target, language: "typescript", projectClient: client}
		state := create(t, r, model(t, "birds", []string{"packages/*"}, true))
		if got := files(t, state); len(got) != 5 {
			t.Errorf("files: got %v", got)
		}
		if got := versions(t, state); got["typescript"] != catalog.TypeScript {
			t.Errorf("versions: got %v", got)
		}
		if len(client.Installed) != 1 {
			t.Error("expected dependencies to be installed")
		}
	})

	t.Run("existing files are kept and reported", func(t *testing.T) {
		client := &pc.MemoryProjectClient{Files: map[string]map[string][]byte{target: {"tsconfig.json": []byte("{}")}}}
		r := &projectResource{targetPath: target, language: "typescript", projectClient: client}
		resp := createResponse(t, r, model(t, "birds", nil, false))
		if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 1 {
			t.Fatalf("expected one warning: %v", resp.Diagnostics)
		}
		if !strings.Contains(resp.Diagnostics.Warnings()[0].Detail(), "tsconfig.json") {
			t.Errorf("warning: %v", resp.Diagnostics.Warnings()[0].Detail())
		}
		if string(client.Files[target]["tsconfig.json"]) != "{}" {
			t.Error("an existing file was overwritten")
		}
	})

	t.Run("failure", func(t *testing.T) {
		r := &projectResource{targetPath: target, language: "go", projectClient: &pc.MemoryProjectClient{CreateErr: errors.New("boom")}}
		resp := createResponse(t, r, model(t, "example.com/birds", nil, true))
		if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "boom") {
			t.Errorf("expected the failure to surface: %v", resp.Diagnostics)
		}
	})

	t.Run("no target", func(t *testing.T) {
		r := &projectResource{language: "go", projectClient: &pc.MemoryProjectClient{}}
		if resp := createResponse(t, r, model(t, "example.com/birds", nil, true)); !resp.Diagnostics.HasError() {
			t.Error("expected an error without target_path")
		}
	})
}

func TestProjectResourceRead(t *testing.T) {
	client := &pc.MemoryProjectClient{}
	r := &projectResource{targetPath: target, language: "go", projectClient: client}
	state := create(t, r, model(t, "example.com/birds", nil, true))

	read := func() resource.ReadResponse {
		s := stateOf(t, state)
		resp := resource.ReadResponse{State: s}
		r.Read(context.Background(), resource.ReadRequest{State: s}, &resp)
		return resp
	}
	if resp := read(); resp.Diagnostics.HasError() || resp.State.Raw.IsNull() {
		t.Fatalf("expected the project to be read: %v", resp.Diagnostics)
	}
	delete(client.Files[target], "go.mod")
	if resp := read(); resp.Diagnostics.HasError() || !resp.State.Raw.IsNull() {
		t.Errorf("expected a project without go.mod to be removed from state: %v", resp.Diagnostics)
	}
}

func TestProjectResourceDelete(t *testing.T) {
	client := &pc.MemoryProjectClient{}
	r := &projectResource{targetPath: target, language: "typescript", projectClient: client}
	state := create(t, r, model(t, "birds", nil, true))
	client.Files[target]["package.json"] = []byte(`{"edited":true}`)

	s := stateOf(t, state)
	resp := resource.DeleteResponse{State: s}
	r.Delete(context.Background(), resource.DeleteRequest{State: s}, &resp)
	if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 1 {
		t.Fatalf("expected a warning for the edited package.json: %v", resp.Diagnostics)
	}
	if _, ok := client.Files[target]["package.json"]; !ok {
		t.Error("the edited package.json was removed")
	}
	if _, ok := client.Files[target]["tsconfig.json"]; ok {
		t.Error("tsconfig.json was not removed")
	}

	r.projectClient = &pc.MemoryProjectClient{DeleteErr: errors.New("boom")}
	resp = resource.DeleteResponse{State: s}
	r.Delete(context.Background(), resource.DeleteRequest{State: s}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Error("expected the failure to surface")
	}
}

func TestProjectResourceModifyPlan(t *testing.T) {
	cases := []struct {
		name       string
		language   string
		module     string
		workspaces []string
		ok         bool
	}{
		{"go", "go", "example.com/birds", nil, true},
		{"go bad module", "go", "Bad Module", nil, false},
		{"go workspaces", "go", "example.com/birds", []string{"a"}, false},
		{"ts", "typescript", "@acme/birds", []string{"packages/*"}, true},
		{"ts bad name", "typescript", "Birds", nil, false},
		{"ts bad workspace", "typescript", "birds", []string{"../x"}, false},
		{"unconfigured", "", "Anything Goes", nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &projectResource{targetPath: target, language: tc.language}
			plan := planOf(t, model(t, tc.module, tc.workspaces, true))
			resp := resource.ModifyPlanResponse{Plan: plan}
			r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{Plan: plan}, &resp)
			if tc.ok == resp.Diagnostics.HasError() {
				t.Errorf("ok=%v, diagnostics %v", tc.ok, resp.Diagnostics)
			}
		})
	}
}

func TestProjectResourceImportState(t *testing.T) {
	r := &projectResource{targetPath: target, language: "go", projectClient: &pc.MemoryProjectClient{
		Files: map[string]map[string][]byte{target: {"go.mod": []byte("module example.com/birds\n")}},
	}}
	s := projectSchema(t)
	empty := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	resp := resource.ImportStateResponse{State: empty}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "example.com/birds"}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}

	read := resource.ReadResponse{State: resp.State}
	r.Read(context.Background(), resource.ReadRequest{State: resp.State}, &read)
	if read.Diagnostics.HasError() {
		t.Fatal(read.Diagnostics)
	}
	var got projectResourceModel
	read.Diagnostics.Append(read.State.Get(context.Background(), &got)...)
	if got.Module.ValueString() != "example.com/birds" || !got.Install.ValueBool() || len(got.Files.Elements()) != 0 || got.Versions.IsNull() {
		t.Errorf("imported state: %+v", got)
	}

	resp = resource.ImportStateResponse{State: empty}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: " "}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Error("expected an empty import id to fail")
	}
}

// helpers

func projectSchema(t *testing.T) schema.Schema {
	t.Helper()
	resp := resource.SchemaResponse{}
	(&projectResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	return resp.Schema
}

// model is a planned resource: the computed attributes are unknown.
func model(t *testing.T, module string, workspaces []string, install bool) projectResourceModel {
	t.Helper()
	ws := types.ListNull(types.StringType)
	if workspaces != nil {
		list, diags := types.ListValueFrom(context.Background(), types.StringType, workspaces)
		if diags.HasError() {
			t.Fatal(diags)
		}
		ws = list
	}
	return projectResourceModel{
		ID:         types.StringUnknown(),
		Module:     types.StringValue(module),
		Workspaces: ws,
		Install:    types.BoolValue(install),
		Files:      types.ListUnknown(fileType),
		Versions:   types.MapUnknown(types.StringType),
	}
}

func planOf(t *testing.T, m projectResourceModel) tfsdk.Plan {
	t.Helper()
	s := projectSchema(t)
	p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	if d := p.Set(context.Background(), &m); d.HasError() {
		t.Fatal(d)
	}
	return p
}

func stateOf(t *testing.T, m projectResourceModel) tfsdk.State {
	t.Helper()
	s := projectSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	if d := st.Set(context.Background(), &m); d.HasError() {
		t.Fatal(d)
	}
	return st
}

func createResponse(t *testing.T, r *projectResource, m projectResourceModel) resource.CreateResponse {
	t.Helper()
	s := projectSchema(t)
	resp := resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: planOf(t, m)}, &resp)
	return resp
}

func create(t *testing.T, r *projectResource, m projectResourceModel) projectResourceModel {
	t.Helper()
	resp := createResponse(t, r, m)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	var got projectResourceModel
	if d := resp.State.Get(context.Background(), &got); d.HasError() {
		t.Fatal(d)
	}
	return got
}

func files(t *testing.T, m projectResourceModel) []pc.WrittenFile {
	t.Helper()
	var elems []struct {
		Path   types.String `tfsdk:"path"`
		SHA256 types.String `tfsdk:"sha256"`
	}
	if d := m.Files.ElementsAs(context.Background(), &elems, false); d.HasError() {
		t.Fatal(d)
	}
	var out []pc.WrittenFile
	for _, e := range elems {
		out = append(out, pc.WrittenFile{Path: e.Path.ValueString(), SHA256: e.SHA256.ValueString()})
	}
	return out
}

func versions(t *testing.T, m projectResourceModel) map[string]string {
	t.Helper()
	out := map[string]string{}
	if d := m.Versions.ElementsAs(context.Background(), &out, false); d.HasError() {
		t.Fatal(d)
	}
	return out
}
