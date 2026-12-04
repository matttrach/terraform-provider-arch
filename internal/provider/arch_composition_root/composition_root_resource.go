// Copyright matttrach 2026

package arch_composition_root

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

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
	_ resource.Resource                 = &compositionRootResource{}
	_ resource.ResourceWithConfigure    = &compositionRootResource{}
	_ resource.ResourceWithModifyPlan   = &compositionRootResource{}
	_ resource.ResourceWithImportState  = &compositionRootResource{}
	_ resource.ResourceWithUpgradeState = &compositionRootResource{}
)

func NewCompositionRootResource() resource.Resource {
	return &compositionRootResource{}
}

type compositionRootResource struct {
	targetPath      string
	language        string
	codeClient      code_client.CodeClient
	workspaceClient workspace_client.WorkspaceClient
}

type useCaseWiringModel struct {
	Name     types.String `tfsdk:"name"`
	Bindings types.Map    `tfsdk:"bindings"`
}

type entryModel struct {
	Kind    types.String `tfsdk:"kind"`
	UseCase types.String `tfsdk:"use_case"`
}

type compositionRootResourceModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	UseCases  types.List   `tfsdk:"use_cases"`
	Entry     types.Object `tfsdk:"entry"`
	Fragments types.List   `tfsdk:"fragments"`
	Drift     types.List   `tfsdk:"drift"`
}

func (r *compositionRootResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_composition_root"
}

func (r *compositionRootResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: fragment.SchemaVersion,
		MarkdownDescription: "Generates the composition root that wires concrete adapters into use cases. " +
			"In Go it is `cmd/<name>/main.go`: a `<Name>` struct holding the wired use cases, a `New<Name>` " +
			"constructor that calls each use case's `New<UseCase>` constructor with its adapters, and `main`. " +
			"In TypeScript it is `app/<Name>.ts`: a `<Name>` interface and a `create<Name>` factory. " +
			"A missing or mistyped binding fails verification, because the generated code does not compile. " +
			"With an `entry` (TypeScript only), the file also runs one use case as a program.",
		Attributes: map[string]schema.Attribute{
			"id": fragment.IDAttribute(),
			"name": schema.StringAttribute{
				Validators:          []schemavalidator.String{names.ExportedIdentifier()},
				MarkdownDescription: "The name of the composition root, an exported identifier such as `RefundsAPI`.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"use_cases": schema.ListNestedAttribute{
				MarkdownDescription: "The use cases to wire, in the order they appear in the generated code.",
				Optional:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Validators:          []schemavalidator.String{names.ExportedIdentifier()},
							MarkdownDescription: "The name of the use case, usually `arch_use_case.<x>.name`.",
							Required:            true,
						},
						"bindings": schema.MapAttribute{
							MarkdownDescription: "The adapter injected into each of the use case's dependencies, " +
								"keyed by dependency name, usually `arch_adapter.<x>.name`.",
							ElementType: types.StringType,
							Optional:    true,
						},
					},
				},
			},
			"entry": schema.SingleNestedAttribute{
				MarkdownDescription: "Runs one of the wired use cases as a program (TypeScript only). It adds an exported `main` " +
					"to `app/<Name>.ts` and an `if (import.meta.main)` guard that calls it, so " +
					"`node --experimental-transform-types app/<Name>.ts` runs it. The use case needs a generated `execute`: " +
					"give it `steps` or a `result`.",
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"kind": schema.StringAttribute{
						MarkdownDescription: "How the use case is run. `cli` reads the input as JSON, with snake_case keys, " +
							"from the first argument or from stdin, and prints the output as JSON, with snake_case keys. It exits " +
							"with 0 on success; otherwise it prints `{\"kind\": …, \"message\": …}` to stderr and exits with 1. A " +
							"failure that is not the use case's error is of kind `internal`.",
						Required: true,
					},
					"use_case": schema.StringAttribute{
						Validators:          []schemavalidator.String{names.ExportedIdentifier()},
						MarkdownDescription: "The use case to run, one of `use_cases`.",
						Required:            true,
					},
				},
			},
			"fragments": fragment.ListAttribute(),
			"drift":     fragment.DriftAttribute(),
		},
	}
}

func (r *compositionRootResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	pd, ok := req.ProviderData.(*provider_data.ProviderData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", "Expected *provider_data.ProviderData")
		return
	}
	r.targetPath = pd.TargetPath
	r.language = pd.Language
}

func (r *compositionRootResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.defaultClients()

	var data compositionRootResourceModel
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

// Read re-locates the composition root in the target (no staging). If any of its
// symbols is gone, the resource is removed from state so Terraform recreates it.
func (r *compositionRootResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	r.defaultClients()

	var data compositionRootResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError("Configuration Error", "target_path is not set")
		return
	}

	refs := r.refs(data.Name.ValueString(), hasEntry(data))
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

// Update regenerates the composition root, for example after a use case or binding changes.
func (r *compositionRootResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.defaultClients()

	var data compositionRootResourceModel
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

// Delete removes the composition root's fragments in a staging copy, verifies it, and
// mirrors it back. Files left empty are deleted by the code client.
func (r *compositionRootResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.defaultClients()

	var data compositionRootResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError("Configuration Error", "target_path is not set")
		return
	}

	staging, release, err := r.workspaceClient.Open(r.targetPath)
	if err != nil {
		resp.Diagnostics.AddError("Staging Error", err.Error())
		return
	}
	defer release()
	defer func() { _ = r.workspaceClient.Cleanup(staging) }()

	if err := fragment.Remove(r.codeClient, staging, r.refs(data.Name.ValueString(), hasEntry(data))); err != nil {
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
func (r *compositionRootResource) defaultClients() {
	if r.codeClient == nil {
		r.codeClient = &code_client.OsCodeClient{}
	}
	if r.workspaceClient == nil {
		r.workspaceClient = &workspace_client.OsWorkspaceClient{}
	}
}

// generate validates the composition root, upserts it into a staging copy of the target,
// verifies the staging copy, records the fragments, and commits it back.
func (r *compositionRootResource) generate(ctx context.Context, data *compositionRootResourceModel, diags *diag.Diagnostics) {
	rootIR := compositionRootIR(ctx, *data, diags)
	if diags.HasError() {
		return
	}
	if err := validator.ValidateCompositionRoot(&rootIR); err != nil {
		diags.AddError("SOLID Validation Error", err.Error())
		return
	}
	if rootIR.Entry != nil && r.language != "typescript" {
		diags.AddAttributeError(path.Root("entry"), "Configuration Error",
			fmt.Sprintf("entry is only supported for TypeScript targets, and the provider's language is %q", r.language))
		return
	}

	if r.targetPath == "" {
		diags.AddError("Configuration Error", "target_path is not set")
		return
	}

	staging, release, err := r.workspaceClient.Open(r.targetPath)
	if err != nil {
		diags.AddError("Staging Error", err.Error())
		return
	}
	defer release()
	defer func() { _ = r.workspaceClient.Cleanup(staging) }()

	rootFile := filepath.Join(staging, r.rootPath(rootIR.Name))
	if err := r.codeClient.WriteCompositionRoot(rootFile, r.language, rootIR); err != nil {
		diags.AddError("Code Generation Error", err.Error())
		return
	}

	if err := r.workspaceClient.Verify(staging, r.language); err != nil {
		diags.AddError("TDD Verification Failed", err.Error())
		return
	}

	refs := r.refs(rootIR.Name, rootIR.Entry != nil)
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

// compositionRootIR converts the model, keeping the configured use case order.
func compositionRootIR(ctx context.Context, data compositionRootResourceModel, diags *diag.Diagnostics) ir.CompositionRoot {
	root := ir.CompositionRoot{Name: data.Name.ValueString()}
	if hasEntry(data) {
		var entry entryModel
		diags.Append(data.Entry.As(ctx, &entry, basetypes.ObjectAsOptions{})...)
		root.Entry = &ir.Entry{Kind: entry.Kind.ValueString(), UseCase: entry.UseCase.ValueString()}
	}
	if data.UseCases.IsNull() || data.UseCases.IsUnknown() {
		return root
	}
	var useCases []useCaseWiringModel
	diags.Append(data.UseCases.ElementsAs(ctx, &useCases, false)...)
	for _, uc := range useCases {
		wiring := ir.UseCaseWiring{Name: uc.Name.ValueString()}
		if !uc.Bindings.IsNull() && !uc.Bindings.IsUnknown() {
			diags.Append(uc.Bindings.ElementsAs(ctx, &wiring.Bindings, false)...)
		}
		root.UseCases = append(root.UseCases, wiring)
	}
	return root
}

// hasEntry reports whether the composition root runs a use case.
func hasEntry(data compositionRootResourceModel) bool {
	return !data.Entry.IsNull() && !data.Entry.IsUnknown()
}

// refs are the fragments the composition root owns; the first is the primary one named by `id`.
func (r *compositionRootResource) refs(name string, entry bool) []fragment.Ref {
	path := r.rootPath(name)
	var refs []fragment.Ref
	for _, symbol := range code_client.CompositionRootSymbols(r.language, name, entry) {
		refs = append(refs, fragment.Ref{Path: path, Symbol: symbol})
	}
	return refs
}

// rootPath is the composition root's file, relative to the target root: the main package
// cmd/<name>/main.go in Go, and app/<Name>.ts beside the other layers in TypeScript.
func (r *compositionRootResource) rootPath(name string) string {
	if r.language == "typescript" {
		return filepath.Join("app", name+".ts")
	}
	return filepath.Join("cmd", strings.ToLower(name), "main.go")
}

// ModifyPlan plans the regeneration of fragments that Read found edited outside Terraform.
func (r *compositionRootResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	fragment.ModifyPlan(ctx, req, resp)
}

// ImportState imports a composition root by its `id`, `cmd/<name>/main.go#<Name> (Go) or app/<Name>.ts#<Name> (TypeScript)`.
// The remaining attributes come from the configuration on the first apply after the import.
func (r *compositionRootResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	fragment.ImportState(ctx, req, resp, "cmd/<name>/main.go#<Name> (Go) or app/<Name>.ts#<Name> (TypeScript)", func(parts []string, symbol string) (map[string]string, string, bool) {
		return map[string]string{"name": symbol}, r.refs(symbol, false)[0].ID(), true
	})
}

// UpgradeState upgrades state written by earlier schema versions.
func (r *compositionRootResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return fragment.UpgradeState(ctx, r)
}
