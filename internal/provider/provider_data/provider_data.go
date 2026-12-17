// Copyright matttrach 2026

// Package provider_data holds the payload the provider hands to resources and
// data sources in Configure. It is its own package so the per-resource
// packages can use it without importing the provider package (import cycle).
package provider_data

import "fmt"

// ProviderData holds configuration info for resources.
type ProviderData struct {
	TargetPath string
	Language   string
}

// MissingTargetPathSummary and MissingTargetPathDetail describe the error a resource reports
// when the provider has no target_path to generate code into.
const (
	MissingTargetPathSummary = "Missing Target Path"
	MissingTargetPathDetail  = "The arch provider's target_path is empty, so there is no repository to generate code in. " +
		"Set target_path in the provider block to the path of the target repository's checkout."
)

// UnexpectedConfigureTypeDetail explains a Configure call whose provider data isn't a
// *ProviderData. That is a bug in the provider, not in the configuration.
func UnexpectedConfigureTypeDetail(got any) string {
	return fmt.Sprintf("Expected *provider_data.ProviderData, got %T. "+
		"This is a bug in the arch provider; please report it at https://github.com/matttrach/terraform-provider-arch/issues.", got)
}
