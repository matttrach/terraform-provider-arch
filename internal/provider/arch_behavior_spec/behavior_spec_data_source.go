// Copyright matttrach 2026

package arch_behavior_spec

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/lockid"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ datasource.DataSource                   = &behaviorSpecDataSource{}
	_ datasource.DataSourceWithConfigure      = &behaviorSpecDataSource{}
	_ datasource.DataSourceWithValidateConfig = &behaviorSpecDataSource{}
)

// rulesPath is the path of the security policy rules.
var rulesPath = path.Root("security_policy").AtName("rules")

// invariantsPath is the path of the domain invariants.
var invariantsPath = path.Root("invariants")

func NewBehaviorSpecDataSource() datasource.DataSource {
	return &behaviorSpecDataSource{}
}

type behaviorSpecDataSource struct{}

type scenarioModel struct {
	ID    types.String `tfsdk:"id"`
	Given types.Map    `tfsdk:"given"`
	When  types.Map    `tfsdk:"when"`
	Then  types.Map    `tfsdk:"then"`
}

type behaviorSpecDataSourceModel struct {
	Domain         types.String `tfsdk:"domain"`
	UseCase        types.String `tfsdk:"use_case"`
	SecurityPolicy types.Object `tfsdk:"security_policy"`
	Contract       types.Object `tfsdk:"contract"`
	Scenarios      types.List   `tfsdk:"scenarios"`
	Invariants     types.Map    `tfsdk:"invariants"`
	SpecLockID     types.String `tfsdk:"spec_lock_id"`
}

type securityPolicyModel struct {
	Authentication types.String `tfsdk:"authentication"`
	RequiredRoles  types.List   `tfsdk:"required_roles"`
	TenantScoped   types.Bool   `tfsdk:"tenant_scoped"`
	RateLimitRPS   types.Int64  `tfsdk:"rate_limit_rps"`
	AuditLog       types.Bool   `tfsdk:"audit_log"`
	Rules          types.List   `tfsdk:"rules"`
}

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

type outputModel struct {
	Type types.String `tfsdk:"type"`
}

func (d *behaviorSpecDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_behavior_spec"
}

func (d *behaviorSpecDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Declares input/output contracts, mandatory security_policy, and core given/when/then scenarios. Produces spec_lock_id.",
		Attributes: map[string]schema.Attribute{
			"domain": schema.StringAttribute{
				MarkdownDescription: "The domain this behavior belongs to.",
				Required:            true,
			},
			"use_case": schema.StringAttribute{
				MarkdownDescription: "The use case name.",
				Required:            true,
			},
			"security_policy": schema.SingleNestedAttribute{
				MarkdownDescription: "Mandatory security policy.",
				Required:            true,
				Attributes: map[string]schema.Attribute{
					"authentication": schema.StringAttribute{
						Required: true,
					},
					"required_roles": schema.ListAttribute{
						ElementType: types.StringType,
						Optional:    true,
					},
					"tenant_scoped": schema.BoolAttribute{
						Required: true,
					},
					"rate_limit_rps": schema.Int64Attribute{
						Optional: true,
					},
					"audit_log": schema.BoolAttribute{
						Required: true,
					},
					"rules": schema.ListAttribute{
						MarkdownDescription: "CEL expressions the policy must satisfy, such as `!tenant_scoped || audit_log`. " +
							"Each rule can use `authentication` (string), `required_roles` (list of strings), `tenant_scoped` (bool), " +
							"`rate_limit_rps` (int, 0 when unset) and `audit_log` (bool), and must return a bool. " +
							"Rules are type-checked when the configuration is validated, and a rule that is false fails the read. " +
							"Their order doesn't matter.",
						ElementType: types.StringType,
						Optional:    true,
					},
				},
			},
			"contract": schema.SingleNestedAttribute{
				MarkdownDescription: "Input and output contracts.",
				Required:            true,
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
			},
			"scenarios": schema.ListNestedAttribute{
				MarkdownDescription: "Core given/when/then scenarios.",
				Optional:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Required: true,
						},
						"given": schema.MapAttribute{
							ElementType: types.StringType,
							Optional:    true,
						},
						"when": schema.MapAttribute{
							ElementType: types.StringType,
							Required:    true,
						},
						"then": schema.MapAttribute{
							ElementType: types.StringType,
							Required:    true,
						},
					},
				},
			},
			"invariants": schema.MapAttribute{
				MarkdownDescription: "Domain invariants: a map from a snake_case name, such as `amount_positive`, to a CEL expression over the " +
					"contract inputs that must return a bool, such as `amount > 0`. Inputs of type `string` and `uuid` are CEL strings, " +
					"`int` is an int, `number` is a double and `bool` is a bool; inputs of other types can't be used. " +
					"Invariants support literals, inputs, `!`, `&&`, `||`, `?:`, `==`, `!=`, `<`, `<=`, `>`, `>=` (on ints and doubles), " +
					"`+`, `-`, `*`, unary `-`, `size()`, `startsWith()`, `endsWith()`, `contains()` and `in` over a non-empty list literal. " +
					"Invariants are type-checked when the configuration is validated, and evaluated on each scenario's `when` values " +
					"(an input a scenario doesn't set gets its zero value): a value that doesn't match its input type, or an invariant that " +
					"fails to evaluate, fails the read. An invariant that is false doesn't. `arch_use_case` compiles invariants into code.",
				ElementType: types.StringType,
				Optional:    true,
			},
			"spec_lock_id": schema.StringAttribute{
				MarkdownDescription: "The SHA-256 lock ID of the whole specification: domain, use case, security policy, contract, scenarios and invariants. " +
					"Any change to the spec changes it. Unset optional attributes hash like their defaults, and the order of `required_roles` and `rules` doesn't matter.",
				Computed: true,
			},
		},
	}
}

func (d *behaviorSpecDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	// Prevent panic if the provider has not been configured.
	if req.ProviderData == nil {
		return
	}
}

// ValidateConfig type-checks each known security policy rule and invariant, so a bad one is
// reported before the read.
func (d *behaviorSpecDataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	validateRules(ctx, req.Config, &resp.Diagnostics)
	validateInvariants(ctx, req.Config, &resp.Diagnostics)
}

func validateRules(ctx context.Context, config tfsdk.Config, diags *diag.Diagnostics) {
	var rules types.List
	diags.Append(config.GetAttribute(ctx, rulesPath, &rules)...)
	if diags.HasError() || rules.IsNull() || rules.IsUnknown() {
		return
	}
	v, err := validator.New()
	if err != nil {
		diags.AddError("Failed to create the CEL validator", err.Error())
		return
	}
	for i, elem := range rules.Elements() {
		rule, ok := elem.(types.String)
		if !ok || rule.IsUnknown() {
			continue
		}
		// A null rule is type-checked as an empty one.
		if err := v.CompileSecurityPolicyRule(rule.ValueString()); err != nil {
			diags.AddAttributeError(rulesPath.AtListIndex(i), "Invalid security policy rule", err.Error())
		}
	}
}

// validateInvariants checks each invariant name, and type-checks each known invariant when the
// contract input types are known.
func validateInvariants(ctx context.Context, config tfsdk.Config, diags *diag.Diagnostics) {
	var invariants types.Map
	diags.Append(config.GetAttribute(ctx, invariantsPath, &invariants)...)
	if diags.HasError() || invariants.IsNull() || invariants.IsUnknown() {
		return
	}
	var contract types.Object
	diags.Append(config.GetAttribute(ctx, path.Root("contract"), &contract)...)
	if diags.HasError() {
		return
	}
	var env *validator.InvariantEnv
	if inputs, known := contractInputTypes(ctx, contract, diags); known {
		var err error
		if env, err = validator.NewInvariantEnv(inputs); err != nil {
			diags.AddError("Failed to create the CEL validator", err.Error())
			return
		}
	}
	elems := invariants.Elements()
	for _, name := range slices.Sorted(maps.Keys(elems)) {
		if err := validator.ValidateInvariantName(name); err != nil {
			diags.AddAttributeError(invariantsPath.AtMapKey(name), "Invalid invariant name", err.Error())
			continue
		}
		expr, ok := elems[name].(types.String)
		if !ok || expr.IsUnknown() || env == nil {
			continue
		}
		// A null invariant is type-checked as an empty one.
		if _, err := env.Compile(expr.ValueString()); err != nil {
			diags.AddAttributeError(invariantsPath.AtMapKey(name), "Invalid invariant", err.Error())
		}
	}
}

// contractInputTypes returns the type of each contract input, and false when any of them is unknown.
func contractInputTypes(ctx context.Context, contract types.Object, diags *diag.Diagnostics) (map[string]string, bool) {
	if contract.IsNull() || contract.IsUnknown() {
		return nil, false
	}
	var m contractModel
	diags.Append(contract.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	if diags.HasError() || m.Inputs.IsUnknown() {
		return nil, false
	}
	inputTypes := make(map[string]string)
	for name, elem := range m.Inputs.Elements() {
		obj, ok := elem.(types.Object)
		if !ok || obj.IsUnknown() {
			return nil, false
		}
		typ, ok := obj.Attributes()["type"].(types.String)
		if !ok || typ.IsUnknown() {
			return nil, false
		}
		inputTypes[name] = typ.ValueString()
	}
	return inputTypes, true
}

func (d *behaviorSpecDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data behaviorSpecDataSourceModel

	// Read Terraform configuration data into the model
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var scenarios []scenarioModel
	resp.Diagnostics.Append(data.Scenarios.ElementsAs(ctx, &scenarios, false)...)

	var irScenarios []ir.Scenario
	for _, s := range scenarios {
		scenario := ir.Scenario{
			ID:    s.ID.ValueString(),
			Given: make(map[string]string),
			When:  make(map[string]string),
			Then:  make(map[string]string),
		}

		var given map[string]string
		if !s.Given.IsNull() {
			resp.Diagnostics.Append(s.Given.ElementsAs(ctx, &given, false)...)
			scenario.Given = given
		}

		var when map[string]string
		if !s.When.IsNull() {
			resp.Diagnostics.Append(s.When.ElementsAs(ctx, &when, false)...)
			scenario.When = when
		}

		var then map[string]string
		if !s.Then.IsNull() {
			resp.Diagnostics.Append(s.Then.ElementsAs(ctx, &then, false)...)
			scenario.Then = then
		}

		irScenarios = append(irScenarios, scenario)
	}

	// spec_lock_id covers the whole spec, so any change to it changes the lock ID.
	spec := lockid.Spec{
		Domain:         data.Domain.ValueString(),
		UseCase:        data.UseCase.ValueString(),
		SecurityPolicy: securityPolicyFromModel(ctx, data.SecurityPolicy, &resp.Diagnostics),
		Contract:       contractFromModel(ctx, data.Contract, &resp.Diagnostics),
		Scenarios:      irScenarios,
		Invariants:     stringMapFromModel(ctx, data.Invariants, &resp.Diagnostics),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	checkSecurityPolicyRules(spec.SecurityPolicy, &resp.Diagnostics)
	checkInvariants(spec, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	specLockID := lockid.SpecLockID(spec)
	data.SpecLockID = types.StringValue(specLockID)

	// Register the parsed scenarios into the global coordinator cache for the resource to use
	if coordinator.Global != nil {
		coordinator.Global.SetSpec(specLockID, irScenarios)
	}

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// securityPolicyFromModel converts the security_policy object. Unset optional attributes keep
// their zero value: no roles and no rate limit.
func securityPolicyFromModel(ctx context.Context, obj types.Object, diags *diag.Diagnostics) lockid.SecurityPolicy {
	var policy lockid.SecurityPolicy
	if obj.IsNull() || obj.IsUnknown() {
		return policy
	}
	var m securityPolicyModel
	diags.Append(obj.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return policy
	}
	policy.Authentication = m.Authentication.ValueString()
	policy.TenantScoped = m.TenantScoped.ValueBool()
	policy.AuditLog = m.AuditLog.ValueBool()
	policy.RateLimitRPS = int64Ptr(m.RateLimitRPS)
	if !m.RequiredRoles.IsNull() && !m.RequiredRoles.IsUnknown() {
		diags.Append(m.RequiredRoles.ElementsAs(ctx, &policy.RequiredRoles, false)...)
	}
	if !m.Rules.IsNull() && !m.Rules.IsUnknown() {
		diags.Append(m.Rules.ElementsAs(ctx, &policy.Rules, false)...)
	}
	return policy
}

// checkSecurityPolicyRules adds an error for each rule that does not hold for the policy, or
// cannot be evaluated against it.
func checkSecurityPolicyRules(policy lockid.SecurityPolicy, diags *diag.Diagnostics) {
	if len(policy.Rules) == 0 {
		return
	}
	v, err := validator.New()
	if err != nil {
		diags.AddError("Failed to create the CEL validator", err.Error())
		return
	}
	values := validator.SecurityPolicy{
		Authentication: policy.Authentication,
		RequiredRoles:  policy.RequiredRoles,
		TenantScoped:   policy.TenantScoped,
		AuditLog:       policy.AuditLog,
	}
	if policy.RateLimitRPS != nil {
		values.RateLimitRPS = *policy.RateLimitRPS
	}
	for i, rule := range policy.Rules {
		ok, err := v.CheckSecurityPolicy(rule, values)
		switch {
		case err != nil:
			diags.AddAttributeError(rulesPath.AtListIndex(i), "Invalid security policy rule", err.Error())
		case !ok:
			diags.AddAttributeError(rulesPath.AtListIndex(i), "Security policy rule not satisfied",
				fmt.Sprintf("Rule %q evaluates to false for this security policy.", rule))
		}
	}
}

// checkInvariants compiles each invariant and evaluates it on each scenario's when values. It adds
// an error for an invalid invariant, a when value that doesn't match its input type, and an
// invariant that fails to evaluate, but not for an invariant that is false: scenarios may
// describe inputs the use case rejects.
func checkInvariants(spec lockid.Spec, diags *diag.Diagnostics) {
	if len(spec.Invariants) == 0 {
		return
	}
	inputTypes := make(map[string]string, len(spec.Contract.Inputs))
	for name, in := range spec.Contract.Inputs {
		inputTypes[name] = in.Type
	}
	env, err := validator.NewInvariantEnv(inputTypes)
	if err != nil {
		diags.AddError("Failed to create the CEL validator", err.Error())
		return
	}
	var compiled []string
	for _, name := range slices.Sorted(maps.Keys(spec.Invariants)) {
		if err := validator.ValidateInvariantName(name); err != nil {
			diags.AddAttributeError(invariantsPath.AtMapKey(name), "Invalid invariant name", err.Error())
			continue
		}
		if _, err := env.Compile(spec.Invariants[name]); err != nil {
			diags.AddAttributeError(invariantsPath.AtMapKey(name), "Invalid invariant", err.Error())
			continue
		}
		compiled = append(compiled, name)
	}
	for i, s := range spec.Scenarios {
		values, err := env.Values(s.When)
		if err != nil {
			diags.AddAttributeError(path.Root("scenarios").AtListIndex(i).AtName("when"), "Invalid scenario value",
				fmt.Sprintf("Scenario %q: %s. Invariants are evaluated on each scenario's when values, so each must match its input type.", s.ID, err))
			continue
		}
		for _, name := range compiled {
			if _, err := env.Eval(spec.Invariants[name], values); err != nil {
				diags.AddAttributeError(invariantsPath.AtMapKey(name), "Invariant failed to evaluate",
					fmt.Sprintf("Scenario %q: %s", s.ID, err))
			}
		}
	}
}

// stringMapFromModel converts a map of strings, returning nil for an unset map.
func stringMapFromModel(ctx context.Context, m types.Map, diags *diag.Diagnostics) map[string]string {
	if m.IsNull() || m.IsUnknown() {
		return nil
	}
	var out map[string]string
	diags.Append(m.ElementsAs(ctx, &out, false)...)
	return out
}

// contractFromModel converts the contract object. An unset sensitive is false, and an unset
// max_len means no limit.
func contractFromModel(ctx context.Context, obj types.Object, diags *diag.Diagnostics) lockid.Contract {
	var contract lockid.Contract
	if obj.IsNull() || obj.IsUnknown() {
		return contract
	}
	var m contractModel
	diags.Append(obj.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return contract
	}
	var inputs map[string]inputModel
	if !m.Inputs.IsNull() && !m.Inputs.IsUnknown() {
		diags.Append(m.Inputs.ElementsAs(ctx, &inputs, false)...)
	}
	if len(inputs) > 0 {
		contract.Inputs = make(map[string]lockid.Input, len(inputs))
		for name, in := range inputs {
			contract.Inputs[name] = lockid.Input{
				Type:      in.Type.ValueString(),
				Required:  in.Required.ValueBool(),
				Sensitive: in.Sensitive.ValueBool(),
				MaxLen:    int64Ptr(in.MaxLen),
			}
		}
	}
	var outputs map[string]outputModel
	if !m.Outputs.IsNull() && !m.Outputs.IsUnknown() {
		diags.Append(m.Outputs.ElementsAs(ctx, &outputs, false)...)
	}
	if len(outputs) > 0 {
		contract.Outputs = make(map[string]lockid.Output, len(outputs))
		for name, out := range outputs {
			contract.Outputs[name] = lockid.Output{Type: out.Type.ValueString()}
		}
	}
	return contract
}

// int64Ptr returns nil for an unset value.
func int64Ptr(v types.Int64) *int64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	n := v.ValueInt64()
	return &n
}
