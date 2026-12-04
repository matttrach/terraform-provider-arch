// Copyright matttrach 2026

package go_ast_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/go_ast"
)

func writeGoMod(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(content), 0o600); err != nil {
		t.Fatalf("writing go.mod: %v", err)
	}
}

func TestModulePath(t *testing.T) {
	t.Run("go.mod in the same directory", func(t *testing.T) {
		dir := t.TempDir()
		writeGoMod(t, dir, "module github.com/acme/shop\n\ngo 1.26.0\n")

		got, err := go_ast.ModulePath(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "github.com/acme/shop" {
			t.Errorf("got %q, want %q", got, "github.com/acme/shop")
		}
	})

	t.Run("go.mod in a parent directory", func(t *testing.T) {
		root := t.TempDir()
		writeGoMod(t, root, "module github.com/acme/shop\n")
		nested := filepath.Join(root, "application", "refunds")
		if err := os.MkdirAll(nested, 0o750); err != nil {
			t.Fatalf("creating nested dir: %v", err)
		}

		got, err := go_ast.ModulePath(nested)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "github.com/acme/shop" {
			t.Errorf("got %q, want %q", got, "github.com/acme/shop")
		}
	})

	t.Run("directory does not exist yet", func(t *testing.T) {
		root := t.TempDir()
		writeGoMod(t, root, "module github.com/acme/shop\n")

		got, err := go_ast.ModulePath(filepath.Join(root, "application"))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "github.com/acme/shop" {
			t.Errorf("got %q, want %q", got, "github.com/acme/shop")
		}
	})

	t.Run("no go.mod", func(t *testing.T) {
		if _, err := go_ast.ModulePath(t.TempDir()); err == nil {
			t.Fatal("expected an error when no go.mod exists")
		}
	})

	t.Run("go.mod without a module line", func(t *testing.T) {
		dir := t.TempDir()
		writeGoMod(t, dir, "go 1.26.0\n")

		if _, err := go_ast.ModulePath(dir); err == nil {
			t.Fatal("expected an error when go.mod has no module line")
		}
	})
}

func TestImportPath(t *testing.T) {
	root := t.TempDir()
	writeGoMod(t, root, "module github.com/acme/mono\n")

	for _, tc := range []struct {
		name string
		dir  string
		want string
	}{
		{"module root", root, "github.com/acme/mono"},
		{"subdirectory", filepath.Join(root, "services", "billing"), "github.com/acme/mono/services/billing"},
		{"directory that does not exist yet", filepath.Join(root, "services", "billing", "application"), "github.com/acme/mono/services/billing/application"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := go_ast.ImportPath(tc.dir)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("no go.mod", func(t *testing.T) {
		if _, err := go_ast.ImportPath(t.TempDir()); err == nil {
			t.Fatal("expected an error when no go.mod exists")
		}
	})
}
