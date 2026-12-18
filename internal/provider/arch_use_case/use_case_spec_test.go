// Copyright matttrach 2026

package arch_use_case

import (
	"context"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/lockid"
)

// refundPolicy is the security policy of the refund spec in these tests.
var refundPolicy = lockid.SecurityPolicy{
	Authentication: "jwt",
	RequiredRoles:  []string{"support", "admin"},
	TenantScoped:   true,
	AuditLog:       true,
	Rules:          []string{"amount < 1000"},
}

func TestUseCaseResourceValidateConfigSpecLock(t *testing.T) {
	lock := refundLockID(refundPolicy, refundInput, refundScenarios)
	noAudit := refundPolicy
	noAudit.AuditLog = false
	mismatch := diag.Diagnostics{diag.NewAttributeErrorDiagnostic(path.Root("spec_lock_id"), "Spec Lock ID Mismatch", specLockMismatch)}
	testCases := []struct {
		name      string
		overrides map[string]tftypes.Value
		want      diag.Diagnostics
	}{
		{
			"Lock ID of the spec has no diagnostics",
			map[string]tftypes.Value{"security_policy": getSecurityPolicyValue(refundPolicy), "spec_lock_id": tftypes.NewValue(tftypes.String, lock)},
			nil,
		},
		{
			"Lock ID of another spec is reported",
			map[string]tftypes.Value{"security_policy": getSecurityPolicyValue(refundPolicy)},
			mismatch,
		},
		{
			"Changed security policy is reported",
			map[string]tftypes.Value{"security_policy": getSecurityPolicyValue(noAudit), "spec_lock_id": tftypes.NewValue(tftypes.String, lock)},
			mismatch,
		},
		{
			"Changed name is reported",
			map[string]tftypes.Value{
				"security_policy": getSecurityPolicyValue(refundPolicy),
				"spec_lock_id":    tftypes.NewValue(tftypes.String, lock),
				"name":            tftypes.NewValue(tftypes.String, "IssueRefund"),
			},
			mismatch,
		},
		{
			"Order of roles and rules doesn't matter",
			map[string]tftypes.Value{
				"security_policy": getSecurityPolicyValue(lockid.SecurityPolicy{
					Authentication: "jwt", RequiredRoles: []string{"admin", "support"}, TenantScoped: true, AuditLog: true, Rules: []string{"amount < 1000"},
				}),
				"spec_lock_id": tftypes.NewValue(tftypes.String, lock),
			},
			nil,
		},
		{
			"A configuration without a security policy, which Terraform rejects, checks nothing",
			nil,
			nil,
		},
		{
			"Unknown security policy is skipped",
			map[string]tftypes.Value{"security_policy": tftypes.NewValue(schemaAttrType("security_policy"), tftypes.UnknownValue)},
			nil,
		},
		{
			"Unknown spec_lock_id is skipped",
			map[string]tftypes.Value{
				"security_policy": getSecurityPolicyValue(refundPolicy),
				"spec_lock_id":    tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			},
			nil,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := resource.ValidateConfigRequest{Config: tfsdk.Config{
				Raw:    getConfigValue(t, refundInput, refundScenarios, tc.overrides),
				Schema: getResourceSchema().Schema,
			}}
			r := resource.ValidateConfigResponse{}
			(&useCaseResource{}).ValidateConfig(context.Background(), req, &r)
			if diff := cmp.Diff(tc.want, r.Diagnostics); diff != "" {
				t.Errorf("ValidateConfig() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestUseCaseResourceCreateWithSpecLock(t *testing.T) {
	lock := refundLockID(refundPolicy, refundInput, refundScenarios)
	in := useCaseInput{
		inputs:     refundInput.inputs,
		invariants: refundInput.invariants,
		execute:    map[string]tftypes.Value{"security_policy": getSecurityPolicyValue(refundPolicy)},
	}
	testCases := []struct {
		name    string
		lock    string
		wantErr bool
	}{
		{"Lock ID of the spec generates the use case", lock, false},
		{"Lock ID of another spec generates nothing", "abc123", true},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			plan := map[string]string{"id": defaultID, "name": ucName, "spec_lock_id": tc.lock, "domain": ucDomain}
			fit := newFit("go", nil)
			r := getCreateResponseContainer()
			fit.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{
				Raw:    getObjectValueFull(t, plan, refundScenarios, nil, in, getFragmentsValue(t, nil), true),
				Schema: getResourceSchema().Schema,
			}}, &r)
			_, ws := memoryClients(t, fit)
			if !tc.wantErr {
				if r.Diagnostics.HasError() {
					t.Fatalf("unexpected error: %v", r.Diagnostics)
				}
				if len(ws.Opened) == 0 {
					t.Error("expected a staging workspace")
				}
				return
			}
			assertSingleError(t, r.Diagnostics, path.Root("spec_lock_id"), "Spec Lock ID Mismatch", specLockMismatch)
			if len(ws.Opened) != 0 {
				t.Errorf("expected no staging workspace, got %v", ws.Opened)
			}
		})
	}
}

// *** Test Helper Functions *** //

// refundLockID computes the spec_lock_id of the refund use case the way the arch_behavior_spec
// data source does. Test contracts have required inputs and no outputs.
func refundLockID(policy lockid.SecurityPolicy, in useCaseInput, scenarios []scenario) string {
	inputs := make(map[string]lockid.Input, len(in.inputs))
	for name, typ := range in.inputs {
		inputs[name] = lockid.Input{Type: typ, Required: true}
	}
	irScenarios := make([]ir.Scenario, 0, len(scenarios))
	for _, s := range scenarios {
		irScenarios = append(irScenarios, ir.Scenario{ID: s.id, Given: s.given, When: s.when, Then: s.then})
	}
	return lockid.SpecLockID(lockid.Spec{
		Domain:         ucDomain,
		UseCase:        ucName,
		SecurityPolicy: policy,
		Contract:       lockid.Contract{Inputs: inputs, Outputs: map[string]lockid.Output{}},
		Scenarios:      irScenarios,
		Invariants:     in.invariants,
	})
}

// getSecurityPolicyValue builds a security_policy value; a nil rate limit is null.
func getSecurityPolicyValue(p lockid.SecurityPolicy) tftypes.Value {
	rate := tftypes.NewValue(tftypes.Number, nil)
	if p.RateLimitRPS != nil {
		rate = tftypes.NewValue(tftypes.Number, *p.RateLimitRPS)
	}
	return tftypes.NewValue(schemaAttrType("security_policy"), map[string]tftypes.Value{
		"authentication": tftypes.NewValue(tftypes.String, p.Authentication),
		"required_roles": getStringListValue(p.RequiredRoles),
		"tenant_scoped":  tftypes.NewValue(tftypes.Bool, p.TenantScoped),
		"rate_limit_rps": rate,
		"audit_log":      tftypes.NewValue(tftypes.Bool, p.AuditLog),
		"rules":          getStringListValue(p.Rules),
	})
}

// getStringListValue builds a list of strings; nil means null.
func getStringListValue(items []string) tftypes.Value {
	listType := tftypes.List{ElementType: tftypes.String}
	if items == nil {
		return tftypes.NewValue(listType, nil)
	}
	values := make([]tftypes.Value, 0, len(items))
	for _, item := range items {
		values = append(values, tftypes.NewValue(tftypes.String, item))
	}
	return tftypes.NewValue(listType, values)
}

// Terraform rejects a use case without security_policy, so every use case checks its spec_lock_id.
func TestUseCaseResourceSecurityPolicyRequired(t *testing.T) {
	attr, ok := getResourceSchema().Schema.Attributes["security_policy"]
	if !ok {
		t.Fatal("security_policy is missing from the schema")
	}
	if !attr.IsRequired() {
		t.Error("security_policy should be required")
	}
}
