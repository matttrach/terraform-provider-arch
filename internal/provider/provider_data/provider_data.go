// Copyright (c) HashiCorp, Inc.

// Package provider_data holds the payload the provider hands to resources and
// data sources in Configure. It is its own package so the per-resource
// packages can use it without importing the provider package (import cycle).
package provider_data

// ProviderData holds configuration info for resources.
type ProviderData struct {
	TargetPath string
	Language   string
}
