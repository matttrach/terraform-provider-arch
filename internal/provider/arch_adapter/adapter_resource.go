// Copyright (c) HashiCorp, Inc.

package arch_adapter

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

var (
	_ resource.Resource              = &adapterResource{}
	_ resource.ResourceWithConfigure = &adapterResource{}
)

func NewAdapterResource() resource.Resource {
	return &adapterResource{}
}

type adapterResource struct{}

type adapterResourceModel struct {
	Name types.String `tfsdk:"name"`
	Port types.String `tfsdk:"port"`
	Type types.String `tfsdk:"type"`
}

func (r *adapterResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_adapter"
}

func (r *adapterResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Synthesizes HTTP/RPC handlers, parameterized SQL repositories, idempotency stores, or typed TypeScript API clients.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the adapter.",
				Required:            true,
			},
			"port": schema.StringAttribute{
				MarkdownDescription: "The port this adapter implements.",
				Required:            true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "The type of adapter (e.g., http, sql, grpc).",
				Required:            true,
			},
		},
	}
}

func (r *adapterResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
}

func (r *adapterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data adapterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	adapterIR := ir.Adapter{
		Name: data.Name.ValueString(),
		Port: data.Port.ValueString(),
		Type: data.Type.ValueString(),
	}
	// TODO: Pass adapterIR to the AST generator

	_ = adapterIR

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *adapterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data adapterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *adapterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data adapterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *adapterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
}
