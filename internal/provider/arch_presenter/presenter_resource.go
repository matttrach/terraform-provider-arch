// Copyright matttrach 2026

package arch_presenter

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	"github.com/matttrach/terraform-provider-arch/internal/provider/fragment"
	"github.com/matttrach/terraform-provider-arch/internal/provider/names"
	"github.com/matttrach/terraform-provider-arch/internal/provider/provider_data"
	"github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

var (
	_ resource.Resource                   = &presenterResource{}
	_ resource.ResourceWithConfigure      = &presenterResource{}
	_ resource.ResourceWithModifyPlan     = &presenterResource{}
	_ resource.ResourceWithImportState    = &presenterResource{}
	_ resource.ResourceWithUpgradeState   = &presenterResource{}
	_ resource.ResourceWithValidateConfig = &presenterResource{}
)

func NewPresenterResource() resource.Resource {
	return &presenterResource{}
}

type presenterResource struct {
	targetPath      string
	language        string
	codeClient      code_client.CodeClient
	workspaceClient workspace_client.WorkspaceClient
}

type presenterResourceModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	UseCase   types.String `tfsdk:"use_case"`
	Output    types.String `tfsdk:"output"`
	Entity    types.Object `tfsdk:"entity"`
	SortBy    types.String `tfsdk:"sort_by"`
	Source    types.Object `tfsdk:"source"`
	Views     types.List   `tfsdk:"views"`
	Fragments types.List   `tfsdk:"fragments"`
	Drift     types.List   `tfsdk:"drift"`
}

type entityModel struct {
	Name   types.String `tfsdk:"name"`
	Domain types.String `tfsdk:"domain"`
	Fields types.List   `tfsdk:"fields"`
	ID     types.String `tfsdk:"id"`
}

type fieldModel struct {
	Name     types.String `tfsdk:"name"`
	Type     types.String `tfsdk:"type"`
	Optional types.Bool   `tfsdk:"optional"`
}

type sourceModel struct {
	JSONFile   types.String `tfsdk:"json_file"`
	SiteURLEnv types.String `tfsdk:"site_url_env"`
	SiteURL    types.String `tfsdk:"site_url"`
}

type viewModel struct {
	Name    types.String `tfsdk:"name"`
	Kind    types.String `tfsdk:"kind"`
	GroupBy types.String `tfsdk:"group_by"`
	SortBy  types.String `tfsdk:"sort_by"`
	Params  types.Map    `tfsdk:"params"`
	Fields  types.Map    `tfsdk:"fields"`
	Items   types.Map    `tfsdk:"items"`
	JSONLD  types.Object `tfsdk:"json_ld"`
	Sources types.List   `tfsdk:"sources"`
}

type jsonLDModel struct {
	Kind   types.String `tfsdk:"kind"`
	Fields types.Map    `tfsdk:"fields"`
}

type sitemapSourceModel struct {
	View  types.String `tfsdk:"view"`
	Loc   types.String `tfsdk:"loc"`
	Image types.String `tfsdk:"image"`
}

func (r *presenterResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_presenter"
}

// celMap is a map of view model fields, by snake_case name, to the CEL expressions computing them.
func celMap(description string) schema.MapAttribute {
	return schema.MapAttribute{ElementType: types.StringType, MarkdownDescription: description, Optional: true}
}

func (r *presenterResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: fragment.SchemaVersion,
		MarkdownDescription: "Generates a presenter in `presenters/` (TypeScript only): a class that takes a use case's " +
			"output, a list of records, decodes each into an entity and returns the view models a site's pages " +
			"print, declared as CEL over the entity. A generated spec, `presenters/<Name>.spec.ts`, checks every " +
			"view against what the CEL returns for a fixture of records. List views with `params` return Astro's " +
			"`getStaticPaths` shape, `{ params, props }`; the `sitemap_xml` and `robots_txt` kinds return a " +
			"`Response` an endpoint can export as is. Decoding calls the entity's generated `fromRecord`, so it " +
			"throws for a record missing a required value, with a value that doesn't parse as its field's type, " +
			"or breaking one of the entity's constraints, naming the record and every such value, so a site's " +
			"build fails instead of printing empty values.",
		Attributes: map[string]schema.Attribute{
			"id": fragment.IDAttribute(),
			"name": schema.StringAttribute{
				Validators:          []schemavalidator.String{names.ExportedIdentifier()},
				MarkdownDescription: "The name of the presenter class, in PascalCase, such as `SitePresenter`.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"use_case": schema.StringAttribute{
				MarkdownDescription: "The use case whose output the presenter takes, such as `ListPhotos`. It must be in " +
					"the same target: the spec checks that `<UseCase>Output` fits the presenter's constructor.",
				Required: true,
			},
			"output": schema.StringAttribute{
				MarkdownDescription: "The snake_case name of the use case output holding the records, a " +
					"`list(map(string))`, such as `photos`.",
				Required: true,
			},
			"entity": schema.SingleNestedAttribute{
				MarkdownDescription: "The entity each record is decoded into. Pass the `arch_entity`'s attributes, so the " +
					"presenter is created after it: `{ name = arch_entity.photo.name, domain = arch_entity.photo.domain, " +
					"fields = arch_entity.photo.fields }`. Expressions read its id and its `string`, `int`, `double`, " +
					"`bool` and `list(string)` fields as `<entity>.<field>`, such as `photo.title`, where `<entity>` is " +
					"the entity's name in lower camelCase.",
				Required: true,
				Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{
						MarkdownDescription: "The name of the entity.",
						Required:            true,
					},
					"domain": schema.StringAttribute{
						MarkdownDescription: "The domain of the entity.",
						Required:            true,
					},
					"fields": schema.ListNestedAttribute{
						MarkdownDescription: "The fields of the entity, as in `arch_entity`.",
						Optional:            true,
						NestedObject: schema.NestedAttributeObject{
							Attributes: map[string]schema.Attribute{
								"name":     schema.StringAttribute{MarkdownDescription: "The field name.", Required: true},
								"type":     schema.StringAttribute{MarkdownDescription: "The field type.", Required: true},
								"optional": schema.BoolAttribute{MarkdownDescription: "Whether the field may be unset.", Optional: true},
							},
						},
					},
					"id": schema.StringAttribute{
						MarkdownDescription: "The record key holding the entity's id. Defaults to `id`.",
						Optional:            true,
					},
				},
			},
			"sort_by": schema.StringAttribute{
				MarkdownDescription: "A CEL expression over the entity that orders the records before any view reads " +
					"them, such as `photo.title`. Strings compare by UTF-16 code units, numbers numerically, `false` " +
					"before `true`; equal records keep their order. Unset keeps the use case's order.",
				Optional: true,
			},
			"source": schema.SingleNestedAttribute{
				MarkdownDescription: "Where a site reads the output at build time. With a source, the presenter gets a " +
					"static `fromSource()` that reads the output from `json_file` once, and the file exports " +
					"`<name>`, the presenter's name in lower camelCase, with one function per view, so a page can " +
					"`export const getStaticPaths = sitePresenter.photoPages;`.",
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"json_file": schema.StringAttribute{
						MarkdownDescription: "The JSON file holding the use case's output, relative to where the site " +
							"builds, such as `photos.json`.",
						Required: true,
					},
					"site_url_env": schema.StringAttribute{
						MarkdownDescription: "The environment variable holding the site's URL, such as `SITE_URL`.",
						Required:            true,
					},
					"site_url": schema.StringAttribute{
						MarkdownDescription: "The site's URL when the environment variable is not set, such as " +
							"`http://localhost:4321`.",
						Required: true,
					},
				},
			},
			"views": schema.ListNestedAttribute{
				MarkdownDescription: "The views of the presenter, in order; each becomes a method named after it in lower " +
					"camelCase. Expressions are CEL over `site` (the site's URL without a trailing slash) and, in list " +
					"views, the entity; they return a `string`, `int`, `double` or `bool`, and may call " +
					"`<list>.join(<separator>)` and `size(<list>)` on `list(string)` fields.",
				Required: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							MarkdownDescription: "The snake_case name of the view, such as `photo_pages`.",
							Required:            true,
						},
						"kind": schema.StringAttribute{
							MarkdownDescription: "The kind of view: `list` (the default) returns one row per record, or per " +
								"group with `group_by`; `object` returns one object of `fields` over `site`; `sitemap_xml` " +
								"returns the sitemap of the pages of earlier views, listed in `sources`; `robots_txt` returns " +
								"a robots.txt that allows every page and points to `fields.sitemap`.",
							Optional: true,
						},
						"group_by": schema.StringAttribute{
							MarkdownDescription: "A CEL expression grouping the records of a list view: a row per distinct " +
								"value, in order of first appearance, whose fields read the group's first record and whose " +
								"`items` hold one item per record of the group.",
							Optional: true,
						},
						"sort_by": schema.StringAttribute{
							MarkdownDescription: "A CEL expression ordering the rows of a list view, over its record or its " +
								"group's first record.",
							Optional: true,
						},
						"params": celMap("The route parameters of a list view's pages, such as `{ photo = \"photo.id\" }`. " +
							"With params, each row is `{ params, props }`, the shape of Astro's `getStaticPaths`; the " +
							"parameters must be strings."),
						"fields": celMap("The fields of each row (the props, with `params`), by snake_case name; TypeScript " +
							"gets them in lower camelCase. A `robots_txt` view takes only `sitemap`."),
						"items": celMap("The fields of each item of a grouped list view, one item per record of the group."),
						"json_ld": schema.SingleNestedAttribute{
							MarkdownDescription: "The structured data of each row of a list view, a `jsonLd` string ready " +
								"to print in a `<script type=\"application/ld+json\">`.",
							Optional: true,
							Attributes: map[string]schema.Attribute{
								"kind": schema.StringAttribute{
									MarkdownDescription: "The kind of structured data: `schema_org_image_object`.",
									Required:            true,
								},
								"fields": schema.MapAttribute{
									ElementType: types.StringType,
									MarkdownDescription: "The properties of the structured data, by snake_case name, such as " +
										"`content_url`. Empty values are left out.",
									Required: true,
								},
							},
						},
						"sources": schema.ListNestedAttribute{
							MarkdownDescription: "The pages a `sitemap_xml` view lists, in order: the rows of earlier views.",
							Optional:            true,
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"view": schema.StringAttribute{MarkdownDescription: "An earlier view.", Required: true},
									"loc": schema.StringAttribute{
										MarkdownDescription: "The field of the view holding each page's URL.",
										Required:            true,
									},
									"image": schema.StringAttribute{
										MarkdownDescription: "The field of the view holding each page's image URL, if any.",
										Optional:            true,
									},
								},
							},
						},
					},
				},
			},
			"fragments": fragment.ListAttribute(),
			"drift":     fragment.DriftAttribute(),
		},
	}
}

func (r *presenterResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	pd, ok := req.ProviderData.(*provider_data.ProviderData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", provider_data.UnexpectedConfigureTypeDetail(req.ProviderData))
		return
	}
	r.targetPath = pd.TargetPath
	r.language = pd.Language
}

// languageError explains that presenters need a TypeScript target.
func languageError(language string) string {
	return fmt.Sprintf("presenters are TypeScript only, and the provider's language is %q. Set language = \"typescript\" in the provider block.", language)
}

// ValidateConfig compiles the presenter at plan time, once its configuration is known.
func (r *presenterResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var data presenterResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg, known, diags := presenterConfig(ctx, data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || !known {
		return
	}
	if _, err := validator.CompilePresenter(cfg); err != nil {
		resp.Diagnostics.AddError("Invalid Presenter", err.Error())
	}
}

func (r *presenterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.defaultClients()

	var data presenterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.generate(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read re-locates the presenter in the target (no staging). If it is gone, the resource is
// removed from state so Terraform recreates it.
func (r *presenterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	r.defaultClients()

	var data presenterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}

	refs := refs(data.Name.ValueString(), hasSource(data))
	fragments, drift, found, diags := fragment.Refresh(ctx, r.codeClient, r.targetPath, refs, data.Fragments)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	data.ID = types.StringValue(refs[0].ID())
	data.Fragments = fragments
	data.Drift = drift

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update regenerates the presenter, for example after a view changes.
func (r *presenterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.defaultClients()

	var data presenterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.generate(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete removes the presenter's fragments in a staging copy, verifies it, and mirrors it back.
// Files left empty are deleted by the code client.
func (r *presenterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.defaultClients()

	var data presenterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}

	staging, release, err := r.workspaceClient.Open(r.targetPath)
	if err != nil {
		resp.Diagnostics.AddError("Staging Error", err.Error())
		return
	}
	defer release()
	defer func() { _ = r.workspaceClient.Cleanup(staging) }()

	// Every symbol the presenter may own is removed, whatever its source.
	if err := fragment.Remove(r.codeClient, staging, refs(data.Name.ValueString(), true)); err != nil {
		resp.Diagnostics.AddError("Code Removal Error", err.Error())
		return
	}

	if err := r.workspaceClient.Verify(staging, r.language); err != nil {
		resp.Diagnostics.AddError("TDD Verification Failed", err.Error())
		return
	}

	if err := r.workspaceClient.Commit(staging, r.targetPath); err != nil {
		resp.Diagnostics.AddError("Staging Commit Error", err.Error())
		return
	}
}

// defaultClients lazily falls back to the OS clients; unit tests inject memory clients instead.
func (r *presenterResource) defaultClients() {
	if r.codeClient == nil {
		r.codeClient = &code_client.OsCodeClient{}
	}
	if r.workspaceClient == nil {
		r.workspaceClient = &workspace_client.OsWorkspaceClient{}
	}
}

// generate compiles the presenter, upserts it and its spec into a staging copy of the target,
// verifies the staging copy, records the fragments, and commits it back.
func (r *presenterResource) generate(ctx context.Context, data *presenterResourceModel, diags *diag.Diagnostics) {
	if r.targetPath == "" {
		diags.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}
	if r.language != "typescript" {
		diags.AddError("Unsupported Language", languageError(r.language))
		return
	}
	cfg, known, d := presenterConfig(ctx, *data)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	if !known {
		diags.AddError("Unknown Presenter Configuration", "The presenter's configuration is still unknown at apply time. "+
			"This is a bug in the arch provider; please report it at https://github.com/matttrach/terraform-provider-arch/issues.")
		return
	}
	presenter, err := validator.CompilePresenter(cfg)
	if err != nil {
		diags.AddError("Invalid Presenter", err.Error())
		return
	}

	staging, release, err := r.workspaceClient.Open(r.targetPath)
	if err != nil {
		diags.AddError("Staging Error", err.Error())
		return
	}
	defer release()
	defer func() { _ = r.workspaceClient.Cleanup(staging) }()

	if err := r.codeClient.WritePresenter(filepath.Join(staging, presenterPath(presenter.Name)), r.language, presenter); err != nil {
		diags.AddError("Code Generation Error", err.Error())
		return
	}
	if err := r.codeClient.WritePresenterTest(filepath.Join(staging, specPath(presenter.Name)), r.language, presenter); err != nil {
		diags.AddError("Code Generation Error", err.Error())
		return
	}

	if err := r.workspaceClient.Verify(staging, r.language); err != nil {
		diags.AddError("TDD Verification Failed", err.Error())
		return
	}

	refs := refs(presenter.Name, presenter.Source != nil)
	fragments, found, d := fragment.Locate(ctx, r.codeClient, staging, refs)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	if !found {
		diags.AddError("Code Generation Error", fmt.Sprintf("generated fragment %s not found", refs[0].ID()))
		return
	}

	if err := r.workspaceClient.Commit(staging, r.targetPath); err != nil {
		diags.AddError("Staging Commit Error", err.Error())
		return
	}

	data.ID = types.StringValue(refs[0].ID())
	data.Fragments = fragments
	data.Drift = fragment.NoDrift()
}

// hasSource reports whether the presenter reads its output from a source.
func hasSource(data presenterResourceModel) bool {
	return !data.Source.IsNull() && !data.Source.IsUnknown()
}

// refs are the fragments the presenter owns: its class, which is the primary one named by `id`,
// its const object when it has a source, and its spec.
func refs(name string, sourced bool) []fragment.Ref {
	refs := []fragment.Ref{{Path: presenterPath(name), Symbol: name}}
	if sourced {
		refs = append(refs, fragment.Ref{Path: presenterPath(name), Symbol: ir.PresenterConstName(name)})
	}
	return append(refs, fragment.Ref{Path: specPath(name), Symbol: name})
}

// presenterPath is the presenter's file, relative to the target root.
func presenterPath(name string) string {
	return filepath.Join("presenters", name+".ts")
}

// specPath is the presenter's spec, relative to the target root.
func specPath(name string) string {
	return filepath.Join("presenters", name+".spec.ts")
}

// presenterConfig converts the configuration to the validator's. known is false while any of it is
// unknown.
func presenterConfig(ctx context.Context, data presenterResourceModel) (cfg validator.PresenterConfig, known bool, diags diag.Diagnostics) {
	for _, v := range []attr.Value{data.Name, data.UseCase, data.Output, data.Entity, data.SortBy, data.Source, data.Views} {
		if !fullyKnown(ctx, v) {
			return cfg, false, nil
		}
	}
	cfg = validator.PresenterConfig{
		Name:    data.Name.ValueString(),
		UseCase: data.UseCase.ValueString(),
		Output:  data.Output.ValueString(),
		SortBy:  data.SortBy.ValueString(),
	}

	var entity entityModel
	diags.Append(data.Entity.As(ctx, &entity, objectOptions)...)
	var fields []fieldModel
	if !entity.Fields.IsNull() {
		diags.Append(entity.Fields.ElementsAs(ctx, &fields, false)...)
	}
	if diags.HasError() {
		return cfg, false, diags
	}
	cfg.Entity = ir.Entity{Name: entity.Name.ValueString(), Domain: entity.Domain.ValueString()}
	cfg.IDKey = entity.ID.ValueString()
	for i, f := range fields {
		ft, err := ir.ParseFieldType(f.Type.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("entity").AtName("fields").AtListIndex(i).AtName("type"), "Invalid Field Type", err.Error())
			continue
		}
		cfg.Entity.Fields = append(cfg.Entity.Fields, ir.Field{Name: f.Name.ValueString(), Type: ft, Optional: f.Optional.ValueBool()})
	}

	if !data.Source.IsNull() {
		var source sourceModel
		diags.Append(data.Source.As(ctx, &source, objectOptions)...)
		cfg.Source = &ir.PresenterSource{
			JSONFile:   source.JSONFile.ValueString(),
			SiteURLEnv: source.SiteURLEnv.ValueString(),
			SiteURL:    source.SiteURL.ValueString(),
		}
	}

	var views []viewModel
	diags.Append(data.Views.ElementsAs(ctx, &views, false)...)
	if diags.HasError() {
		return cfg, false, diags
	}
	for _, v := range views {
		vc := validator.ViewConfig{
			Name:    v.Name.ValueString(),
			Kind:    v.Kind.ValueString(),
			GroupBy: v.GroupBy.ValueString(),
			SortBy:  v.SortBy.ValueString(),
			Params:  stringMap(v.Params),
			Fields:  stringMap(v.Fields),
			Items:   stringMap(v.Items),
		}
		if !v.JSONLD.IsNull() {
			var jl jsonLDModel
			diags.Append(v.JSONLD.As(ctx, &jl, objectOptions)...)
			vc.JSONLD = &validator.JSONLDConfig{Kind: jl.Kind.ValueString(), Fields: stringMap(jl.Fields)}
		}
		if !v.Sources.IsNull() {
			var sources []sitemapSourceModel
			diags.Append(v.Sources.ElementsAs(ctx, &sources, false)...)
			for _, s := range sources {
				vc.Sources = append(vc.Sources, ir.SitemapSource{View: s.View.ValueString(), Loc: s.Loc.ValueString(), Image: s.Image.ValueString()})
			}
		}
		cfg.Views = append(cfg.Views, vc)
	}
	if diags.HasError() {
		return cfg, false, diags
	}
	return cfg, true, diags
}

// objectOptions converts nested objects into their models.
var objectOptions = basetypes.ObjectAsOptions{}

// stringMap returns the elements of a known map of strings.
func stringMap(m types.Map) map[string]string {
	if m.IsNull() || m.IsUnknown() {
		return nil
	}
	out := make(map[string]string, len(m.Elements()))
	for k, v := range m.Elements() {
		if s, ok := v.(types.String); ok {
			out[k] = s.ValueString()
		}
	}
	return out
}

// fullyKnown reports whether v and everything inside it is known.
func fullyKnown(ctx context.Context, v attr.Value) bool {
	tv, err := v.ToTerraformValue(ctx)
	return err == nil && tv.IsFullyKnown()
}

// ModifyPlan plans the regeneration of fragments that Read found edited outside Terraform. It
// rejects a target that isn't TypeScript.
func (r *presenterResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	fragment.ModifyPlan(ctx, req, resp)
	if req.Plan.Raw.IsNull() {
		return
	}
	if r.language != "" && r.language != "typescript" {
		resp.Diagnostics.AddError("Unsupported Language", languageError(r.language))
	}
}

// ImportState imports a presenter by its `id`, `presenters/<Name>.ts#<Name>`. The remaining
// attributes come from the configuration on the first apply after the import.
func (r *presenterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	fragment.ImportState(ctx, req, resp, "presenters/<Name>.ts#<Name>", func(parts []string, symbol string) (map[string]string, string, bool) {
		return map[string]string{"name": symbol}, refs(symbol, false)[0].ID(), true
	})
}

// UpgradeState upgrades state written by earlier schema versions.
func (r *presenterResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return fragment.UpgradeState(ctx, r)
}
