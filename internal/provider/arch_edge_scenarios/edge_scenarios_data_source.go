// Copyright matttrach 2026

package arch_edge_scenarios

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/lockid"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ datasource.DataSource              = &edgeScenariosDataSource{}
	_ datasource.DataSourceWithConfigure = &edgeScenariosDataSource{}
)

func NewEdgeScenariosDataSource() datasource.DataSource {
	return &edgeScenariosDataSource{}
}

type edgeScenariosDataSource struct{}

type edgeScenariosDataSourceModel struct {
	SpecLockID types.String `tfsdk:"spec_lock_id"`
	Scenarios  types.List   `tfsdk:"scenarios"`
	EdgeLockID types.String `tfsdk:"edge_lock_id"`
}

type scenarioModel struct {
	ID    types.String `tfsdk:"id"`
	Given types.Map    `tfsdk:"given"`
	When  types.Map    `tfsdk:"when"`
	Then  types.Map    `tfsdk:"then"`
}

func (d *edgeScenariosDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_edge_scenarios"
}

func (d *edgeScenariosDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Defensive BDD scenarios that extend the behavior spec with lock ID `spec_lock_id`. Produces `edge_lock_id`. " +
			"Each scenario id must be unique, and no two scenarios may have the same `given` and `when`. Pass `scenarios` and " +
			"`edge_lock_id` to `arch_use_case` as `edge_scenarios` and `edge_lock_id`, with the same `spec_lock_id`; it checks them " +
			"against the core scenarios too.",
		Attributes: map[string]schema.Attribute{
			"spec_lock_id": schema.StringAttribute{
				MarkdownDescription: "The SHA-256 lock ID of the behavior specification being extended.",
				Required:            true,
			},
			"scenarios": schema.ListNestedAttribute{
				MarkdownDescription: "Defensive given/when/then scenarios.",
				Required:            true,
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
			"edge_lock_id": schema.StringAttribute{
				MarkdownDescription: "The SHA-256 lock ID of this edge scenarios extension. It covers `spec_lock_id` and every scenario, so changing either changes it.",
				Computed:            true,
			},
		},
	}
}

func (d *edgeScenariosDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
}

func (d *edgeScenariosDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data edgeScenariosDataSourceModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	scenarios := scenariosFromModel(ctx, data.Scenarios, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// arch_use_case checks the edge scenarios against the core ones; here they are checked against each other.
	if err := validator.ValidateScenarios(scenarios); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("scenarios"), "Invalid Scenarios", err.Error())
		return
	}
	// edge_lock_id covers the extended spec and every edge scenario.
	data.EdgeLockID = types.StringValue(lockid.EdgeLockID(data.SpecLockID.ValueString(), scenarios))

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// scenariosFromModel converts the scenarios list, keeping its order.
func scenariosFromModel(ctx context.Context, list types.List, diags *diag.Diagnostics) []ir.Scenario {
	var models []scenarioModel
	if list.IsNull() || list.IsUnknown() {
		return nil
	}
	diags.Append(list.ElementsAs(ctx, &models, false)...)
	scenarios := make([]ir.Scenario, 0, len(models))
	for _, m := range models {
		s := ir.Scenario{ID: m.ID.ValueString()}
		for _, field := range []struct {
			value types.Map
			dst   *map[string]string
		}{{m.Given, &s.Given}, {m.When, &s.When}, {m.Then, &s.Then}} {
			if !field.value.IsNull() && !field.value.IsUnknown() {
				diags.Append(field.value.ElementsAs(ctx, field.dst, false)...)
			}
		}
		scenarios = append(scenarios, s)
	}
	return scenarios
}
