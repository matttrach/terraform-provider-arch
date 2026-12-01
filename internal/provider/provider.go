// Copyright IBM Corp. 2021, 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/function"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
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

// providerData holds configuration info for resources.
type providerData struct {
	TargetPath string
	Language   string
}

func (p *ArchProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data ArchProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	lang := data.Language.ValueString()
	if lang == "" {
		lang = "go"
	}

	pd := &providerData{
		TargetPath: data.TargetPath.ValueString(),
		Language:   lang,
	}

	resp.DataSourceData = pd
	resp.ResourceData = pd
}

func (p *ArchProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewEntityResource,
		NewPortResource,
		NewUseCaseResource,
		NewAdapterResource,
		NewCompositionRootResource,
	}
}

func (p *ArchProvider) EphemeralResources(ctx context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{}
}

func (p *ArchProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewBehaviorSpecDataSource,
		NewEdgeScenariosDataSource,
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
