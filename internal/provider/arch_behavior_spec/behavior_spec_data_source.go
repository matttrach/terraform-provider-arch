// Copyright (c) matttrach

package arch_behavior_spec

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/lockid"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ datasource.DataSource              = &behaviorSpecDataSource{}
	_ datasource.DataSourceWithConfigure = &behaviorSpecDataSource{}
)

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
	SpecLockID     types.String `tfsdk:"spec_lock_id"`
}

type securityPolicyModel struct {
	Authentication types.String `tfsdk:"authentication"`
	RequiredRoles  types.List   `tfsdk:"required_roles"`
	TenantScoped   types.Bool   `tfsdk:"tenant_scoped"`
	RateLimitRPS   types.Int64  `tfsdk:"rate_limit_rps"`
	AuditLog       types.Bool   `tfsdk:"audit_log"`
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
			"spec_lock_id": schema.StringAttribute{
				MarkdownDescription: "The SHA-256 lock ID of the whole specification: domain, use case, security policy, contract and scenarios. " +
					"Any change to the spec changes it. Unset optional attributes hash like their defaults, and `required_roles` order doesn't matter.",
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
	}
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
	return policy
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
