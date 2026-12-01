// Copyright (c) HashiCorp, Inc.

package arch_edge_scenarios

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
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

func (d *edgeScenariosDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_edge_scenarios"
}

func (d *edgeScenariosDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Appends non-contradictory defensive BDD scenarios extending spec_lock_id. Produces edge_lock_id.",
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
				MarkdownDescription: "The SHA-256 lock ID of this edge scenarios extension.",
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

	hash := sha256.New()
	hash.Write([]byte(data.SpecLockID.ValueString() + ":edge"))

	data.EdgeLockID = types.StringValue(hex.EncodeToString(hash.Sum(nil)))

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
