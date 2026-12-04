// Copyright matttrach 2026

package arch_use_case

import (
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/lockid"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

var (
	specLockIDPath    = path.Root("spec_lock_id")
	edgeScenariosPath = path.Root("edge_scenarios")
	edgeLockIDPath    = path.Root("edge_lock_id")
)

// scenarioObject is the shape of a scenario, the same as in the arch_behavior_spec and
// arch_edge_scenarios data sources.
func scenarioObject() schema.NestedAttributeObject {
	return schema.NestedAttributeObject{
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
	}
}

func edgeScenariosAttribute() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		MarkdownDescription: "Defensive given/when/then scenarios passed from the `arch_edge_scenarios` data source. They are " +
			"tested after the core `scenarios`, in the same test, and invariants are evaluated on them too. No two scenarios, " +
			"core or edge, may share an id or have the same `given` and `when`. With `steps`, they run `Execute` like the core " +
			"`scenarios`, with the same `given`, `when` and `then` keys. Requires `edge_lock_id`.",
		Optional:     true,
		NestedObject: scenarioObject(),
	}
}

func edgeLockIDAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "The `edge_lock_id` of the `arch_edge_scenarios` data source that holds `edge_scenarios`. It must be " +
			"the lock ID of `spec_lock_id` and `edge_scenarios`, so edge scenarios that were changed, or that extend a different " +
			"behavior spec, are rejected. Requires `edge_scenarios`.",
		Optional: true,
	}
}

// scenarioConfig holds the attributes that make up the scenarios of a use case.
type scenarioConfig struct {
	specLockID types.String
	edgeLockID types.String
	core       types.List
	edge       types.List
}

func scenarioConfigFromModel(data *useCaseResourceModel) scenarioConfig {
	return scenarioConfig{specLockID: data.SpecLockID, edgeLockID: data.EdgeLockID, core: data.Scenarios, edge: data.EdgeScenarios}
}

// scenarioConfigFromConfig reads the scenario attributes of a configuration.
func scenarioConfigFromConfig(ctx context.Context, get func(context.Context, path.Path, any) diag.Diagnostics, diags *diag.Diagnostics) scenarioConfig {
	var c scenarioConfig
	diags.Append(get(ctx, specLockIDPath, &c.specLockID)...)
	diags.Append(get(ctx, edgeLockIDPath, &c.edgeLockID)...)
	diags.Append(get(ctx, scenariosPath, &c.core)...)
	diags.Append(get(ctx, edgeScenariosPath, &c.edge)...)
	return c
}

// known reports whether every scenario attribute is fully known.
func (c scenarioConfig) known(ctx context.Context) bool {
	return fullyKnown(ctx, c.specLockID) && fullyKnown(ctx, c.edgeLockID) && fullyKnown(ctx, c.core) && fullyKnown(ctx, c.edge)
}

// checkPair reports whether edge_scenarios and edge_lock_id are set together. An unknown value is set.
func (c scenarioConfig) checkPair(diags *diag.Diagnostics) bool {
	switch {
	case !c.edge.IsNull() && c.edgeLockID.IsNull():
		diags.AddAttributeError(edgeLockIDPath, "Missing Edge Lock ID",
			"edge_scenarios is set, so edge_lock_id must be set too: pass the edge_lock_id of the arch_edge_scenarios data source that holds the edge scenarios.")
		return false
	case c.edge.IsNull() && !c.edgeLockID.IsNull():
		diags.AddAttributeError(edgeScenariosPath, "Missing Edge Scenarios",
			"edge_lock_id is set, so edge_scenarios must be set too: pass the scenarios of the arch_edge_scenarios data source that produced edge_lock_id.")
		return false
	}
	return true
}

// scenarios returns the core scenarios followed by the edge scenarios. It checks that
// edge_scenarios and edge_lock_id are set together, that edge_lock_id is the lock ID of
// spec_lock_id and edge_scenarios, and that the scenarios are consistent: the core scenarios
// first, then the core and edge scenarios together. It must only be called with known values.
func (c scenarioConfig) scenarios(ctx context.Context, diags *diag.Diagnostics) scenarioList {
	if !c.checkPair(diags) {
		return scenarioList{}
	}
	core := scenariosFromModel(ctx, c.core, diags)
	edge := scenariosFromModel(ctx, c.edge, diags)
	if diags.HasError() {
		return scenarioList{}
	}
	if err := validator.ValidateScenarios(core); err != nil {
		diags.AddAttributeError(scenariosPath, "Invalid Scenarios", err.Error())
		return scenarioList{}
	}
	if c.edge.IsNull() {
		return scenarioList{all: core, core: len(core)}
	}
	if c.edgeLockID.ValueString() != lockid.EdgeLockID(c.specLockID.ValueString(), edge) {
		diags.AddAttributeError(edgeLockIDPath, "Edge Lock ID Mismatch",
			"edge_lock_id is not the lock ID of spec_lock_id and edge_scenarios, so the edge scenarios were changed or extend a "+
				"different behavior spec. Pass the scenarios and edge_lock_id of an arch_edge_scenarios data source whose "+
				"spec_lock_id is the spec_lock_id of this use case.")
		return scenarioList{}
	}
	all := append(slices.Clip(core), edge...)
	if err := validator.ValidateScenarios(all); err != nil {
		diags.AddAttributeError(edgeScenariosPath, "Invalid Scenarios", err.Error())
		return scenarioList{}
	}
	return scenarioList{all: all, core: len(core)}
}

// scenarioList is the core scenarios followed by the edge scenarios.
type scenarioList struct {
	all  []ir.Scenario
	core int // the number of core scenarios at the start of all
}

// path is the attribute path of the scenario at index i of all.
func (l scenarioList) path(i int) path.Path {
	if i < l.core {
		return scenariosPath.AtListIndex(i)
	}
	return edgeScenariosPath.AtListIndex(i - l.core)
}
