// Copyright matttrach 2026

package catalog_test

import (
	"reflect"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/catalog"
)

func TestVersions(t *testing.T) {
	if got, want := catalog.Versions("go"), map[string]string{"go": catalog.Go}; !reflect.DeepEqual(got, want) {
		t.Errorf("go versions: got %v, want %v", got, want)
	}
	want := map[string]string{"typescript": catalog.TypeScript, "@types/node": catalog.NodeTypes, "esbuild": catalog.ESBuild}
	if got := catalog.Versions("typescript"); !reflect.DeepEqual(got, want) {
		t.Errorf("typescript versions: got %v, want %v", got, want)
	}
}

// Callers may change the map they get without changing the catalog.
func TestDevDependencies_ReturnsACopy(t *testing.T) {
	deps := catalog.DevDependencies()
	deps["typescript"] = "0.0.0"
	if got := catalog.DevDependencies()["typescript"]; got != catalog.TypeScript {
		t.Errorf("catalog changed through a returned map: got %q", got)
	}
}
