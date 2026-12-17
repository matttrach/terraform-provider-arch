<!-- markdownlint-disable-file MD041 -->

```Go
// Copyright matttrach 2026

package arch_boilerplate

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	"github.com/matttrach/terraform-provider-arch/internal/provider/fragment"
	"github.com/matttrach/terraform-provider-arch/internal/provider/provider_data"
	"github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
)

// The "var _" is a special Go construct that results in an unusable variable.
// The purpose of these lines is to make sure our BoilerplateResource correctly implements the "resource.Resource" interface.
// These will fail at compilation time if the implementation is not satisfied.
var (
	_ resource.Resource              = &BoilerplateResource{}
	_ resource.ResourceWithConfigure = &BoilerplateResource{}
)

// boilerplateDir is the layer of the target repository the generated code belongs to.
// Change it to "domain", "application", "adapters" or "cmd".
const boilerplateDir = "boilerplate"

func NewBoilerplateResource() resource.Resource {
	return &BoilerplateResource{}
}

// BoilerplateResource owns fragments of files in the target repository.
// targetPath and language come from the provider's Configure payload.
// The clients are nil in production (defaultClients falls back to the OS clients);
// unit tests inject the memory clients instead.
type BoilerplateResource struct {
	targetPath      string
	language        string
	codeClient      code_client.CodeClient
	workspaceClient workspace_client.WorkspaceClient
}

// BoilerplateResourceModel describes the resource data model.
// Every fragment-owning resource has the computed id and fragments attributes.
type BoilerplateResourceModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Domain    types.String `tfsdk:"domain"`
	Fragments types.List   `tfsdk:"fragments"`
}

func (r *BoilerplateResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_boilerplate" // arch_boilerplate
}

func (r *BoilerplateResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Arch Boilerplate resource. \n" +
			"This resource serves as a starting place to build a new resource that generates code. " +
			"Copy this file into a new package in internal/provider (for example arch_port), " +
			"copy the boilerplate test file as well, add the code client method, " +
			"rename everything (search and replace 'Boilerplate'), " +
			"and you have a working, testable stub, ready for logic.",

		Attributes: map[string]schema.Attribute{
			"id": fragment.IDAttribute(),
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the generated symbol.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					// The name is the fragment's identity, so changing it replaces the resource.
					stringplanmodifier.RequiresReplace(),
				},
			},
			"domain": schema.StringAttribute{
				MarkdownDescription: "The domain the generated symbol belongs to.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"fragments": fragment.ListAttribute(),
		},
	}
}

func (r *BoilerplateResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	// Prevent panic if the provider has not been configured.
	// This only configures the provider, so anything here must be available in the provider_data package to configure.
	// If you want to configure a client, do that in the Create/Read/Update/Delete functions.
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

// We should:
// - generate reality and state to match plan in the Create function
// - update state to match reality in the Read function
// - update reality and state to match plan in the Update function (don't compare old state, just override)
// - destroy reality in the Delete function (state is handled automatically)
// Every change to reality goes through a staging workspace: Open, edit, Verify, Commit.
// Nothing reaches the target unless its own test suite passes in staging.

func (r *BoilerplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.defaultClients()

	var data BoilerplateResourceModel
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

// Read runs at refresh time which happens before all other functions and every time another function would be called.
// It re-locates the fragments in the target (no staging, no side-effects in reality).
// If any fragment is gone, the resource is removed from state so Terraform recreates it.
func (r *BoilerplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	r.defaultClients()

	var data BoilerplateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}

	refs := r.refs(r.boilerplateIR(data))
	fragments, found, diags := fragment.Locate(ctx, r.codeClient, r.targetPath, refs)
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

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update blindly upserts the plan, the code client's Write methods are idempotent.
func (r *BoilerplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.defaultClients()

	var data BoilerplateResourceModel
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

// Delete removes the fragments in a staging copy, verifies it, and mirrors it back.
// Files left empty are deleted by the code client.
// There is no need to update state in the delete function, the framework will handle that for you.
func (r *BoilerplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.defaultClients()

	var data BoilerplateResourceModel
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

	if err := fragment.Remove(r.codeClient, staging, r.refs(r.boilerplateIR(data))); err != nil {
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
func (r *BoilerplateResource) defaultClients() {
	if r.codeClient == nil {
		r.codeClient = &code_client.OsCodeClient{}
	}
	if r.workspaceClient == nil {
		r.workspaceClient = &workspace_client.OsWorkspaceClient{}
	}
}

// generate upserts the code into a staging copy of the target, verifies the
// staging copy, records the fragments, and commits it back.
func (r *BoilerplateResource) generate(ctx context.Context, data *BoilerplateResourceModel, diags *diag.Diagnostics) {
	boilerplateIR := r.boilerplateIR(*data)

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

	file := filepath.Join(staging, r.boilerplatePath(boilerplateIR))
	if err := r.codeClient.WriteBoilerplate(file, r.language, boilerplateIR); err != nil {
		diags.AddError("Code Generation Error", err.Error())
		return
	}

	if err := r.workspaceClient.Verify(staging, r.language); err != nil {
		diags.AddError("TDD Verification Failed", err.Error())
		return
	}

	// Locate in staging after Verify and before Commit, so state matches what is committed.
	refs := r.refs(boilerplateIR)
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
}

// boilerplateIR translates the model into the language-neutral IR the code client works on.
func (r *BoilerplateResource) boilerplateIR(data BoilerplateResourceModel) ir.Boilerplate {
	return ir.Boilerplate{
		Name:   data.Name.ValueString(),
		Domain: data.Domain.ValueString(),
	}
}

// refs are the fragments the resource owns; the first is the primary one named by `id`.
// Derive them from the resource's attributes, never from the stored fragments.
func (r *BoilerplateResource) refs(b ir.Boilerplate) []fragment.Ref {
	return []fragment.Ref{{Path: r.boilerplatePath(b), Symbol: b.Name}}
}

// boilerplatePath is the generated file, relative to the target root.
func (r *BoilerplateResource) boilerplatePath(b ir.Boilerplate) string {
	ext := "go"
	if r.language == "typescript" {
		ext = "ts"
	}
	return filepath.Join(boilerplateDir, b.Domain, fmt.Sprintf("%s.%s", b.Name, ext))
}
```
