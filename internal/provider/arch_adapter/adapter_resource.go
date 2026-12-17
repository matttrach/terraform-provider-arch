// Copyright matttrach 2026

package arch_adapter

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	"github.com/matttrach/terraform-provider-arch/internal/provider/fragment"
	"github.com/matttrach/terraform-provider-arch/internal/provider/names"
	"github.com/matttrach/terraform-provider-arch/internal/provider/provider_data"
	"github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

var (
	_ resource.Resource                   = &adapterResource{}
	_ resource.ResourceWithConfigure      = &adapterResource{}
	_ resource.ResourceWithModifyPlan     = &adapterResource{}
	_ resource.ResourceWithImportState    = &adapterResource{}
	_ resource.ResourceWithUpgradeState   = &adapterResource{}
	_ resource.ResourceWithValidateConfig = &adapterResource{}
)

func NewAdapterResource() resource.Resource {
	return &adapterResource{}
}

type adapterResource struct {
	targetPath      string
	language        string
	codeClient      code_client.CodeClient
	workspaceClient workspace_client.WorkspaceClient
}

type adapterResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Domain       types.String `tfsdk:"domain"`
	Port         types.String `tfsdk:"port"`
	Module       types.String `tfsdk:"module"`
	Type         types.String `tfsdk:"type"`
	Kind         types.String `tfsdk:"kind"`
	Config       types.Map    `tfsdk:"config"`
	Environment  types.Map    `tfsdk:"environment"`
	Dependencies types.Map    `tfsdk:"dependencies"`
	Fragments    types.List   `tfsdk:"fragments"`
	Drift        types.List   `tfsdk:"drift"`
}

func (r *adapterResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_adapter"
}

func (r *adapterResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: fragment.SchemaVersion,
		MarkdownDescription: "Generates an adapter in `adapters/` that implements a port: a struct embedding the port's " +
			"`Unimplemented<Port>` with a compile-time interface assertion (Go), or a class that extends " +
			"`Unimplemented<Port>` (TypeScript). Methods the adapter doesn't define fail as not implemented, so the " +
			"adapter keeps compiling as the port's methods change.",
		Attributes: map[string]schema.Attribute{
			"id": fragment.IDAttribute(),
			"name": schema.StringAttribute{
				Validators:          []schemavalidator.String{names.ExportedIdentifier()},
				MarkdownDescription: "The name of the adapter.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"domain": schema.StringAttribute{
				Validators:          []schemavalidator.String{names.PackageName()},
				MarkdownDescription: "The domain the port belongs to.",
				Required:            true,
			},
			"port": schema.StringAttribute{
				Validators:          []schemavalidator.String{names.ExportedIdentifier()},
				MarkdownDescription: "The port this adapter implements.",
				Required:            true,
			},
			"module": schema.StringAttribute{
				MarkdownDescription: "The module that owns the port, when it lives in another repository: a Go import path " +
					"(the port is imported from `<module>/domain/<domain>`) or an npm package name (imported from " +
					"`<module>/domain/<domain>/<port>`). Defaults to the target itself. The target must resolve the " +
					"module on its own, e.g. with a `replace` directive or `go.work` (Go) or a workspace or `file:` " +
					"dependency (TypeScript); the provider never edits `go.mod` or `package.json`.",
				Optional: true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "The type of adapter (e.g., http, sql, grpc).",
				Required:            true,
			},
			"kind": schema.StringAttribute{
				MarkdownDescription: kindDescription(),
				Optional:            true,
			},
			"config": schema.MapAttribute{
				ElementType: types.StringType,
				MarkdownDescription: "The settings of the adapter's `kind`, checked at plan time. Settings that aren't " +
					"given take the kind's defaults. Requires `kind`.",
				Optional: true,
			},
			"environment": schema.MapAttribute{
				ElementType: types.StringType,
				MarkdownDescription: "The environment variables the adapter reads at run time, by the kind's key: its " +
					"name and the key in SCREAMING_SNAKE_CASE, such as `WEATHER_API_BASE_URL` for `WeatherApi` and " +
					"`base_url`. Set them where the application runs, e.g. in a Lambda function's environment. Null " +
					"without a `kind`.",
				Computed: true,
			},
			"dependencies": schema.MapAttribute{
				ElementType: types.StringType,
				MarkdownDescription: "The npm packages the adapter loads at run time, by name, with their exact versions. " +
					"The target doesn't declare them; pass them to `arch_composition_root`'s `dependencies` so the " +
					"bundle installs them next to the entry, e.g. `merge(arch_adapter.a.dependencies, ...)`. Empty " +
					"when the kind has none, and null without a `kind`.",
				Computed: true,
			},
			"fragments": fragment.ListAttribute(),
			"drift":     fragment.DriftAttribute(),
		},
	}
}

func (r *adapterResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *adapterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.defaultClients()

	var data adapterResourceModel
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

// Read re-locates the adapter in the target (no staging). If it is gone, the
// resource is removed from state so Terraform recreates it.
func (r *adapterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	r.defaultClients()

	var data adapterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}

	refs := r.refs(r.adapterIR(data))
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
	data.Environment = environment(data)
	data.Dependencies = dependencies(data)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update regenerates the adapter, for example after its port or type changes.
func (r *adapterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.defaultClients()

	var data adapterResourceModel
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

// Delete removes the adapter's fragments in a staging copy, verifies it, and
// mirrors it back. Files left empty are deleted by the code client.
func (r *adapterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.defaultClients()

	var data adapterResourceModel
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

	if err := fragment.Remove(r.codeClient, staging, r.refs(r.adapterIR(data))); err != nil {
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
func (r *adapterResource) defaultClients() {
	if r.codeClient == nil {
		r.codeClient = &code_client.OsCodeClient{}
	}
	if r.workspaceClient == nil {
		r.workspaceClient = &workspace_client.OsWorkspaceClient{}
	}
}

// generate upserts the adapter into a staging copy of the target, verifies the
// staging copy, records the fragments, and commits it back.
func (r *adapterResource) generate(ctx context.Context, data *adapterResourceModel, diags *diag.Diagnostics) {
	adapterIR := r.adapterIR(*data)

	if r.targetPath == "" {
		diags.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}
	if err := validator.ValidateModule(r.language, adapterIR.Module); err != nil {
		diags.AddError("Configuration Error", err.Error())
		return
	}
	if adapterIR.Kind != "" && r.language != "typescript" {
		diags.AddAttributeError(path.Root("kind"), "Configuration Error", kindLanguageError(r.language))
		return
	}

	staging, release, err := r.workspaceClient.Open(r.targetPath)
	if err != nil {
		diags.AddError("Staging Error", err.Error())
		return
	}
	defer release()
	defer func() { _ = r.workspaceClient.Cleanup(staging) }()

	adapterFile := filepath.Join(staging, r.adapterPath(adapterIR))
	if err := r.codeClient.WriteAdapter(adapterFile, r.language, adapterIR); err != nil {
		diags.AddError("Code Generation Error", err.Error())
		return
	}
	// An adapter with a kind has a spec; one without drops the spec a kind left behind.
	if adapterIR.Kind != "" {
		if err := r.codeClient.WriteAdapterTest(filepath.Join(staging, specPath(adapterIR)), r.language, adapterIR); err != nil {
			diags.AddError("Code Generation Error", err.Error())
			return
		}
	} else if r.language == "typescript" {
		if err := fragment.Remove(r.codeClient, staging, []fragment.Ref{{Path: specPath(adapterIR), Symbol: adapterIR.Name}}); err != nil {
			diags.AddError("Code Removal Error", err.Error())
			return
		}
	}

	if err := r.workspaceClient.Verify(staging, r.language); err != nil {
		diags.AddError("TDD Verification Failed", err.Error())
		return
	}

	refs := r.refs(adapterIR)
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
	data.Environment = environment(*data)
	data.Dependencies = dependencies(*data)
}

func (r *adapterResource) adapterIR(data adapterResourceModel) ir.Adapter {
	return ir.Adapter{
		Name:   data.Name.ValueString(),
		Port:   data.Port.ValueString(),
		Domain: data.Domain.ValueString(),
		Module: data.Module.ValueString(),
		Type:   data.Type.ValueString(),
		Kind:   data.Kind.ValueString(),
		Config: knownStrings(data.Config),
	}
}

// refs are the fragments the adapter owns; the first is the primary one named by `id`. An adapter
// with a kind also owns its spec.
func (r *adapterResource) refs(adapter ir.Adapter) []fragment.Ref {
	refs := []fragment.Ref{{Path: r.adapterPath(adapter), Symbol: adapter.Name}}
	if adapter.Kind != "" {
		refs = append(refs, fragment.Ref{Path: specPath(adapter), Symbol: adapter.Name})
	}
	return refs
}

// specPath is the spec of an adapter with a kind, relative to the target root. Kinds are
// TypeScript only.
func specPath(adapter ir.Adapter) string {
	return filepath.Join("adapters", adapter.Name+".spec.ts")
}

// adapterPath is the adapter's file, relative to the target root.
func (r *adapterResource) adapterPath(adapter ir.Adapter) string {
	ext := "go"
	if r.language == "typescript" {
		ext = "ts"
	}
	return filepath.Join("adapters", fmt.Sprintf("%s.%s", adapter.Name, ext))
}

// ModifyPlan plans the regeneration of fragments that Read found edited outside Terraform, and
// the adapter's environment and dependencies. It rejects a kind for a target that isn't TypeScript.
func (r *adapterResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	fragment.ModifyPlan(ctx, req, resp)
	if req.Plan.Raw.IsNull() {
		return
	}
	var data adapterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !data.Kind.IsNull() && !data.Kind.IsUnknown() && r.language != "" && r.language != "typescript" {
		resp.Diagnostics.AddAttributeError(path.Root("kind"), "Configuration Error", kindLanguageError(r.language))
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("environment"), environment(data))...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("dependencies"), dependencies(data))...)
}

// ImportState imports an adapter by its `id`, `adapters/<Name>.<go|ts>#<Name>`.
// The remaining attributes come from the configuration on the first apply after the import.
func (r *adapterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	fragment.ImportState(ctx, req, resp, "adapters/<Name>.<go|ts>#<Name>", func(parts []string, symbol string) (map[string]string, string, bool) {
		return map[string]string{"name": symbol}, r.refs(ir.Adapter{Name: symbol})[0].ID(), true
	})
}

// UpgradeState upgrades state written by earlier schema versions.
func (r *adapterResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return fragment.UpgradeState(ctx, r)
}
