// Copyright matttrach 2026

package fragment_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	"github.com/matttrach/terraform-provider-arch/internal/provider/fragment"
)

// Removing the last file of a domain removes the directories it leaves empty, but not the
// root, and not directories that still hold something.
func TestRemovePrunesEmptyDirectories(t *testing.T) {
	root := t.TempDir()
	client := &code_client.OsCodeClient{}
	for _, f := range []string{"domain/billing/User.go", "domain/catalog/Bird.go"} {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(f[:len(f)-len(".go")])
		if err := client.WriteEntity(p, "go", ir.Entity{Name: name, Domain: filepath.Base(filepath.Dir(p))}); err != nil {
			t.Fatal(err)
		}
	}

	if err := fragment.Remove(client, root, entityRefs("billing", "User")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "domain", "billing")); !os.IsNotExist(err) {
		t.Errorf("expected domain/billing to be removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "domain", "catalog", "Bird.go")); err != nil {
		t.Errorf("expected domain/catalog to stay: %v", err)
	}

	if err := fragment.Remove(client, root, entityRefs("catalog", "Bird")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "domain")); !os.IsNotExist(err) {
		t.Errorf("expected domain to be removed: %v", err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Errorf("expected the root to stay: %v", err)
	}
}

// entityRefs are the refs of every symbol a Go entity owns.
func entityRefs(domain string, name string) []fragment.Ref {
	var refs []fragment.Ref
	for _, symbol := range code_client.EntitySymbols("go", name, false) {
		refs = append(refs, fragment.Ref{Path: filepath.Join("domain", domain, name+".go"), Symbol: symbol})
	}
	return refs
}
