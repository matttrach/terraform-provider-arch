// Copyright IBM Corp. 2021, 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"net/http"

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
	Endpoint types.String `tfsdk:"endpoint"`
}

func (p *ArchProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "arch"
	resp.Version = p.version
}

func (p *ArchProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "Example provider attribute",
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

	// Configuration values are now available.
	// if data.Endpoint.IsNull() { /* ... */ }

	// Example client configuration for data sources and resources
	client := http.DefaultClient
	resp.DataSourceData = client
	resp.ResourceData = client
}

func (p *ArchProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		// NewArchEntityResource,
		// NewArchPortResource,
		// NewArchUseCaseResource,
		// NewArchAdapterResource,
		// NewArchCompositionRootResource,
	}
}

func (p *ArchProvider) EphemeralResources(ctx context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{}
}

func (p *ArchProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		// NewArchBehaviorSpecDataSource,
		// NewArchEdgeScenariosDataSource,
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
