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
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

var (
	_ resource.Resource              = &useCaseResource{}
	_ resource.ResourceWithConfigure = &useCaseResource{}
)

func NewUseCaseResource() resource.Resource {
	return &useCaseResource{}
}

type useCaseResource struct {
	targetPath string
	language   string
}

type dependencyModel struct {
	Port   types.String `tfsdk:"port"`
	Method types.String `tfsdk:"method"`
	Key    types.String `tfsdk:"key"`
}

type useCaseResourceModel struct {
	Name         types.String               `tfsdk:"name"`
	SpecLockID   types.String               `tfsdk:"spec_lock_id"`
	Scenarios    types.List                 `tfsdk:"scenarios"`
	Dependencies map[string]dependencyModel `tfsdk:"dependencies"`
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
			"scenarios": schema.ListNestedAttribute{
				MarkdownDescription: "Core given/when/then scenarios passed from the behavior spec.",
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
	pd, ok := req.ProviderData.(*providerData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", "Expected *providerData")
		return
	}
	r.targetPath = pd.TargetPath
	r.language = pd.Language
}

func (r *useCaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data useCaseResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ucIR := &ir.UseCase{
		Name:         data.Name.ValueString(),
		SpecLockID:   data.SpecLockID.ValueString(),
		Dependencies: make(map[string]ir.Dependency),
	}

	for k, v := range data.Dependencies {
		ucIR.Dependencies[k] = ir.Dependency{
			Port:   v.Port.ValueString(),
			Method: v.Method.ValueString(),
			Key:    v.Key.ValueString(),
		}
	}

	if err := validator.ValidateUseCase(ucIR); err != nil {
		resp.Diagnostics.AddError("SOLID Validation Error", err.Error())
		return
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

	// Setup application layer directory for use case
	appDir := filepath.Join(sw.StagingPath, "application")
	if err := os.MkdirAll(appDir, 0755); err != nil {
		resp.Diagnostics.AddError("Staging IO Error", err.Error())
		return
	}

	var scenarios []ir.Scenario
	if !data.Scenarios.IsNull() && !data.Scenarios.IsUnknown() {
		var tfsdkScenarios []scenarioModel
		resp.Diagnostics.Append(data.Scenarios.ElementsAs(ctx, &tfsdkScenarios, false)...)
		for _, s := range tfsdkScenarios {
			scenario := ir.Scenario{
				ID:    s.ID.ValueString(),
				Given: make(map[string]string),
				When:  make(map[string]string),
				Then:  make(map[string]string),
			}

			if !s.Given.IsNull() {
				resp.Diagnostics.Append(s.Given.ElementsAs(ctx, &scenario.Given, false)...)
			}
			if !s.When.IsNull() {
				resp.Diagnostics.Append(s.When.ElementsAs(ctx, &scenario.When, false)...)
			}
			if !s.Then.IsNull() {
				resp.Diagnostics.Append(s.Then.ElementsAs(ctx, &scenario.Then, false)...)
			}

			scenarios = append(scenarios, scenario)
		}
	}

	if r.language == "typescript" {
		ucFile := filepath.Join(appDir, fmt.Sprintf("%s.ts", ucIR.Name))
		if err := ts_ast.GenerateUseCase(ucFile, ucIR); err != nil {
			resp.Diagnostics.AddError("TS AST Error", err.Error())
			return
		}
		if len(scenarios) > 0 {
			testFile := filepath.Join(appDir, fmt.Sprintf("%s.spec.ts", ucIR.Name))
			if err := ts_ast.GenerateUseCaseTest(testFile, ucIR, scenarios); err != nil {
				resp.Diagnostics.AddError("TS AST Test Error", err.Error())
				return
			}
		}
	} else {
		ucFile := filepath.Join(appDir, fmt.Sprintf("%s.go", ucIR.Name))
		var editor *go_ast.Editor
		if _, err := os.Stat(ucFile); os.IsNotExist(err) {
			editor, err = go_ast.NewFile("application")
			if err != nil {
				resp.Diagnostics.AddError("AST Error", err.Error())
				return
			}
		} else {
			editor, err = go_ast.ParseFile(ucFile)
			if err != nil {
				resp.Diagnostics.AddError("AST Parse Error", err.Error())
				return
			}
		}

		editor.GenerateUseCase(ucIR)

		if err := editor.SaveToFile(ucFile); err != nil {
			resp.Diagnostics.AddError("AST Save Error", err.Error())
			return
		}

		if len(scenarios) > 0 {
			testFile := filepath.Join(appDir, fmt.Sprintf("%s_test.go", ucIR.Name))
			var testEditor *go_ast.Editor
			if _, err := os.Stat(testFile); os.IsNotExist(err) {
				testEditor, err = go_ast.NewFile("application_test")
				if err != nil {
					resp.Diagnostics.AddError("AST Error", err.Error())
					return
				}
			} else {
				testEditor, err = go_ast.ParseFile(testFile)
				if err != nil {
					resp.Diagnostics.AddError("AST Parse Error", err.Error())
					return
				}
			}

			testEditor.GenerateUseCaseTest(ucIR, scenarios)

			if err := testEditor.SaveToFile(testFile); err != nil {
				resp.Diagnostics.AddError("AST Save Test Error", err.Error())
				return
			}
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

	ucIR := &ir.UseCase{
		Name:         data.Name.ValueString(),
		SpecLockID:   data.SpecLockID.ValueString(),
		Dependencies: make(map[string]ir.Dependency),
	}

	for k, v := range data.Dependencies {
		ucIR.Dependencies[k] = ir.Dependency{
			Port:   v.Port.ValueString(),
			Method: v.Method.ValueString(),
			Key:    v.Key.ValueString(),
		}
	}

	if err := validator.ValidateUseCase(ucIR); err != nil {
		resp.Diagnostics.AddError("SOLID Validation Error", err.Error())
		return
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

	// Setup application layer directory for use case
	appDir := filepath.Join(sw.StagingPath, "application")
	if err := os.MkdirAll(appDir, 0755); err != nil {
		resp.Diagnostics.AddError("Staging IO Error", err.Error())
		return
	}

	var scenarios []ir.Scenario
	if !data.Scenarios.IsNull() && !data.Scenarios.IsUnknown() {
		var tfsdkScenarios []scenarioModel
		resp.Diagnostics.Append(data.Scenarios.ElementsAs(ctx, &tfsdkScenarios, false)...)
		for _, s := range tfsdkScenarios {
			scenario := ir.Scenario{
				ID:    s.ID.ValueString(),
				Given: make(map[string]string),
				When:  make(map[string]string),
				Then:  make(map[string]string),
			}

			if !s.Given.IsNull() {
				resp.Diagnostics.Append(s.Given.ElementsAs(ctx, &scenario.Given, false)...)
			}
			if !s.When.IsNull() {
				resp.Diagnostics.Append(s.When.ElementsAs(ctx, &scenario.When, false)...)
			}
			if !s.Then.IsNull() {
				resp.Diagnostics.Append(s.Then.ElementsAs(ctx, &scenario.Then, false)...)
			}

			scenarios = append(scenarios, scenario)
		}
	}

	if r.language == "typescript" {
		ucFile := filepath.Join(appDir, fmt.Sprintf("%s.ts", ucIR.Name))
		if err := ts_ast.GenerateUseCase(ucFile, ucIR); err != nil {
			resp.Diagnostics.AddError("TS AST Error", err.Error())
			return
		}
		if len(scenarios) > 0 {
			testFile := filepath.Join(appDir, fmt.Sprintf("%s.spec.ts", ucIR.Name))
			if err := ts_ast.GenerateUseCaseTest(testFile, ucIR, scenarios); err != nil {
				resp.Diagnostics.AddError("TS AST Test Error", err.Error())
				return
			}
		}
	} else {
		ucFile := filepath.Join(appDir, fmt.Sprintf("%s.go", ucIR.Name))
		var editor *go_ast.Editor
		if _, err := os.Stat(ucFile); os.IsNotExist(err) {
			editor, err = go_ast.NewFile("application")
			if err != nil {
				resp.Diagnostics.AddError("AST Error", err.Error())
				return
			}
		} else {
			editor, err = go_ast.ParseFile(ucFile)
			if err != nil {
				resp.Diagnostics.AddError("AST Parse Error", err.Error())
				return
			}
		}

		editor.GenerateUseCase(ucIR)

		if err := editor.SaveToFile(ucFile); err != nil {
			resp.Diagnostics.AddError("AST Save Error", err.Error())
			return
		}

		if len(scenarios) > 0 {
			testFile := filepath.Join(appDir, fmt.Sprintf("%s_test.go", ucIR.Name))
			var testEditor *go_ast.Editor
			if _, err := os.Stat(testFile); os.IsNotExist(err) {
				testEditor, err = go_ast.NewFile("application_test")
				if err != nil {
					resp.Diagnostics.AddError("AST Error", err.Error())
					return
				}
			} else {
				testEditor, err = go_ast.ParseFile(testFile)
				if err != nil {
					resp.Diagnostics.AddError("AST Parse Error", err.Error())
					return
				}
			}

			testEditor.GenerateUseCaseTest(ucIR, scenarios)

			if err := testEditor.SaveToFile(testFile); err != nil {
				resp.Diagnostics.AddError("AST Save Test Error", err.Error())
				return
			}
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

func (r *useCaseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
}
