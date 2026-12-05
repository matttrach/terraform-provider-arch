// Copyright matttrach 2026

// Package catalog pins the toolchain and dependency versions the provider writes into the
// projects it scaffolds. Every version a generated project depends on comes from here, so a
// provider release always produces the same project, and upgrading a version is one change.
package catalog

// Go is the language version written to the go directive of a scaffolded go.mod.
const Go = "1.26.0"

// TypeScript dependency versions, pinned exactly in a scaffolded package.json. ESBuild bundles a
// composition root with a Lambda entry into a single file to deploy.
const (
	TypeScript = "7.0.2"
	NodeTypes  = "26.6.11"
	ESBuild    = "0.28.2"
)

// Sharp resizes and converts images with libvips. The aws_s3_image_transform adapter kind loads it
// at run time; a composition root's bundle installs it beside the bundle for Linux on arm64, since
// its native binaries can't be bundled.
const Sharp = "0.35.6"

// DevDependencies are the npm development dependencies of a scaffolded TypeScript project.
func DevDependencies() map[string]string {
	return map[string]string{
		"typescript":  TypeScript,
		"@types/node": NodeTypes,
		"esbuild":     ESBuild,
	}
}

// Versions returns the catalog entries a project in the given language is scaffolded with,
// keyed by tool or package name.
func Versions(language string) map[string]string {
	if language == "typescript" {
		return DevDependencies()
	}
	return map[string]string{"go": Go}
}
