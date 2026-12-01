// Copyright (c) HashiCorp, Inc.

package arch_port

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

var (
	_ resource.Resource              = &portResource{}
	_ resource.ResourceWithConfigure = &portResource{}
)

func NewPortResource() resource.Resource {
	return &portResource{}
}

type portResource struct{}

type portResourceModel struct {
	Name   types.String `tfsdk:"name"`
	Domain types.String `tfsdk:"domain"`
}

func (r *portResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_port"
}

func (r *portResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Generates narrow, consumer-specific interfaces (ISP) plus shared Liskov contract tests and test fakes.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the port interface.",
				Required:            true,
			},
			"domain": schema.StringAttribute{
				MarkdownDescription: "The domain this port belongs to.",
				Required:            true,
			},
		},
	}
}

func (r *portResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
}

func (r *portResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data portResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	portIR := ir.Port{
		Name:   data.Name.ValueString(),
		Domain: data.Domain.ValueString(),
	}
	// TODO: Pass portIR to the AST generator

	_ = portIR

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *portResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data portResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *portResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data portResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *portResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
}
