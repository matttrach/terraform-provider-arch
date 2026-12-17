// Copyright matttrach 2026

package arch_port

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
	_ resource.Resource                   = &portResource{}
	_ resource.ResourceWithConfigure      = &portResource{}
	_ resource.ResourceWithModifyPlan     = &portResource{}
	_ resource.ResourceWithImportState    = &portResource{}
	_ resource.ResourceWithUpgradeState   = &portResource{}
	_ resource.ResourceWithValidateConfig = &portResource{}
)

func NewPortResource() resource.Resource {
	return &portResource{}
}

type portResource struct {
	targetPath      string
	language        string
	codeClient      code_client.CodeClient
	workspaceClient workspace_client.WorkspaceClient
}

type portResourceModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Domain    types.String `tfsdk:"domain"`
	Methods   types.List   `tfsdk:"methods"`
	Fragments types.List   `tfsdk:"fragments"`
	Drift     types.List   `tfsdk:"drift"`
}

func (r *portResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_port"
}

func (r *portResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: fragment.SchemaVersion,
		MarkdownDescription: "Generates a narrow, consumer-specific interface (ISP) in `domain/<domain>/<Name>.<go|ts>`, " +
			"beside an `Unimplemented<Name>` implementation whose methods all fail as not implemented. Adapters embed " +
			"(Go) or extend (TypeScript) it, so they keep compiling as the port's methods change. A port with methods " +
			"also gets an in-memory `Fake<Name>` test double in `domain/<domain>/<domain>test/`.",
		Attributes: map[string]schema.Attribute{
			"id": fragment.IDAttribute(),
			"name": schema.StringAttribute{
				Validators:          []schemavalidator.String{names.ExportedIdentifier()},
				MarkdownDescription: "The name of the port interface.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"domain": schema.StringAttribute{
				Validators:          []schemavalidator.String{names.PackageName()},
				MarkdownDescription: "The domain this port belongs to.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"methods":   methodsAttribute(),
			"fragments": fragment.ListAttribute(),
			"drift":     fragment.DriftAttribute(),
		},
	}
}

func (r *portResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *portResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.defaultClients()

	var data portResourceModel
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

// Read re-locates the port in the target (no staging). If it is gone, the
// resource is removed from state so Terraform recreates it.
func (r *portResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	r.defaultClients()

	var data portResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}

	refs := r.stateRefs(data)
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

func (r *portResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.defaultClients()

	var data portResourceModel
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

// Delete removes the port's fragments in a staging copy, verifies it, and
// mirrors it back. Files left empty are deleted by the code client.
func (r *portResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.defaultClients()

	var data portResourceModel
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

	if err := fragment.Remove(r.codeClient, staging, r.stateRefs(data)); err != nil {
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
func (r *portResource) defaultClients() {
	if r.codeClient == nil {
		r.codeClient = &code_client.OsCodeClient{}
	}
	if r.workspaceClient == nil {
		r.workspaceClient = &workspace_client.OsWorkspaceClient{}
	}
}

// generate upserts the port into a staging copy of the target, verifies the
// staging copy, records the fragments, and commits it back.
func (r *portResource) generate(ctx context.Context, data *portResourceModel, diags *diag.Diagnostics) {
	portIR := r.portIR(*data)
	methods, d := parseMethods(ctx, data.Methods)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	portIR.Methods = methods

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

	portFile := filepath.Join(staging, r.portPath(portIR))
	if err := r.codeClient.WritePort(portFile, r.language, portIR); err != nil {
		diags.AddError("Code Generation Error", err.Error())
		return
	}
	withFake := len(portIR.Methods) > 0
	if withFake {
		if err := r.codeClient.WritePortFake(filepath.Join(staging, r.fakePath(portIR)), r.language, portIR); err != nil {
			diags.AddError("Code Generation Error", err.Error())
			return
		}
	} else if err := fragment.Remove(r.codeClient, staging, []fragment.Ref{r.fakeRef(portIR)}); err != nil {
		// The port has no methods (left), so it has no fake.
		diags.AddError("Code Removal Error", err.Error())
		return
	}

	if err := r.workspaceClient.Verify(staging, r.language); err != nil {
		diags.AddError("TDD Verification Failed", err.Error())
		return
	}

	refs := r.refs(portIR, withFake)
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

func (r *portResource) portIR(data portResourceModel) ir.Port {
	return ir.Port{
		Name:   data.Name.ValueString(),
		Domain: data.Domain.ValueString(),
	}
}

// refs are the fragments the port owns; the first is the primary one named by `id`. Every port
// owns its Unimplemented<Name>; one with methods owns its fake too.
func (r *portResource) refs(port ir.Port, withFake bool) []fragment.Ref {
	refs := []fragment.Ref{
		{Path: r.portPath(port), Symbol: port.Name},
		{Path: r.portPath(port), Symbol: ir.UnimplementedName(port.Name)},
	}
	if withFake {
		refs = append(refs, r.fakeRef(port))
	}
	return refs
}

// stateRefs are the refs of the port recorded in data, which has a fake when it has methods.
func (r *portResource) stateRefs(data portResourceModel) []fragment.Ref {
	return r.refs(r.portIR(data), hasMethods(data.Methods))
}

func (r *portResource) fakeRef(port ir.Port) fragment.Ref {
	return fragment.Ref{Path: r.fakePath(port), Symbol: ir.FakeName(port.Name)}
}

// fakePath is the file of the port's fake, relative to the target root: the <domain>test package
// beside the domain, which only tests import.
func (r *portResource) fakePath(port ir.Port) string {
	ext := "go"
	if r.language == "typescript" {
		ext = "ts"
	}
	return filepath.Join("domain", port.Domain, port.Domain+"test", fmt.Sprintf("%s.%s", ir.FakeName(port.Name), ext))
}

// portPath is the port's file, relative to the target root. Ports sit beside the
// domain's entities, in the package that use cases import them from.
func (r *portResource) portPath(port ir.Port) string {
	ext := "go"
	if r.language == "typescript" {
		ext = "ts"
	}
	return filepath.Join("domain", port.Domain, fmt.Sprintf("%s.%s", port.Name, ext))
}

// ModifyPlan plans the regeneration of fragments that Read found edited outside Terraform.
func (r *portResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	fragment.ModifyPlan(ctx, req, resp)
}

// ImportState imports a port by its `id`, `domain/<domain>/<Name>.<go|ts>#<Name>`.
// The remaining attributes come from the configuration on the first apply after the import.
func (r *portResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	fragment.ImportState(ctx, req, resp, "domain/<domain>/<Name>.<go|ts>#<Name>", func(parts []string, symbol string) (map[string]string, string, bool) {
		if len(parts) != 3 || !names.IsPackageName(parts[1]) {
			return nil, "", false
		}
		return map[string]string{"name": symbol, "domain": parts[1]},
			r.refs(ir.Port{Name: symbol, Domain: parts[1]}, false)[0].ID(), true
	})
}

// UpgradeState upgrades state written by earlier schema versions.
func (r *portResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return fragment.UpgradeState(ctx, r)
}
