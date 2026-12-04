// Copyright matttrach 2026

package go_ast_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/go_ast"
)

func TestImports(t *testing.T) {
	t.Run("Lists the import paths in source order", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "refund.go")
		src := "package refunds\n\n" +
			"import (\n\t\"fmt\"\n\tsql \"example.com/shop/adapters\"\n\t_ \"example.com/shop/cmd/api\"\n)\n\n" +
			"import \"example.com/shop/domain/shared\"\n\n" +
			"// import \"example.com/shop/application\"\n" +
			"var _ = fmt.Sprint(sql.X, shared.Y, \"example.com/shop/app\")\n"
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := go_ast.Imports(path)
		if err != nil {
			t.Fatalf("Imports() error: %v", err)
		}
		want := []string{"fmt", "example.com/shop/adapters", "example.com/shop/cmd/api", "example.com/shop/domain/shared"}
		if !slices.Equal(got, want) {
			t.Errorf("Imports() = %v; want %v", got, want)
		}
	})

	t.Run("Reports a file that does not parse", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "broken.go")
		if err := os.WriteFile(path, []byte("package refunds\nimport (\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := go_ast.Imports(path); err == nil {
			t.Error("expected an error for a file that does not parse")
		}
	})
}
