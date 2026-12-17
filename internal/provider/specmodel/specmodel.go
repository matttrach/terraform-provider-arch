// Copyright matttrach 2026

// Package specmodel converts the behavior spec objects that the arch_behavior_spec data source
// declares, and that arch_use_case receives, into the lockid types. Both compute spec_lock_id
// through it, so they hash the same spec the same way.
package specmodel

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/matttrach/terraform-provider-arch/internal/lockid"
)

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

// SecurityPolicy converts a security_policy object. Unset optional attributes keep their zero
// value: no roles and no rate limit.
func SecurityPolicy(ctx context.Context, obj types.Object, diags *diag.Diagnostics) lockid.SecurityPolicy {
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

// Contract converts a contract object. An unset sensitive is false, and an unset max_len means
// no limit.
func Contract(ctx context.Context, obj types.Object, diags *diag.Diagnostics) lockid.Contract {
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

// StringMap converts a map of strings, returning nil for an unset map.
func StringMap(ctx context.Context, m types.Map, diags *diag.Diagnostics) map[string]string {
	if m.IsNull() || m.IsUnknown() {
		return nil
	}
	var out map[string]string
	diags.Append(m.ElementsAs(ctx, &out, false)...)
	return out
}

// int64Ptr returns nil for an unset value.
func int64Ptr(v types.Int64) *int64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	n := v.ValueInt64()
	return &n
}
