// Copyright matttrach 2026

package arch_presenter

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	cc "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	"github.com/matttrach/terraform-provider-arch/internal/provider/fragment"
	wc "github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
)

const (
	target      = "/target"
	presenterID = "presenters/SitePresenter.ts#SitePresenter"
)

func testSchema(t *testing.T) schema.Schema {
	t.Helper()
	var s resource.SchemaResponse
	(&presenterResource{}).Schema(context.Background(), resource.SchemaRequest{}, &s)
	if s.Diagnostics.HasError() {
		t.Fatal(s.Diagnostics)
	}
	return s.Schema
}

// objectType is the type of a nested object attribute, or of the elements of a nested list.
func objectType(t *testing.T, a schema.Attribute) types.ObjectType {
	t.Helper()
	switch typ := a.GetType().(type) {
	case types.ObjectType:
		return typ
	case types.ListType:
		return as[types.ObjectType](t, typ.ElemType)
	}
	t.Fatalf("unexpected type %T", a.GetType())
	return types.ObjectType{}
}

func stringMapValue(t *testing.T, m map[string]string) types.Map {
	t.Helper()
	if m == nil {
		return types.MapNull(types.StringType)
	}
	v, d := types.MapValueFrom(context.Background(), types.StringType, m)
	if d.HasError() {
		t.Fatal(d)
	}
	return v
}

// view is the configuration of one view in a test.
type view struct {
	name, kind, groupBy, sortBy string
	params, fields, items       map[string]string
	sources                     []sitemapSourceModel
}

func optString(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

// testModel is a sitemap-backed presenter of photos; views replace its views when given.
func testModel(t *testing.T, sourced bool, views ...view) presenterResourceModel {
	t.Helper()
	ctx := context.Background()
	s := testSchema(t)
	entityType := objectType(t, s.Attributes["entity"])
	fieldType := as[types.ObjectType](t, as[types.ListType](t, entityType.AttrTypes["fields"]).ElemType)
	fields, d := types.ListValueFrom(ctx, fieldType, []fieldModel{
		{Name: types.StringValue("title"), Type: types.StringValue("string"), Optional: types.BoolValue(false)},
		{Name: types.StringValue("width"), Type: types.StringValue("int"), Optional: types.BoolNull()},
	})
	if d.HasError() {
		t.Fatal(d)
	}
	entity, d := types.ObjectValueFrom(ctx, entityType.AttrTypes, entityModel{
		Name: types.StringValue("Photo"), Domain: types.StringValue("photos"), Fields: fields, ID: types.StringValue("photo_id"),
	})
	if d.HasError() {
		t.Fatal(d)
	}
	source := types.ObjectNull(objectType(t, s.Attributes["source"]).AttrTypes)
	if sourced {
		source, d = types.ObjectValueFrom(ctx, source.AttributeTypes(ctx), sourceModel{
			JSONFile: types.StringValue("photos.json"), SiteURLEnv: types.StringValue("SITE_URL"), SiteURL: types.StringValue("http://localhost:4321"),
		})
		if d.HasError() {
			t.Fatal(d)
		}
	}
	if len(views) == 0 {
		views = []view{
			{name: "home", kind: "object", fields: map[string]string{"canonical": "site + '/'"}},
			{name: "photo_pages", params: map[string]string{"photo": "photo.id"}, fields: map[string]string{"canonical": "site + '/' + photo.id + '/'", "width": "photo.width"}},
			{name: "sitemap_xml", kind: "sitemap_xml", sources: []sitemapSourceModel{
				{View: types.StringValue("home"), Loc: types.StringValue("canonical"), Image: types.StringNull()},
				{View: types.StringValue("photo_pages"), Loc: types.StringValue("canonical"), Image: types.StringNull()},
			}},
		}
	}
	viewType := objectType(t, s.Attributes["views"])
	jsonLDType := as[types.ObjectType](t, viewType.AttrTypes["json_ld"])
	sourceType := as[types.ObjectType](t, as[types.ListType](t, viewType.AttrTypes["sources"]).ElemType)
	var models []viewModel
	for _, v := range views {
		sources := types.ListNull(sourceType)
		if v.sources != nil {
			sources, d = types.ListValueFrom(ctx, sourceType, v.sources)
			if d.HasError() {
				t.Fatal(d)
			}
		}
		models = append(models, viewModel{
			Name: types.StringValue(v.name), Kind: optString(v.kind), GroupBy: optString(v.groupBy), SortBy: optString(v.sortBy),
			Params: stringMapValue(t, v.params), Fields: stringMapValue(t, v.fields), Items: stringMapValue(t, v.items),
			JSONLD: types.ObjectNull(jsonLDType.AttrTypes), Sources: sources,
		})
	}
	viewList, d := types.ListValueFrom(ctx, viewType, models)
	if d.HasError() {
		t.Fatal(d)
	}
	return presenterResourceModel{
		ID: types.StringUnknown(), Name: types.StringValue("SitePresenter"), UseCase: types.StringValue("ListPhotos"),
		Output: types.StringValue("photos"), Entity: entity, SortBy: types.StringValue("photo.title"), Source: source,
		Views: viewList, Fragments: types.ListUnknown(fragment.ObjectType), Drift: types.ListUnknown(types.StringType),
	}
}

func newFit(language string, verifyErr error) presenterResource {
	return presenterResource{
		targetPath:      target,
		language:        language,
		codeClient:      &cc.MemoryCodeClient{},
		workspaceClient: &wc.MemoryWorkspaceClient{VerifyErr: verifyErr},
	}
}

func clients(t *testing.T, r presenterResource) (*cc.MemoryCodeClient, *wc.MemoryWorkspaceClient) {
	return as[*cc.MemoryCodeClient](t, r.codeClient), as[*wc.MemoryWorkspaceClient](t, r.workspaceClient)
}

func plan(t *testing.T, data presenterResourceModel) tfsdk.Plan {
	t.Helper()
	p := tfsdk.Plan{Schema: testSchema(t), Raw: tftypes.NewValue(testSchema(t).Type().TerraformType(context.Background()), nil)}
	if d := p.Set(context.Background(), &data); d.HasError() {
		t.Fatal(d)
	}
	return p
}

func state(t *testing.T, data *presenterResourceModel) tfsdk.State {
	t.Helper()
	s := tfsdk.State{Schema: testSchema(t), Raw: tftypes.NewValue(testSchema(t).Type().TerraformType(context.Background()), nil)}
	if data != nil {
		if d := s.Set(context.Background(), data); d.HasError() {
			t.Fatal(d)
		}
	}
	return s
}

func create(t *testing.T, r presenterResource, data presenterResourceModel) (*resource.CreateResponse, presenterResourceModel) {
	t.Helper()
	resp := &resource.CreateResponse{State: state(t, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan(t, data)}, resp)
	var got presenterResourceModel
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Get(context.Background(), &got)...)
	}
	return resp, got
}

func fragmentSymbols(t *testing.T, list types.List) []string {
	t.Helper()
	var symbols []string
	for _, v := range list.Elements() {
		attrs := as[types.Object](t, v).Attributes()
		symbol := as[types.String](t, attrs["symbol"]).ValueString()
		file := as[types.String](t, attrs["path"]).ValueString()
		symbols = append(symbols, strings.ReplaceAll(file, "\\", "/")+"#"+symbol)
	}
	return symbols
}

func TestPresenterResourceMetadata(t *testing.T) {
	resp := resource.MetadataResponse{}
	(&presenterResource{}).Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "arch"}, &resp)
	if resp.TypeName != "arch_presenter" {
		t.Errorf("Metadata() type name = %q, want arch_presenter", resp.TypeName)
	}
}

func TestPresenterResourceSchema(t *testing.T) {
	s := testSchema(t)
	if s.Version != fragment.SchemaVersion {
		t.Errorf("expected schema version %d, got %d", fragment.SchemaVersion, s.Version)
	}
	for _, computed := range []string{"id", "fragments", "drift"} {
		if !s.Attributes[computed].IsComputed() {
			t.Errorf("expected %s to be computed", computed)
		}
	}
	if a, ok := s.Attributes["name"].(schema.StringAttribute); !ok || len(a.PlanModifiers) == 0 {
		t.Errorf("expected name to require replacement")
	}
	for _, required := range []string{"name", "use_case", "output", "entity", "views"} {
		if !s.Attributes[required].IsRequired() {
			t.Errorf("expected %s to be required", required)
		}
	}
	for _, optional := range []string{"sort_by", "source"} {
		if !s.Attributes[optional].IsOptional() {
			t.Errorf("expected %s to be optional", optional)
		}
	}
	if _, ok := (&presenterResource{}).UpgradeState(context.Background())[0]; !ok {
		t.Error("expected an upgrader from version 0")
	}
}

func TestPresenterResourceCreate(t *testing.T) {
	t.Run("Writes the presenter and its spec under presenters", func(t *testing.T) {
		r := newFit("typescript", nil)
		resp, got := create(t, r, testModel(t, true))
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		code, ws := clients(t, r)
		if len(ws.Committed) != 1 || len(ws.Verified) != 1 || ws.Released != 1 {
			t.Errorf("expected one verified commit, got %+v", ws)
		}
		if got.ID.ValueString() != presenterID {
			t.Errorf("id = %q, want %q", got.ID.ValueString(), presenterID)
		}
		want := []string{presenterID, "presenters/SitePresenter.ts#sitePresenter", "presenters/SitePresenter.spec.ts#SitePresenter"}
		if diff := strings.Join(fragmentSymbols(t, got.Fragments), ","); diff != strings.Join(want, ",") {
			t.Errorf("fragments = %s, want %v", diff, want)
		}
		p := code.Presenters[target+"/presenters/SitePresenter.ts"]
		if p.IDKey != "photo_id" || p.Source == nil || len(p.Views) != 3 || p.Views[2].Kind != ir.ViewSitemapXML {
			t.Errorf("expected the compiled presenter to be written, got %+v", p)
		}
		if len(p.Fixture.Records) == 0 {
			t.Errorf("expected the presenter to carry its fixture")
		}
		if _, ok := code.PresenterTests[target+"/presenters/SitePresenter.spec.ts"]; !ok {
			t.Errorf("expected the spec to be written")
		}
		if len(got.Drift.Elements()) != 0 {
			t.Errorf("expected no drift, got %v", got.Drift)
		}
	})

	t.Run("Without a source there is no const object", func(t *testing.T) {
		r := newFit("typescript", nil)
		resp, got := create(t, r, testModel(t, false))
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		want := []string{presenterID, "presenters/SitePresenter.spec.ts#SitePresenter"}
		if diff := strings.Join(fragmentSymbols(t, got.Fragments), ","); diff != strings.Join(want, ",") {
			t.Errorf("fragments = %s, want %v", diff, want)
		}
	})

	failures := []struct {
		name, language, summary, detail string
		verifyErr                       error
		data                            presenterResourceModel
		opened                          bool
	}{
		{"A Go target is rejected", "go", "Unsupported Language", "presenters are TypeScript only", nil, testModel(t, true), false},
		{
			"An invalid expression is rejected", "typescript", "Invalid Presenter", "photo.nope", nil,
			testModel(t, false, view{name: "titles", fields: map[string]string{"title": "photo.nope"}}), false,
		},
		{"Failed verification commits nothing", "typescript", "TDD Verification Failed", "type error", errors.New("type error"), testModel(t, true), true},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			r := newFit(tc.language, tc.verifyErr)
			resp, _ := create(t, r, tc.data)
			if !resp.Diagnostics.HasError() {
				t.Fatal("expected an error")
			}
			d := resp.Diagnostics.Errors()[0]
			if d.Summary() != tc.summary || !strings.Contains(d.Detail(), tc.detail) {
				t.Errorf("got %q: %q, want %q containing %q", d.Summary(), d.Detail(), tc.summary, tc.detail)
			}
			_, ws := clients(t, r)
			if (len(ws.Opened) > 0) != tc.opened || len(ws.Committed) != 0 {
				t.Errorf("expected opened=%v and no commit, got %+v", tc.opened, ws)
			}
		})
	}
}

func TestPresenterResourceReadAndDelete(t *testing.T) {
	ctx := context.Background()
	r := newFit("typescript", nil)
	_, created := create(t, r, testModel(t, true))

	t.Run("Read refreshes the fragments", func(t *testing.T) {
		resp := &resource.ReadResponse{State: state(t, &created)}
		r.Read(ctx, resource.ReadRequest{State: state(t, &created)}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		var got presenterResourceModel
		resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
		if len(got.Fragments.Elements()) != 3 || got.ID.ValueString() != presenterID {
			t.Errorf("unexpected state after read: %+v", got)
		}
	})

	t.Run("Delete removes every fragment", func(t *testing.T) {
		resp := &resource.DeleteResponse{State: state(t, &created)}
		r.Delete(ctx, resource.DeleteRequest{State: state(t, &created)}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		code, _ := clients(t, r)
		for _, ref := range refs("SitePresenter", true) {
			if _, _, err := code.Locate(target+"/"+ref.Path, ref.Symbol); err == nil {
				t.Errorf("expected %s to be removed", ref.ID())
			}
		}
	})

	t.Run("Read drops a presenter that is gone", func(t *testing.T) {
		resp := &resource.ReadResponse{State: state(t, &created)}
		r.Read(ctx, resource.ReadRequest{State: state(t, &created)}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		if !resp.State.Raw.IsNull() {
			t.Errorf("expected the resource to be removed from state")
		}
	})
}

func config(t *testing.T, data presenterResourceModel) tfsdk.Config {
	t.Helper()
	p := plan(t, data)
	return tfsdk.Config(p)
}

func TestPresenterResourceValidateConfig(t *testing.T) {
	ctx := context.Background()
	t.Run("A valid presenter passes", func(t *testing.T) {
		resp := &resource.ValidateConfigResponse{}
		(&presenterResource{}).ValidateConfig(ctx, resource.ValidateConfigRequest{Config: config(t, testModel(t, true))}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
	})
	t.Run("An expression of the wrong type is rejected at plan time", func(t *testing.T) {
		resp := &resource.ValidateConfigResponse{}
		data := testModel(t, false, view{name: "titles", fields: map[string]string{"title": "photo.title"}, params: map[string]string{"photo": "photo.width"}})
		(&presenterResource{}).ValidateConfig(ctx, resource.ValidateConfigRequest{Config: config(t, data)}, resp)
		if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "param photo must be a string") {
			t.Errorf("expected a params error, got %v", resp.Diagnostics)
		}
	})
	t.Run("An invalid field type is rejected at plan time", func(t *testing.T) {
		data := testModel(t, false)
		entityType := objectType(t, testSchema(t).Attributes["entity"])
		fieldType := as[types.ObjectType](t, as[types.ListType](t, entityType.AttrTypes["fields"]).ElemType)
		fields, _ := types.ListValueFrom(ctx, fieldType, []fieldModel{{Name: types.StringValue("title"), Type: types.StringValue("text"), Optional: types.BoolNull()}})
		data.Entity, _ = types.ObjectValueFrom(ctx, entityType.AttrTypes, entityModel{
			Name: types.StringValue("Photo"), Domain: types.StringValue("photos"), Fields: fields, ID: types.StringNull(),
		})
		resp := &resource.ValidateConfigResponse{}
		(&presenterResource{}).ValidateConfig(ctx, resource.ValidateConfigRequest{Config: config(t, data)}, resp)
		if !resp.Diagnostics.HasError() || resp.Diagnostics.Errors()[0].Summary() != "Invalid Field Type" {
			t.Errorf("expected an invalid field type, got %v", resp.Diagnostics)
		}
	})
	t.Run("Unknown views wait for apply", func(t *testing.T) {
		data := testModel(t, true)
		data.Views = types.ListUnknown(objectType(t, testSchema(t).Attributes["views"]))
		resp := &resource.ValidateConfigResponse{}
		(&presenterResource{}).ValidateConfig(ctx, resource.ValidateConfigRequest{Config: config(t, data)}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
	})
}

func TestPresenterResourceModifyPlan(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		language string
		wantErr  bool
	}{{"typescript", false}, {"go", true}, {"", false}} {
		t.Run("language "+tc.language, func(t *testing.T) {
			p := plan(t, testModel(t, true))
			resp := &resource.ModifyPlanResponse{Plan: p}
			(&presenterResource{language: tc.language}).ModifyPlan(ctx, resource.ModifyPlanRequest{Plan: p, State: state(t, nil)}, resp)
			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Errorf("ModifyPlan() errors = %v, want an error: %v", resp.Diagnostics, tc.wantErr)
			}
		})
	}
}

func TestPresenterImportState(t *testing.T) {
	ctx := context.Background()
	for id, want := range map[string]bool{
		presenterID: true,
		"presenters/site/SitePresenter.ts#SitePresenter": false,
		"presenters/SitePresenter.ts#Other":              false,
	} {
		t.Run(id, func(t *testing.T) {
			resp := &resource.ImportStateResponse{State: state(t, nil)}
			(&presenterResource{language: "typescript"}).ImportState(ctx, resource.ImportStateRequest{ID: id}, resp)
			if resp.Diagnostics.HasError() == want {
				t.Fatalf("import %q: errors %v, want accepted: %v", id, resp.Diagnostics, want)
			}
			if !want {
				return
			}
			var name types.String
			resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("name"), &name)...)
			if name.ValueString() != "SitePresenter" {
				t.Errorf("name = %q, want SitePresenter", name.ValueString())
			}
		})
	}
}

// as asserts that v is a T.
func as[T any](t *testing.T, v any) T {
	t.Helper()
	out, ok := v.(T)
	if !ok {
		t.Fatalf("expected a %T, got %T", out, v)
	}
	return out
}
