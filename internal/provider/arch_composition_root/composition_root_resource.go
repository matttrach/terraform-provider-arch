// Copyright (c) HashiCorp, Inc.

package arch_composition_root

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

var (
	_ resource.Resource              = &compositionRootResource{}
	_ resource.ResourceWithConfigure = &compositionRootResource{}
)

func NewCompositionRootResource() resource.Resource {
	return &compositionRootResource{}
}

type compositionRootResource struct{}

type compositionRootResourceModel struct {
	Name     types.String `tfsdk:"name"`
	UseCases types.List   `tfsdk:"use_cases"`
	Adapters types.List   `tfsdk:"adapters"`
}

func (r *compositionRootResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_composition_root"
}

func (r *compositionRootResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Wires concrete adapters to ports and wraps use cases in Open/Closed decorators (auth, roles, telemetry, audit, transactions).",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the composition root.",
				Required:            true,
			},
			"use_cases": schema.ListAttribute{
				ElementType:         types.StringType,
				MarkdownDescription: "The use cases to wire up.",
				Optional:            true,
			},
			"adapters": schema.ListAttribute{
				ElementType:         types.StringType,
				MarkdownDescription: "The adapters to bind.",
				Optional:            true,
			},
		},
	}
}

func (r *compositionRootResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
}

func (r *compositionRootResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data compositionRootResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	crIR := ir.CompositionRoot{
		Name: data.Name.ValueString(),
	}

	var ucs []types.String
	resp.Diagnostics.Append(data.UseCases.ElementsAs(ctx, &ucs, false)...)
	for _, uc := range ucs {
		crIR.UseCases = append(crIR.UseCases, uc.ValueString())
	}

	var adapters []types.String
	resp.Diagnostics.Append(data.Adapters.ElementsAs(ctx, &adapters, false)...)
	for _, a := range adapters {
		crIR.Adapters = append(crIR.Adapters, a.ValueString())
	}

	// TODO: Pass crIR to the AST generator
	_ = crIR

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *compositionRootResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data compositionRootResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *compositionRootResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data compositionRootResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *compositionRootResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
}
