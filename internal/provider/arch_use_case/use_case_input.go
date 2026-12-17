// Copyright matttrach 2026

package arch_use_case

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

var (
	contractPath   = path.Root("contract")
	invariantsPath = path.Root("invariants")
	scenariosPath  = path.Root("scenarios")
)

// contractModel mirrors the contract object of the arch_behavior_spec data source. Outputs
// are used by result.
type contractModel struct {
	Inputs  types.Map `tfsdk:"inputs"`
	Outputs types.Map `tfsdk:"outputs"`
}

type inputModel struct {
	Type      types.String `tfsdk:"type"`
	Required  types.Bool   `tfsdk:"required"`
	Sensitive types.Bool   `tfsdk:"sensitive"`
	MaxLen    types.Int64  `tfsdk:"max_len"`
}

// contractAttribute has the same shape as the contract of the arch_behavior_spec data source,
// so the data source's contract can be passed in as is.
func contractAttribute() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "The input and output contracts passed from the behavior spec. Each input becomes a field of the " +
			"generated `<Name>Input` type; inputs must be snake_case and of type `string`, `uuid`, `int`, `number` or `bool`. " +
			"Outputs are the values `result` returns; their types are those of inputs, or the name of an entity, `time`, `list(<type>)` or `map(<type>)`.",
		Optional: true,
		Attributes: map[string]schema.Attribute{
			"inputs": schema.MapNestedAttribute{
				Required: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"type": schema.StringAttribute{
							Required: true,
						},
						"required": schema.BoolAttribute{
							Required: true,
						},
						"sensitive": schema.BoolAttribute{
							Optional: true,
						},
						"max_len": schema.Int64Attribute{
							Optional: true,
						},
					},
				},
			},
			"outputs": schema.MapNestedAttribute{
				Required: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"type": schema.StringAttribute{
							Required: true,
						},
					},
				},
			},
		},
	}
}

func invariantsAttribute() schema.MapAttribute {
	return schema.MapAttribute{
		MarkdownDescription: "The domain invariants passed from the behavior spec: a map from a snake_case name to a CEL " +
			"expression over the contract inputs that returns a bool. Each one becomes a predicate method of `<Name>Input`, " +
			"and `Validate()` (Go) or `validate()` (TypeScript) fails when any of them is false. The provider evaluates each " +
			"invariant on each scenario's `when` values and generates a test that checks the generated code gets the same results.",
		ElementType: types.StringType,
		Optional:    true,
	}
}

// ValidateConfig checks the scenarios when the scenario attributes are known, then compiles the
// invariants and evaluates them on the scenarios when the contract and invariants are known too,
// and, once everything they depend on is known, the steps and the result, then the scenarios
// against them, so errors are reported at plan time. Whether edge_scenarios and edge_lock_id are set together
// is checked even when their values are unknown.
func (r *useCaseResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var contract types.Object
	var invariants types.Map
	cfg := scenarioConfigFromConfig(ctx, req.Config.GetAttribute, &resp.Diagnostics)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, contractPath, &contract)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, invariantsPath, &invariants)...)
	if resp.Diagnostics.HasError() {
		return
	}
	specConfigFromConfig(ctx, req.Config.GetAttribute, &resp.Diagnostics).check(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if !cfg.known(ctx) {
		cfg.checkPair(&resp.Diagnostics)
		return
	}
	scenarios := cfg.scenarios(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() || !fullyKnown(ctx, contract) || !fullyKnown(ctx, invariants) {
		return
	}
	_, invs, cases := compileInvariants(ctx, contract, invariants, scenarios, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	exec := executeConfig{contract: contract}
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, dependenciesPath, &exec.dependencies)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, portsPath, &exec.ports)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, entitiesPath, &exec.entities)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, stepsPath, &exec.steps)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, resultPath, &exec.result)...)
	if resp.Diagnostics.HasError() || !exec.known(ctx) {
		return
	}
	compiled := compileExecute(ctx, exec, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	compileScenarioCases(ctx, contract, compiled, invs, cases, scenarios, &resp.Diagnostics)
}

// compileInvariants validates the contract inputs and invariants, compiles each invariant, and
// evaluates it on each scenario's when values. It returns nothing when there are no inputs and
// no invariants.
func compileInvariants(ctx context.Context, contract types.Object, invariants types.Map, scenarios scenarioList, diags *diag.Diagnostics) ([]ir.Input, []ir.Invariant, []ir.InvariantCase) {
	inputTypes := contractInputTypes(ctx, contract, diags)
	exprs := make(map[string]string)
	if !invariants.IsNull() && !invariants.IsUnknown() {
		diags.Append(invariants.ElementsAs(ctx, &exprs, false)...)
	}
	if diags.HasError() || (len(inputTypes) == 0 && len(exprs) == 0) {
		return nil, nil, nil
	}

	invariantNames := slices.Sorted(maps.Keys(exprs))
	if err := validator.ValidateUseCaseInput(inputTypes, invariantNames); err != nil {
		diags.AddError("Invalid Use Case Input", err.Error())
		return nil, nil, nil
	}
	env, err := validator.NewInvariantEnv(inputTypes)
	if err != nil {
		diags.AddError("Failed to create the CEL validator", err.Error())
		return nil, nil, nil
	}

	inputs := make([]ir.Input, 0, len(inputTypes))
	for _, name := range slices.Sorted(maps.Keys(inputTypes)) {
		t, _ := validator.InputType(inputTypes[name]) // ValidateUseCaseInput checked every type
		inputs = append(inputs, ir.Input{Name: name, Type: t})
	}

	invs := make([]ir.Invariant, 0, len(invariantNames))
	for _, name := range invariantNames {
		expr, err := env.Compile(exprs[name])
		if err != nil {
			diags.AddAttributeError(invariantsPath.AtMapKey(name), "Invalid invariant", err.Error())
			continue
		}
		invs = append(invs, ir.Invariant{Name: name, CEL: exprs[name], Expr: expr})
	}
	if diags.HasError() {
		return nil, nil, nil
	}
	if len(invs) == 0 {
		return inputs, nil, nil
	}

	cases := make([]ir.InvariantCase, 0, len(scenarios.all))
	for i, s := range scenarios.all {
		values, err := env.Values(s.When)
		if err != nil {
			diags.AddAttributeError(scenarios.path(i).AtName("when"), "Invalid scenario value",
				fmt.Sprintf("Scenario %q: %s. Invariants are evaluated on each scenario's when values, so each must match its input type.", s.ID, err))
			continue
		}
		c := ir.InvariantCase{Scenario: s.ID, Values: values, Holds: make(map[string]bool, len(invs))}
		for _, inv := range invs {
			holds, err := env.Eval(inv.CEL, values)
			if err != nil {
				diags.AddAttributeError(invariantsPath.AtMapKey(inv.Name), "Invariant failed to evaluate",
					fmt.Sprintf("Scenario %q: %s", s.ID, err))
				continue
			}
			c.Holds[inv.Name] = holds
		}
		cases = append(cases, c)
	}
	if diags.HasError() {
		return nil, nil, nil
	}
	return inputs, invs, cases
}

// contractInputTypes returns the type of each contract input. A null contract has no inputs.
func contractInputTypes(ctx context.Context, contract types.Object, diags *diag.Diagnostics) map[string]string {
	if contract.IsNull() || contract.IsUnknown() {
		return nil
	}
	var m contractModel
	diags.Append(contract.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	if diags.HasError() || m.Inputs.IsNull() || m.Inputs.IsUnknown() {
		return nil
	}
	var inputs map[string]inputModel
	diags.Append(m.Inputs.ElementsAs(ctx, &inputs, false)...)
	if diags.HasError() {
		return nil
	}
	inputTypes := make(map[string]string, len(inputs))
	for name, in := range inputs {
		inputTypes[name] = in.Type.ValueString()
	}
	return inputTypes
}

// hasInputs reports whether a contract declares at least one input.
func hasInputs(ctx context.Context, contract types.Object) bool {
	var diags diag.Diagnostics
	return len(contractInputTypes(ctx, contract, &diags)) > 0
}

// fullyKnown reports whether a value holds no unknown values; a null value is fully known.
func fullyKnown(ctx context.Context, v attr.Value) bool {
	tv, err := v.ToTerraformValue(ctx)
	return err == nil && tv.IsFullyKnown()
}
