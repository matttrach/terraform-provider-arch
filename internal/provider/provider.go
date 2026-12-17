// Copyright matttrach 2026

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/function"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/matttrach/terraform-provider-arch/internal/provider/arch_adapter"
	"github.com/matttrach/terraform-provider-arch/internal/provider/arch_behavior_spec"
	"github.com/matttrach/terraform-provider-arch/internal/provider/arch_composition_root"
	"github.com/matttrach/terraform-provider-arch/internal/provider/arch_edge_scenarios"
	"github.com/matttrach/terraform-provider-arch/internal/provider/arch_entity"
	"github.com/matttrach/terraform-provider-arch/internal/provider/arch_port"
	"github.com/matttrach/terraform-provider-arch/internal/provider/arch_presenter"
	"github.com/matttrach/terraform-provider-arch/internal/provider/arch_project"
	"github.com/matttrach/terraform-provider-arch/internal/provider/arch_use_case"
	"github.com/matttrach/terraform-provider-arch/internal/provider/provider_data"
)

// Ensure ArchProvider satisfies various provider interfaces.
var _ provider.Provider = &ArchProvider{}
var _ provider.ProviderWithFunctions = &ArchProvider{}
var _ provider.ProviderWithEphemeralResources = &ArchProvider{}
var _ provider.ProviderWithActions = &ArchProvider{}

// ArchProvider defines the provider implementation.
type ArchProvider struct {
	// version is set to the provider version on release, "dev" when the
	// provider is built and ran locally, and "test" when running acceptance
	// testing.
	version string
}

// ArchProviderModel describes the provider data model.
type ArchProviderModel struct {
	TargetPath types.String `tfsdk:"target_path"`
	Language   types.String `tfsdk:"language"`
}

func (p *ArchProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "arch"
	resp.Version = p.version
}

func (p *ArchProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"target_path": schema.StringAttribute{
				MarkdownDescription: "The absolute or relative path to the target repository checkout.",
				Required:            true,
			},
			"language": schema.StringAttribute{
				MarkdownDescription: "The target language for code generation (e.g. 'go' or 'typescript'). Defaults to 'go'.",
				Optional:            true,
			},
		},
	}
}

func (p *ArchProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data ArchProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Unknown values are left alone: Terraform configures the provider again once they're known.
	if !data.TargetPath.IsUnknown() && data.TargetPath.ValueString() == "" {
		resp.Diagnostics.AddAttributeError(path.Root("target_path"), provider_data.MissingTargetPathSummary,
			provider_data.MissingTargetPathDetail)
	}
	lang := data.Language.ValueString()
	if lang == "" {
		lang = "go"
	}
	if !data.Language.IsUnknown() && lang != "go" && lang != "typescript" {
		resp.Diagnostics.AddAttributeError(path.Root("language"), "Unsupported Language",
			fmt.Sprintf("The arch provider generates go or typescript, not %q. Set language to one of them, or leave it out for go.", lang))
	}
	if resp.Diagnostics.HasError() {
		return
	}

	// ProviderData holds configuration info for resources.
	pd := &provider_data.ProviderData{
		TargetPath: data.TargetPath.ValueString(),
		Language:   lang,
	}

	resp.DataSourceData = pd
	resp.ResourceData = pd
}

func (p *ArchProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		arch_entity.NewEntityResource,
		arch_port.NewPortResource,
		arch_use_case.NewUseCaseResource,
		arch_adapter.NewAdapterResource,
		arch_presenter.NewPresenterResource,
		arch_composition_root.NewCompositionRootResource,
		arch_project.NewProjectResource,
	}
}

func (p *ArchProvider) EphemeralResources(ctx context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{}
}

func (p *ArchProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		arch_behavior_spec.NewBehaviorSpecDataSource,
		arch_edge_scenarios.NewEdgeScenariosDataSource,
	}
}

func (p *ArchProvider) Functions(ctx context.Context) []func() function.Function {
	return []func() function.Function{}
}

func (p *ArchProvider) Actions(ctx context.Context) []func() action.Action {
	return []func() action.Action{}
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &ArchProvider{
			version: version,
		}
	}
}
