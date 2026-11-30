package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource              = &useCaseResource{}
	_ resource.ResourceWithConfigure = &useCaseResource{}
)

func NewUseCaseResource() resource.Resource {
	return &useCaseResource{}
}

type useCaseResource struct{}

type useCaseResourceModel struct {
	Name         types.String `tfsdk:"name"`
	SpecLockID   types.String `tfsdk:"spec_lock_id"`
	Dependencies types.Map    `tfsdk:"dependencies"`
}

func (r *useCaseResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_use_case"
}

func (r *useCaseResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Binds spec_lock_id and edge_lock_id, compiles CEL invariants and action steps, and synthesizes BDD/unit tests.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the use case.",
				Required:            true,
			},
			"spec_lock_id": schema.StringAttribute{
				MarkdownDescription: "The SHA-256 lock ID of the behavior specification.",
				Required:            true,
			},
			"dependencies": schema.MapNestedAttribute{
				MarkdownDescription: "Port dependencies for this use case.",
				Optional:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"port": schema.StringAttribute{
							Required: true,
						},
						"method": schema.StringAttribute{
							Required: true,
						},
						"key": schema.StringAttribute{
							Optional: true,
						},
					},
				},
			},
		},
	}
}

func (r *useCaseResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
}

func (r *useCaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data useCaseResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *useCaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data useCaseResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *useCaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data useCaseResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *useCaseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {}
