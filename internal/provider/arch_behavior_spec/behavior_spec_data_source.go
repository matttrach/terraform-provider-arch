// Copyright (c) HashiCorp, Inc.

package arch_behavior_spec

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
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
				MarkdownDescription: "The SHA-256 lock ID of this specification.",
				Computed:            true,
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

	// Compute a simple hash for spec_lock_id based on domain and use case for now.
	// In a complete implementation, this should serialize the entire object.
	hash := sha256.New()
	hash.Write([]byte(data.Domain.ValueString() + ":" + data.UseCase.ValueString()))

	specLockID := hex.EncodeToString(hash.Sum(nil))
	data.SpecLockID = types.StringValue(specLockID)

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

	// Register the parsed scenarios into the global coordinator cache for the resource to use
	if coordinator.Global != nil {
		coordinator.Global.SetSpec(specLockID, irScenarios)
		fmt.Printf("\n[DEBUG] Saved spec %s with %d scenarios\n", specLockID, len(irScenarios))
	}

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
