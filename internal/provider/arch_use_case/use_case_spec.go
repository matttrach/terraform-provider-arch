// Copyright matttrach 2026

package arch_use_case

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/lockid"
	"github.com/matttrach/terraform-provider-arch/internal/provider/specmodel"
)

var (
	namePath           = path.Root("name")
	domainPath         = path.Root("domain")
	securityPolicyPath = path.Root("security_policy")
)

// specLockMismatch is the detail of the error for a spec_lock_id that isn't the lock ID of what
// the use case received.
const specLockMismatch = "spec_lock_id is not the lock ID of this use case's name, domain, security_policy, contract, " +
	"scenarios and invariants, so they aren't the behavior spec that spec_lock_id locks. Pass the arch_behavior_spec " +
	"data source's use_case as name, and its domain, security_policy, contract, scenarios and invariants as they are."

// securityPolicyAttribute has the same shape as the security_policy of the arch_behavior_spec
// data source, so the data source's security_policy can be passed in as is.
func securityPolicyAttribute() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "The security policy passed from the behavior spec, as is. The use case checks that " +
			"`spec_lock_id` is the lock ID of its `name` (the spec's `use_case`), `domain`, `security_policy`, `contract`, " +
			"`scenarios` and `invariants`, so code is only generated from the spec that was locked. It doesn't change the " +
			"generated code.",
		Required: true,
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
				ElementType: types.StringType,
				Optional:    true,
			},
		},
	}
}

// specConfig holds the attributes of a use case that make up its behavior spec.
type specConfig struct {
	name       types.String
	domain     types.String
	specLockID types.String
	policy     types.Object
	contract   types.Object
	scenarios  types.List
	invariants types.Map
}

func specConfigFromModel(data *useCaseResourceModel) specConfig {
	return specConfig{
		name:       data.Name,
		domain:     data.Domain,
		specLockID: data.SpecLockID,
		policy:     data.SecurityPolicy,
		contract:   data.Contract,
		scenarios:  data.Scenarios,
		invariants: data.Invariants,
	}
}

// specConfigFromConfig reads the behavior spec attributes of a configuration.
func specConfigFromConfig(ctx context.Context, get func(context.Context, path.Path, any) diag.Diagnostics, diags *diag.Diagnostics) specConfig {
	var c specConfig
	diags.Append(get(ctx, namePath, &c.name)...)
	diags.Append(get(ctx, domainPath, &c.domain)...)
	diags.Append(get(ctx, specLockIDPath, &c.specLockID)...)
	diags.Append(get(ctx, securityPolicyPath, &c.policy)...)
	diags.Append(get(ctx, contractPath, &c.contract)...)
	diags.Append(get(ctx, scenariosPath, &c.scenarios)...)
	diags.Append(get(ctx, invariantsPath, &c.invariants)...)
	return c
}

// check adds an error when spec_lock_id isn't the lock ID of the spec the use case received.
// Terraform requires security_policy, so it is null only in a configuration built by hand, as in
// unit tests; then, and with an unknown value, the lock ID can't be computed, so it checks nothing.
func (c specConfig) check(ctx context.Context, diags *diag.Diagnostics) {
	if c.policy.IsNull() || !c.known(ctx) {
		return
	}
	var d diag.Diagnostics
	spec := lockid.Spec{
		Domain:         c.domain.ValueString(),
		UseCase:        c.name.ValueString(),
		SecurityPolicy: specmodel.SecurityPolicy(ctx, c.policy, &d),
		Contract:       specmodel.Contract(ctx, c.contract, &d),
		Scenarios:      scenariosFromModel(ctx, c.scenarios, &d),
		Invariants:     specmodel.StringMap(ctx, c.invariants, &d),
	}
	diags.Append(d...)
	if d.HasError() {
		return
	}
	if c.specLockID.ValueString() != lockid.SpecLockID(spec) {
		diags.AddAttributeError(specLockIDPath, "Spec Lock ID Mismatch", specLockMismatch)
	}
}

// known reports whether every attribute of the spec is fully known.
func (c specConfig) known(ctx context.Context) bool {
	return fullyKnown(ctx, c.name) && fullyKnown(ctx, c.domain) && fullyKnown(ctx, c.specLockID) &&
		fullyKnown(ctx, c.policy) && fullyKnown(ctx, c.contract) && fullyKnown(ctx, c.scenarios) &&
		fullyKnown(ctx, c.invariants)
}
