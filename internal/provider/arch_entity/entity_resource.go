// Copyright matttrach 2026

package arch_entity

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/hashicorp/terraform-plugin-framework/diag"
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
)

var (
	_ resource.Resource                   = &entityResource{}
	_ resource.ResourceWithConfigure      = &entityResource{}
	_ resource.ResourceWithModifyPlan     = &entityResource{}
	_ resource.ResourceWithImportState    = &entityResource{}
	_ resource.ResourceWithUpgradeState   = &entityResource{}
	_ resource.ResourceWithValidateConfig = &entityResource{}
)

func NewEntityResource() resource.Resource {
	return &entityResource{}
}

type entityResource struct {
	targetPath      string
	language        string
	codeClient      code_client.CodeClient
	workspaceClient workspace_client.WorkspaceClient
}

type entityResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Domain      types.String `tfsdk:"domain"`
	Kind        types.String `tfsdk:"kind"`
	Fields      types.List   `tfsdk:"fields"`
	Constraints types.List   `tfsdk:"constraints"`
	Fragments   types.List   `tfsdk:"fragments"`
	Drift       types.List   `tfsdk:"drift"`
}

func (r *entityResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_entity"
}

func (r *entityResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: fragment.SchemaVersion,
		MarkdownDescription: "Generates zero-dependency domain aggregates and validated Value Objects, each with a " +
			"decoder that turns a `map(string)` record into a checked value.",
		Attributes: map[string]schema.Attribute{
			"id": fragment.IDAttribute(),
			"name": schema.StringAttribute{
				Validators:          []schemavalidator.String{names.ExportedIdentifier()},
				MarkdownDescription: "The name of the entity.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"domain": schema.StringAttribute{
				Validators:          []schemavalidator.String{names.PackageName()},
				MarkdownDescription: "The domain this entity belongs to.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"kind":        kindAttribute(),
			"fields":      fieldsAttribute(),
			"constraints": constraintsAttribute(),
			"fragments":   fragment.ListAttribute(),
			"drift":       fragment.DriftAttribute(),
		},
	}
}

func (r *entityResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *entityResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.defaultClients()

	var data entityResourceModel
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

// Read re-locates the entity in the target (no staging). If it is gone, the
// resource is removed from state so Terraform recreates it.
func (r *entityResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	r.defaultClients()

	var data entityResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}

	refs := r.refs(r.entityIR(data), hasConstraints(data.Constraints))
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
	if data.Kind.IsNull() {
		// State written before 0.6.0, or imported, has no kind: it was an entity.
		data.Kind = types.StringValue(kindEntity)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *entityResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.defaultClients()

	var data entityResourceModel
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

// Delete removes the entity's fragments in a staging copy, verifies it, and
// mirrors it back. Files left empty are deleted by the code client.
func (r *entityResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.defaultClients()

	var data entityResourceModel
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

	if err := fragment.Remove(r.codeClient, staging, r.refs(r.entityIR(data), hasConstraints(data.Constraints))); err != nil {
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
func (r *entityResource) defaultClients() {
	if r.codeClient == nil {
		r.codeClient = &code_client.OsCodeClient{}
	}
	if r.workspaceClient == nil {
		r.workspaceClient = &workspace_client.OsWorkspaceClient{}
	}
}

// generate upserts the entity into a staging copy of the target, verifies the
// staging copy, records the fragments, and commits it back.
func (r *entityResource) generate(ctx context.Context, data *entityResourceModel, diags *diag.Diagnostics) {
	entityIR := r.entityIR(*data)
	fields, d := parseFields(ctx, entityIR.Name, data.Fields)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	entityIR.Fields = fields
	constraints, d := parseConstraints(ctx, entityIR, data.Constraints)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	entityIR.Constraints = constraints

	if r.targetPath == "" {
		diags.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}

	staging, release, err := r.workspaceClient.Open(r.targetPath)
	if err != nil {
		diags.AddError("Staging Error", err.Error())
		return
	}
	defer release()
	defer func() { _ = r.workspaceClient.Cleanup(staging) }()

	entityFile := filepath.Join(staging, r.entityPath(entityIR))
	if err := r.codeClient.WriteEntity(entityFile, r.language, entityIR); err != nil {
		diags.AddError("Code Generation Error", err.Error())
		return
	}

	if err := r.workspaceClient.Verify(staging, r.language); err != nil {
		diags.AddError("TDD Verification Failed", err.Error())
		return
	}

	refs := r.refs(entityIR, len(entityIR.Constraints) > 0)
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

// entityIR is the entity without its fields and constraints, which are parsed by generate; it is
// enough to name the entity's fragments, with hasConstraints.
func (r *entityResource) entityIR(data entityResourceModel) ir.Entity {
	return ir.Entity{
		Name:        data.Name.ValueString(),
		Domain:      data.Domain.ValueString(),
		ValueObject: isValueObject(data.Kind),
	}
}

// refs are the fragments the entity owns, its EntitySymbols; the first is the primary one named by `id`.
func (r *entityResource) refs(entity ir.Entity, constrained bool) []fragment.Ref {
	var refs []fragment.Ref
	for _, symbol := range code_client.EntitySymbols(r.language, entity.Name, constrained) {
		refs = append(refs, fragment.Ref{Path: r.entityPath(entity), Symbol: symbol})
	}
	return refs
}

// entityPath is the entity's file, relative to the target root.
func (r *entityResource) entityPath(entity ir.Entity) string {
	ext := "go"
	if r.language == "typescript" {
		ext = "ts"
	}
	return filepath.Join("domain", entity.Domain, fmt.Sprintf("%s.%s", entity.Name, ext))
}

// ModifyPlan plans the regeneration of fragments that Read found edited outside Terraform.
func (r *entityResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	fragment.ModifyPlan(ctx, req, resp)
}

// ImportState imports an entity by its `id`, `domain/<domain>/<Name>.<go|ts>#<Name>`.
// The remaining attributes come from the configuration on the first apply after the import.
func (r *entityResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	fragment.ImportState(ctx, req, resp, "domain/<domain>/<Name>.<go|ts>#<Name>", func(parts []string, symbol string) (map[string]string, string, bool) {
		if len(parts) != 3 || !names.IsPackageName(parts[1]) {
			return nil, "", false
		}
		return map[string]string{"name": symbol, "domain": parts[1]},
			r.refs(ir.Entity{Name: symbol, Domain: parts[1]}, false)[0].ID(), true
	})
}

// UpgradeState upgrades state written by earlier schema versions.
func (r *entityResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return fragment.UpgradeState(ctx, r)
}
