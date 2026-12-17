// Copyright matttrach 2026

package provider

import (
	"context"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/matttrach/terraform-provider-arch/internal/provider/provider_data"
)

func TestProviderMetadata(t *testing.T) {
	t.Run("Metadata function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  provider.Provider
			want provider.MetadataResponse
		}{
			{"Dev build", New("dev")(), provider.MetadataResponse{TypeName: "arch", Version: "dev"}},
			{"Release build", New("1.2.3")(), provider.MetadataResponse{TypeName: "arch", Version: "1.2.3"}},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				res := provider.MetadataResponse{}
				tc.fit.Metadata(context.Background(), provider.MetadataRequest{}, &res)
				if res != tc.want {
					t.Errorf("Metadata() is %v; want %v", res, tc.want)
				}
			})
		}
	})
}

func TestProviderSchema(t *testing.T) {
	t.Run("Schema function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  ArchProvider
			want provider.SchemaResponse
		}{
			{"Basic test", ArchProvider{}, *getProviderSchema()},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				r := provider.SchemaResponse{}
				tc.fit.Schema(context.Background(), provider.SchemaRequest{}, &r)
				if diff := cmp.Diff(tc.want, r); diff != "" {
					t.Errorf("Schema() mismatch (-want +got):\n%s", diff)
				}
				if a, ok := r.Schema.Attributes["target_path"]; !ok || !a.IsRequired() {
					t.Errorf("expected target_path to be required")
				}
				if a, ok := r.Schema.Attributes["language"]; !ok || !a.IsOptional() || a.IsRequired() {
					t.Errorf("expected language to be optional")
				}
				if len(r.Schema.Attributes) != 2 {
					t.Errorf("expected exactly target_path and language, got %v", r.Schema.Attributes)
				}
			})
		}
	})
}

func TestProviderConfigure(t *testing.T) {
	t.Run("Configure function", func(t *testing.T) {
		testCases := []struct {
			name string
			fit  ArchProvider
			have provider.ConfigureRequest
			want *provider_data.ProviderData
		}{
			{
				"Language defaults to go",
				ArchProvider{},
				getConfigureRequest(map[string]string{"target_path": "/target"}),
				&provider_data.ProviderData{TargetPath: "/target", Language: "go"},
			},
			{
				"Empty language defaults to go",
				ArchProvider{},
				getConfigureRequest(map[string]string{"target_path": "/target", "language": ""}),
				&provider_data.ProviderData{TargetPath: "/target", Language: "go"},
			},
			{
				"Explicit language is kept",
				ArchProvider{},
				getConfigureRequest(map[string]string{"target_path": "/target", "language": "typescript"}),
				&provider_data.ProviderData{TargetPath: "/target", Language: "typescript"},
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				r := provider.ConfigureResponse{}
				tc.fit.Configure(context.Background(), tc.have, &r)
				if diff := cmp.Diff(diag.Diagnostics(nil), r.Diagnostics); diff != "" {
					t.Errorf("Configure() diagnostics (-want +got):\n%s", diff)
				}
				if diff := cmp.Diff(tc.want, r.ResourceData); diff != "" {
					t.Errorf("Configure() ResourceData mismatch (-want +got):\n%s", diff)
				}
				if diff := cmp.Diff(tc.want, r.DataSourceData); diff != "" {
					t.Errorf("Configure() DataSourceData mismatch (-want +got):\n%s", diff)
				}
			})
		}
	})
}

func TestProviderConfigureErrors(t *testing.T) {
	testCases := []struct {
		name string
		have provider.ConfigureRequest
		want diag.Diagnostics
	}{
		{
			"An empty target_path is rejected",
			getConfigureRequest(map[string]string{"target_path": ""}),
			diag.Diagnostics{diag.NewAttributeErrorDiagnostic(path.Root("target_path"),
				provider_data.MissingTargetPathSummary, provider_data.MissingTargetPathDetail)},
		},
		{
			"An unsupported language is rejected",
			getConfigureRequest(map[string]string{"target_path": "/target", "language": "python"}),
			diag.Diagnostics{diag.NewAttributeErrorDiagnostic(path.Root("language"), "Unsupported Language",
				`The arch provider generates go or typescript, not "python". Set language to one of them, or leave it out for go.`)},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			r := provider.ConfigureResponse{}
			(&ArchProvider{}).Configure(context.Background(), tc.have, &r)
			if diff := cmp.Diff(tc.want, r.Diagnostics); diff != "" {
				t.Errorf("Configure() diagnostics (-want +got):\n%s", diff)
			}
			if r.ResourceData != nil || r.DataSourceData != nil {
				t.Errorf("Configure() set provider data despite errors: %v", r.ResourceData)
			}
		})
	}
	t.Run("Unknown values wait for Terraform to configure the provider again", func(t *testing.T) {
		unknown := tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
		req := provider.ConfigureRequest{Config: tfsdk.Config{
			Raw:    tftypes.NewValue(getAttributeTypes(), map[string]tftypes.Value{"target_path": unknown, "language": unknown}),
			Schema: getProviderSchema().Schema,
		}}
		r := provider.ConfigureResponse{}
		(&ArchProvider{}).Configure(context.Background(), req, &r)
		if r.Diagnostics.HasError() {
			t.Errorf("Configure() diagnostics: %v", r.Diagnostics)
		}
	})
}

func TestProviderResources(t *testing.T) {
	t.Run("Resources function", func(t *testing.T) {
		want := []string{"arch_entity", "arch_port", "arch_use_case", "arch_adapter", "arch_presenter", "arch_composition_root", "arch_project"}
		var got []string
		for _, newResource := range (&ArchProvider{}).Resources(context.Background()) {
			res := resource.MetadataResponse{}
			newResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "arch"}, &res)
			got = append(got, res.TypeName)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("Resources() mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestProviderDataSources(t *testing.T) {
	t.Run("DataSources function", func(t *testing.T) {
		want := []string{"arch_behavior_spec", "arch_edge_scenarios"}
		var got []string
		for _, newDataSource := range (&ArchProvider{}).DataSources(context.Background()) {
			res := datasource.MetadataResponse{}
			newDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "arch"}, &res)
			got = append(got, res.TypeName)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("DataSources() mismatch (-want +got):\n%s", diff)
		}
	})
}

// *** Test Helper Functions *** //

// getConfigureRequest builds the provider config. A missing key is null (not configured).
func getConfigureRequest(data map[string]string) provider.ConfigureRequest {
	values := make(map[string]tftypes.Value)
	for _, key := range []string{"target_path", "language"} {
		if value, ok := data[key]; ok {
			values[key] = tftypes.NewValue(tftypes.String, value)
		} else {
			values[key] = tftypes.NewValue(tftypes.String, nil)
		}
	}
	return provider.ConfigureRequest{
		Config: tfsdk.Config{Raw: tftypes.NewValue(getAttributeTypes(), values), Schema: getProviderSchema().Schema},
	}
}

func getAttributeTypes() tftypes.Object {
	return tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"target_path": tftypes.String,
		"language":    tftypes.String,
	}}
}

func getProviderSchema() *provider.SchemaResponse {
	var testProvider ArchProvider
	r := &provider.SchemaResponse{}
	testProvider.Schema(context.Background(), provider.SchemaRequest{}, r)
	return r
}
