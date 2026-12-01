// Copyright (c) HashiCorp, Inc.

package provider

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/ast/go_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

var (
	_ resource.Resource              = &entityResource{}
	_ resource.ResourceWithConfigure = &entityResource{}
)

func NewEntityResource() resource.Resource {
	return &entityResource{}
}

type entityResource struct {
	targetPath string
	language   string
}

type entityResourceModel struct {
	Name   types.String `tfsdk:"name"`
	Domain types.String `tfsdk:"domain"`
}

func (r *entityResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_entity"
}

func (r *entityResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Generates zero-dependency domain aggregates and validated Value Objects.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the entity.",
				Required:            true,
			},
			"domain": schema.StringAttribute{
				MarkdownDescription: "The domain this entity belongs to.",
				Required:            true,
			},
		},
	}
}

func (r *entityResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	pd, ok := req.ProviderData.(*providerData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", "Expected *providerData")
		return
	}
	r.targetPath = pd.TargetPath
	r.language = pd.Language
}

func (r *entityResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data entityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	entityIR := ir.Entity{
		Name:   data.Name.ValueString(),
		Domain: data.Domain.ValueString(),
	}

	if r.targetPath == "" {
		resp.Diagnostics.AddError("Configuration Error", "target_path is not set")
		return
	}

	release, err := coordinator.Global.Lock(r.targetPath)
	if err != nil {
		resp.Diagnostics.AddError("File Lock Error", err.Error())
		return
	}
	defer release()

	sw, err := coordinator.NewStagingWorkspace(r.targetPath)
	if err != nil {
		resp.Diagnostics.AddError("Staging Error", err.Error())
		return
	}
	defer func() { _ = sw.Cleanup() }()

	domainDir := filepath.Join(sw.StagingPath, "domain", entityIR.Domain)
	if err := os.MkdirAll(domainDir, 0755); err != nil {
		resp.Diagnostics.AddError("Staging IO Error", err.Error())
		return
	}

	if r.language == "typescript" {
		entityFile := filepath.Join(domainDir, fmt.Sprintf("%s.ts", data.Name.ValueString()))
		if err := ts_ast.GenerateEntity(entityFile, entityIR); err != nil {
			resp.Diagnostics.AddError("TS AST Error", err.Error())
			return
		}
	} else {
		entityFile := filepath.Join(domainDir, fmt.Sprintf("%s.go", data.Name.ValueString()))
		var editor *go_ast.Editor
		if _, err := os.Stat(entityFile); os.IsNotExist(err) {
			editor, err = go_ast.NewFile(entityIR.Domain)
			if err != nil {
				resp.Diagnostics.AddError("AST Error", err.Error())
				return
			}
		} else {
			editor, err = go_ast.ParseFile(entityFile)
			if err != nil {
				resp.Diagnostics.AddError("AST Parse Error", err.Error())
				return
			}
		}

		editor.GenerateEntity(entityIR)

		if err := editor.SaveToFile(entityFile); err != nil {
			resp.Diagnostics.AddError("AST Save Error", err.Error())
			return
		}
	}

	if err := sw.Verify(r.language); err != nil {
		resp.Diagnostics.AddError("TDD Verification Failed", err.Error())
		return
	}

	if err := sw.Commit(); err != nil {
		resp.Diagnostics.AddError("Staging Commit Error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *entityResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data entityResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *entityResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data entityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *entityResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
}
