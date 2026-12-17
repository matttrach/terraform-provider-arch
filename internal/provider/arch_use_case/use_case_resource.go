// Copyright matttrach 2026

package arch_use_case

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
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

var (
	_ resource.Resource                   = &useCaseResource{}
	_ resource.ResourceWithConfigure      = &useCaseResource{}
	_ resource.ResourceWithModifyPlan     = &useCaseResource{}
	_ resource.ResourceWithImportState    = &useCaseResource{}
	_ resource.ResourceWithUpgradeState   = &useCaseResource{}
	_ resource.ResourceWithValidateConfig = &useCaseResource{}
)

func NewUseCaseResource() resource.Resource {
	return &useCaseResource{}
}

type useCaseResource struct {
	targetPath      string
	language        string
	codeClient      code_client.CodeClient
	workspaceClient workspace_client.WorkspaceClient
}

type dependencyModel struct {
	Port   types.String `tfsdk:"port"`
	Method types.String `tfsdk:"method"`
	Key    types.String `tfsdk:"key"`
}

// scenarioModel mirrors the scenario objects of the arch_behavior_spec data source.
type scenarioModel struct {
	ID    types.String `tfsdk:"id"`
	Given types.Map    `tfsdk:"given"`
	When  types.Map    `tfsdk:"when"`
	Then  types.Map    `tfsdk:"then"`
}

type useCaseResourceModel struct {
	ID             types.String               `tfsdk:"id"`
	Name           types.String               `tfsdk:"name"`
	Domain         types.String               `tfsdk:"domain"`
	Module         types.String               `tfsdk:"module"`
	SpecLockID     types.String               `tfsdk:"spec_lock_id"`
	SecurityPolicy types.Object               `tfsdk:"security_policy"`
	Scenarios      types.List                 `tfsdk:"scenarios"`
	EdgeScenarios  types.List                 `tfsdk:"edge_scenarios"`
	EdgeLockID     types.String               `tfsdk:"edge_lock_id"`
	Contract       types.Object               `tfsdk:"contract"`
	Invariants     types.Map                  `tfsdk:"invariants"`
	Dependencies   map[string]dependencyModel `tfsdk:"dependencies"`
	Ports          types.Map                  `tfsdk:"ports"`
	Entities       types.Map                  `tfsdk:"entities"`
	Steps          types.List                 `tfsdk:"steps"`
	Result         types.Map                  `tfsdk:"result"`
	Fragments      types.List                 `tfsdk:"fragments"`
	Drift          types.List                 `tfsdk:"drift"`
}

func (r *useCaseResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_use_case"
}

func (r *useCaseResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: fragment.SchemaVersion,
		MarkdownDescription: "Generates a use case from a behavior spec and synthesizes a test with one case per scenario: the " +
			"core `scenarios`, then the `edge_scenarios`, which are bound to `spec_lock_id` by `edge_lock_id`. " +
			"In Go it also generates a `New<Name>` constructor that takes the dependencies, so the composition root can inject them. " +
			"When `contract` has inputs or `invariants` is set, it generates a `<Name>Input` type with one field per input, one " +
			"predicate method per invariant and a validate method, and, when there are scenarios too, a test that checks each " +
			"invariant against each scenario. With `steps` or `result`, it also generates an `Execute` (Go) or `execute` " +
			"(TypeScript) method that validates the input, runs the steps and returns the outputs.",
		Attributes: map[string]schema.Attribute{
			"id": fragment.IDAttribute(),
			"name": schema.StringAttribute{
				Validators:          []schemavalidator.String{names.ExportedIdentifier()},
				MarkdownDescription: "The name of the use case.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"domain": schema.StringAttribute{
				Validators:          []schemavalidator.String{names.PackageName()},
				MarkdownDescription: "The domain whose ports the use case depends on. In Go it is imported as `<module>/domain/<domain>`, where `<module>` is `module` if set, otherwise read from the target's `go.mod`.",
				Required:            true,
			},
			"module": schema.StringAttribute{
				MarkdownDescription: "The module that owns the domain's ports, when they live in another repository: a Go import " +
					"path (ports are imported from `<module>/domain/<domain>`) or an npm package name (imported from " +
					"`<module>/domain/<domain>/<port>`). Defaults to the target itself. The target must resolve the " +
					"module on its own, e.g. with a `replace` directive or `go.work` (Go) or a workspace or `file:` " +
					"dependency (TypeScript); the provider never edits `go.mod` or `package.json`.",
				Optional: true,
			},
			"spec_lock_id": schema.StringAttribute{
				MarkdownDescription: "The SHA-256 lock ID of the behavior specification. With `security_policy`, the use case checks it.",
				Required:            true,
			},
			"security_policy": securityPolicyAttribute(),
			"scenarios": schema.ListNestedAttribute{
				MarkdownDescription: "Core given/when/then scenarios passed from the behavior spec. No two may share an id or have the same `given` and `when`. " +
					"With `steps`, each scenario is a test that runs the generated `Execute` against the generated fakes of the dependencies, so " +
					"the apply fails when a scenario isn't met. `when` holds the input and its keys must be contract inputs. `given` says what " +
					"each call step's dependency returns, by step name: `present`, `absent` (for an optional result), `error`, a literal of the " +
					"result's type, or a JSON object of strings for a `map(string)` result (a present one is empty). `then` holds " +
					"`expect_success = \"true\"`; or `expect_error`, which is a failure kind, an invariant the input breaks (failing with " +
					"`invalid_input`), a check step whose record does not decode (failing with `invalid_input` and the decoder's message) or a " +
					"step given `error`; or the value of each string, int, double or bool output on success. A scenario whose input breaks an " +
					"invariant, or whose record fails a check step, must expect it. A check step after a fail step, or on a record built from " +
					"anything but string literals, inputs and a call step's result, isn't run at plan time.",
				Optional:     true,
				NestedObject: scenarioObject(),
			},
			"edge_scenarios": edgeScenariosAttribute(),
			"edge_lock_id":   edgeLockIDAttribute(),
			"contract":       contractAttribute(),
			"invariants":     invariantsAttribute(),
			"dependencies": schema.MapNestedAttribute{
				MarkdownDescription: "Port dependencies for this use case.",
				Optional:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"port": schema.StringAttribute{
							Validators: []schemavalidator.String{names.ExportedIdentifier()},
							Required:   true,
						},
						"method": schema.StringAttribute{
							Validators: []schemavalidator.String{names.ExportedIdentifier()},
							Required:   true,
						},
						"key": schema.StringAttribute{
							Optional: true,
						},
					},
				},
			},
			"ports":     portsAttribute(),
			"entities":  entitiesAttribute(),
			"steps":     stepsAttribute(),
			"result":    resultAttribute(),
			"fragments": fragment.ListAttribute(),
			"drift":     fragment.DriftAttribute(),
		},
	}
}

func (r *useCaseResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *useCaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.defaultClients()

	var data useCaseResourceModel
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

// Read re-locates every fragment in the target (no staging). If any is gone,
// the resource is removed from state so Terraform recreates it.
func (r *useCaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	r.defaultClients()

	var data useCaseResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.targetPath == "" {
		resp.Diagnostics.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}

	refs := r.refs(data.Name.ValueString(), ownedFromModel(ctx, &data))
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

func (r *useCaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.defaultClients()

	var data useCaseResourceModel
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

// Delete removes the use case's fragments in a staging copy, verifies it, and
// mirrors it back. Files left empty are deleted by the code client.
func (r *useCaseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.defaultClients()

	var data useCaseResourceModel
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

	// Remove every fragment the use case can own, even if the state doesn't record it; a missing fragment is skipped.
	if err := fragment.Remove(r.codeClient, staging, r.refs(data.Name.ValueString(), owned{test: true, input: true, inputTest: true, output: true, errorType: true})); err != nil {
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
func (r *useCaseResource) defaultClients() {
	if r.codeClient == nil {
		r.codeClient = &code_client.OsCodeClient{}
	}
	if r.workspaceClient == nil {
		r.workspaceClient = &workspace_client.OsWorkspaceClient{}
	}
}

// generate validates the use case, writes it (and its scenario tests) into a staging copy
// of the target, verifies the staging copy, and commits it back.
func (r *useCaseResource) generate(ctx context.Context, data *useCaseResourceModel, diags *diag.Diagnostics) {
	ucIR := &ir.UseCase{
		Name:         data.Name.ValueString(),
		Domain:       data.Domain.ValueString(),
		Module:       data.Module.ValueString(),
		SpecLockID:   data.SpecLockID.ValueString(),
		Dependencies: make(map[string]ir.Dependency),
	}

	for k, v := range data.Dependencies {
		ucIR.Dependencies[k] = ir.Dependency{
			Port:   v.Port.ValueString(),
			Method: v.Method.ValueString(),
			Key:    v.Key.ValueString(),
		}
	}

	if err := validator.ValidateUseCase(ucIR); err != nil {
		diags.AddError("SOLID Validation Error", err.Error())
		return
	}

	if r.targetPath == "" {
		diags.AddError(provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)
		return
	}
	if err := validator.ValidateModule(r.language, ucIR.Module); err != nil {
		diags.AddError("Configuration Error", err.Error())
		return
	}

	specConfigFromModel(data).check(ctx, diags)
	if diags.HasError() {
		return
	}

	scenarios := scenarioConfigFromModel(data).scenarios(ctx, diags)
	if diags.HasError() {
		return
	}
	ucIR.Inputs, ucIR.Invariants, ucIR.InvariantCases = compileInvariants(ctx, data.Contract, data.Invariants, scenarios, diags)
	if diags.HasError() {
		return
	}
	exec := compileExecute(ctx, executeConfigFromModel(ctx, data, diags), diags)
	if diags.HasError() {
		return
	}
	ucIR.Execute, ucIR.Outputs, ucIR.Steps, ucIR.Results = exec.execute, exec.outputs, exec.steps, exec.results
	ucIR.ScenarioCases = compileScenarioCases(ctx, data.Contract, exec, ucIR.Invariants, ucIR.InvariantCases, scenarios, diags)
	if diags.HasError() {
		return
	}
	staging, release, err := r.workspaceClient.Open(r.targetPath)
	if err != nil {
		diags.AddError("Staging Error", err.Error())
		return
	}
	defer release()
	defer func() { _ = r.workspaceClient.Cleanup(staging) }()

	ucFile, testFile := r.useCasePaths(ucIR.Name)
	if err := r.codeClient.WriteUseCase(filepath.Join(staging, ucFile), r.language, ucIR); err != nil {
		diags.AddError("Code Generation Error", err.Error())
		return
	}
	if len(scenarios.all) > 0 {
		if err := r.codeClient.WriteUseCaseTest(filepath.Join(staging, testFile), r.language, ucIR, scenarios.all); err != nil {
			diags.AddError("Test Generation Error", err.Error())
			return
		}
	} else {
		for _, symbol := range []string{r.testSymbol(ucIR.Name), code_client.InputTestSymbol(r.language, ucIR.Name)} {
			if err := r.codeClient.Remove(filepath.Join(staging, testFile), symbol); err != nil {
				diags.AddError("Test Generation Error", err.Error())
				return
			}
		}
	}

	if err := r.workspaceClient.Verify(staging, r.language); err != nil {
		diags.AddError("TDD Verification Failed", err.Error())
		return
	}

	refs := r.refs(ucIR.Name, owned{
		test:      len(scenarios.all) > 0,
		input:     code_client.HasInput(ucIR),
		inputTest: code_client.HasInputTest(ucIR),
		output:    code_client.HasOutput(ucIR),
		errorType: ucIR.Execute,
	})
	fragments, found, d := fragment.Locate(ctx, r.codeClient, staging, refs)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	if !found {
		diags.AddError("Code Generation Error", fmt.Sprintf("generated fragments of %s not found", refs[0].ID()))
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

// owned says which optional fragments a use case owns.
type owned struct {
	test      bool // the scenario test: the use case has core or edge scenarios
	input     bool // <Name>Input: the use case has inputs or invariants
	inputTest bool // the <Name>Input test: the use case has invariants and scenarios
	output    bool // <Name>Output: the use case generates Execute and has outputs
	errorType bool // <Name>Error: the use case generates Execute
}

// ownedFromModel derives the optional fragments a use case owns from its state.
func ownedFromModel(ctx context.Context, data *useCaseResourceModel) owned {
	withInvariants := !data.Invariants.IsNull() && !data.Invariants.IsUnknown() && len(data.Invariants.Elements()) > 0
	withScenarios := hasScenarios(data.Scenarios) || hasScenarios(data.EdgeScenarios)
	withExecute := executeConfig{steps: data.Steps, result: data.Result}.set()
	return owned{
		test:      withScenarios,
		input:     withInvariants || hasInputs(ctx, data.Contract),
		inputTest: withInvariants && withScenarios,
		output:    withExecute && hasOutputs(ctx, data.Contract),
		errorType: withExecute,
	}
}

// refs are the fragments the use case owns; the first is the primary one named by `id`.
// A Go use case also owns its New<Name> constructor. The optional fragments are owned as o says.
func (r *useCaseResource) refs(name string, o owned) []fragment.Ref {
	ucFile, testFile := r.useCasePaths(name)
	refs := []fragment.Ref{{Path: ucFile, Symbol: name}}
	if ctor := code_client.ConstructorSymbol(r.language, name); ctor != "" {
		refs = append(refs, fragment.Ref{Path: ucFile, Symbol: ctor})
	}
	if o.input {
		refs = append(refs, fragment.Ref{Path: ucFile, Symbol: code_client.InputSymbol(name)})
	}
	if o.output {
		refs = append(refs, fragment.Ref{Path: ucFile, Symbol: ir.OutputName(name)})
	}
	if o.errorType {
		refs = append(refs, fragment.Ref{Path: ucFile, Symbol: ir.ErrorName(name)})
	}
	if o.test {
		refs = append(refs, fragment.Ref{Path: testFile, Symbol: r.testSymbol(name)})
	}
	if o.inputTest {
		refs = append(refs, fragment.Ref{Path: testFile, Symbol: code_client.InputTestSymbol(r.language, name)})
	}
	return refs
}

// testSymbol is the single test (a Go test function, or a TypeScript describe block)
// that holds one case per scenario.
func (r *useCaseResource) testSymbol(name string) string {
	return code_client.TestSymbol(r.language, name)
}

func hasScenarios(list types.List) bool {
	return !list.IsNull() && !list.IsUnknown() && len(list.Elements()) > 0
}

// useCasePaths returns the use case file and its test file, relative to the target root.
func (r *useCaseResource) useCasePaths(name string) (string, string) {
	if r.language == "typescript" {
		return filepath.Join("application", fmt.Sprintf("%s.ts", name)),
			filepath.Join("application", fmt.Sprintf("%s.spec.ts", name))
	}
	return filepath.Join("application", fmt.Sprintf("%s.go", name)),
		filepath.Join("application", fmt.Sprintf("%s_test.go", name))
}

func scenariosFromModel(ctx context.Context, list types.List, diags *diag.Diagnostics) []ir.Scenario {
	var scenarios []ir.Scenario
	if list.IsNull() || list.IsUnknown() {
		return scenarios
	}
	var tfsdkScenarios []scenarioModel
	diags.Append(list.ElementsAs(ctx, &tfsdkScenarios, false)...)
	for _, s := range tfsdkScenarios {
		scenario := ir.Scenario{
			ID:    s.ID.ValueString(),
			Given: make(map[string]string),
			When:  make(map[string]string),
			Then:  make(map[string]string),
		}

		if !s.Given.IsNull() {
			diags.Append(s.Given.ElementsAs(ctx, &scenario.Given, false)...)
		}
		if !s.When.IsNull() {
			diags.Append(s.When.ElementsAs(ctx, &scenario.When, false)...)
		}
		if !s.Then.IsNull() {
			diags.Append(s.Then.ElementsAs(ctx, &scenario.Then, false)...)
		}

		scenarios = append(scenarios, scenario)
	}
	return scenarios
}

// ModifyPlan plans the regeneration of fragments that Read found edited outside Terraform.
func (r *useCaseResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	fragment.ModifyPlan(ctx, req, resp)
}

// ImportState imports a use case by its `id`, `application/<Name>.<go|ts>#<Name>`.
// The remaining attributes come from the configuration on the first apply after the import.
func (r *useCaseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	fragment.ImportState(ctx, req, resp, "application/<Name>.<go|ts>#<Name>", func(parts []string, symbol string) (map[string]string, string, bool) {
		return map[string]string{"name": symbol}, r.refs(symbol, owned{})[0].ID(), true
	})
}

// UpgradeState upgrades state written by earlier schema versions.
func (r *useCaseResource) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	return fragment.UpgradeState(ctx, r)
}
