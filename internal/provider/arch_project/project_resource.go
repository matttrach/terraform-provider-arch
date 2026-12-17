// Copyright matttrach 2026

package arch_project

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/catalog"
	"github.com/matttrach/terraform-provider-arch/internal/provider/project_client"
	"github.com/matttrach/terraform-provider-arch/internal/provider/provider_data"
	"github.com/matttrach/terraform-provider-arch/internal/scaffold"
)

var (
	_ resource.Resource                = &projectResource{}
	_ resource.ResourceWithConfigure   = &projectResource{}
	_ resource.ResourceWithModifyPlan  = &projectResource{}
	_ resource.ResourceWithImportState = &projectResource{}
)

func NewProjectResource() resource.Resource {
	return &projectResource{}
}

type projectResource struct {
	targetPath    string
	language      string
	projectClient project_client.ProjectClient
}

type projectResourceModel struct {
	ID         types.String `tfsdk:"id"`
	Module     types.String `tfsdk:"module"`
	Workspaces types.List   `tfsdk:"workspaces"`
	Install    types.Bool   `tfsdk:"install"`
	Files      types.List   `tfsdk:"files"`
	Versions   types.Map    `tfsdk:"versions"`
}

// fileType is an element of the computed `files` list.
var fileType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"path":   types.StringType,
	"sha256": types.StringType,
}}

func (r *projectResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (r *projectResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Scaffolds the provider's `target_path` as a new project in the provider's `language`, " +
			"so code can be generated into an empty directory: `go.mod` for Go; `package.json`, `tsconfig.json` and " +
			"a `node:test` harness for TypeScript. Existing files are never overwritten. The new project's own test " +
			"suite must pass before anything is written. Other `arch_*` resources generating into the target should " +
			"`depends_on` it. On destroy, only the files it wrote and that are unchanged are removed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The module path or package name.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"module": schema.StringAttribute{
				MarkdownDescription: "The Go module path, or the npm package name, of the project.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"workspaces": schema.ListAttribute{
				MarkdownDescription: "npm workspace paths or globs, relative to the project, such as `packages/*`. TypeScript only.",
				ElementType:         types.StringType,
				Optional:            true,
				PlanModifiers:       []planmodifier.List{listplanmodifier.RequiresReplace()},
			},
			"install": schema.BoolAttribute{
				MarkdownDescription: "Whether to run `npm install` for a TypeScript project, which needs network access. " +
					"Defaults to `true`. Ignored for Go.",
				Optional:      true,
				Computed:      true,
				Default:       booldefault.StaticBool(true),
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"files": schema.ListNestedAttribute{
				MarkdownDescription: "The files this resource wrote, with the SHA-256 of what it wrote. Files that already existed are not listed.",
				Computed:            true,
				PlanModifiers:       []planmodifier.List{listplanmodifier.UseStateForUnknown()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"path":   schema.StringAttribute{Computed: true, MarkdownDescription: "The path, relative to the target, with forward slashes."},
						"sha256": schema.StringAttribute{Computed: true, MarkdownDescription: "The hex SHA-256 of the content written."},
					},
				},
			},
			"versions": schema.MapAttribute{
				MarkdownDescription: "The pinned toolchain and dependency versions the project was scaffolded with, by name.",
				ElementType:         types.StringType,
				Computed:            true,
				PlanModifiers:       []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *projectResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan rejects, at plan time, a module or workspaces the provider's language can't scaffold.
func (r *projectResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.language == "" {
		return
	}
	var data projectResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || data.Module.IsUnknown() || data.Workspaces.IsUnknown() {
		return
	}
	spec, diags := r.spec(ctx, data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := scaffold.Validate(spec); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("module"), "Invalid Project", err.Error())
	}
}

func (r *projectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.defaultClients()

	var data projectResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}
	spec, diags := r.spec(ctx, data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	result, err := r.projectClient.Create(r.targetPath, spec, data.Install.ValueBool())
	if err != nil {
		resp.Diagnostics.AddError("Project Scaffolding Failed", err.Error())
		return
	}
	if len(result.Skipped) > 0 {
		resp.Diagnostics.AddWarning("Existing Project Files Kept",
			fmt.Sprintf("These files already existed in %s and were left alone: %s. They are not removed on destroy.",
				r.targetPath, strings.Join(result.Skipped, ", ")))
	}

	files, d := filesValue(result.Written)
	resp.Diagnostics.Append(d...)
	data.Files = files
	data.ID = data.Module
	data.Versions = r.versions(&resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read removes the resource from state when the project's manifest is gone, so Terraform
// scaffolds it again.
func (r *projectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	r.defaultClients()

	var data projectResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}
	ok, err := r.projectClient.Exists(r.targetPath, r.language)
	if err != nil {
		resp.Diagnostics.AddError("Project Read Error", err.Error())
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	// An imported project has none of the computed attributes yet.
	if data.Module.IsNull() {
		data.Module = data.ID
	}
	if data.Files.IsNull() || data.Files.IsUnknown() {
		data.Files, _ = filesValue(nil)
	}
	if data.Install.IsNull() || data.Install.IsUnknown() {
		data.Install = types.BoolValue(true)
	}
	if data.Versions.IsNull() || data.Versions.IsUnknown() {
		data.Versions = r.versions(&resp.Diagnostics)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update is never called with a change, because every argument forces replacement.
func (r *projectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data projectResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *projectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.defaultClients()

	var data projectResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}
	var files []project_client.WrittenFile
	if !data.Files.IsNull() && !data.Files.IsUnknown() {
		var elems []struct {
			Path   types.String `tfsdk:"path"`
			SHA256 types.String `tfsdk:"sha256"`
		}
		resp.Diagnostics.Append(data.Files.ElementsAs(ctx, &elems, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		for _, e := range elems {
			files = append(files, project_client.WrittenFile{Path: e.Path.ValueString(), SHA256: e.SHA256.ValueString()})
		}
	}
	kept, err := r.projectClient.Delete(r.targetPath, r.language, files, data.Install.ValueBool())
	if err != nil {
		resp.Diagnostics.AddError("Project Removal Error", err.Error())
		return
	}
	if len(kept) > 0 {
		resp.Diagnostics.AddWarning("Changed Project Files Kept",
			fmt.Sprintf("These files changed since they were scaffolded and were left in %s: %s.",
				r.targetPath, strings.Join(kept, ", ")))
	}
}

// ImportState imports an existing project by its module path or package name. Nothing it
// holds was written by Terraform, so nothing is removed on destroy except installed dependencies.
func (r *projectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if strings.TrimSpace(req.ID) == "" {
		resp.Diagnostics.AddError("Unexpected Import Identifier", "Expected the project's module path or package name.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("module"), req.ID)...)
}

// defaultClients lazily falls back to the OS client; unit tests inject a memory client instead.
func (r *projectResource) defaultClients() {
	if r.projectClient == nil {
		r.projectClient = &project_client.OsProjectClient{}
	}
}

func (r *projectResource) spec(ctx context.Context, data projectResourceModel) (scaffold.Spec, diag.Diagnostics) {
	spec := scaffold.Spec{Language: r.language, Module: data.Module.ValueString()}
	var diags diag.Diagnostics
	if !data.Workspaces.IsNull() && !data.Workspaces.IsUnknown() {
		diags.Append(data.Workspaces.ElementsAs(ctx, &spec.Workspaces, false)...)
	}
	return spec, diags
}

func (r *projectResource) versions(diags *diag.Diagnostics) types.Map {
	v, d := types.MapValueFrom(context.Background(), types.StringType, catalog.Versions(r.language))
	diags.Append(d...)
	return v
}

func filesValue(written []project_client.WrittenFile) (types.List, diag.Diagnostics) {
	elems := make([]attr.Value, 0, len(written))
	var diags diag.Diagnostics
	for _, f := range written {
		obj, d := types.ObjectValue(fileType.AttrTypes, map[string]attr.Value{
			"path":   types.StringValue(f.Path),
			"sha256": types.StringValue(f.SHA256),
		})
		diags.Append(d...)
		elems = append(elems, obj)
	}
	list, d := types.ListValue(fileType, elems)
	diags.Append(d...)
	return list, diags
}
