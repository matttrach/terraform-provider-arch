// Copyright (c) matttrach

package ts_ast_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// symbolsSrc line map:
//
//	1  import
//	3  JSDoc, 4-6 class User
//	8-10 interface Account
//	12-14 describe("IssueRefund")
//	16 function helper
//	18 const limit
const symbolsSrc = `import { Money } from "./Money";

/** User is a user. */
export class User {
  id: string;
}

export interface Account {
  id: string;
}

describe("IssueRefund", () => {
  it("happy", () => {});
});

export function helper(): void {}

export const limit = 5;
`

func writeTS(t *testing.T, src string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "symbols.ts")
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLocateSymbol(t *testing.T) {
	path := writeTS(t, symbolsSrc)
	testCases := []struct {
		name   string
		symbol string
		start  int
		end    int
		found  bool
	}{
		{"Class includes its JSDoc", "User", 3, 6, true},
		{"Interface", "Account", 8, 10, true},
		{"Describe block is named by its title", "IssueRefund", 12, 14, true},
		{"Function", "helper", 16, 16, true},
		{"Variable", "limit", 18, 18, true},
		{"Missing symbol", "Nope", 0, 0, false},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			start, end, found, err := ts_ast.LocateSymbol(path, tc.symbol)
			if err != nil {
				t.Fatalf("locate: %v", err)
			}
			if start != tc.start || end != tc.end || found != tc.found {
				t.Errorf("LocateSymbol(%q) = %d-%d found=%v; want %d-%d found=%v", tc.symbol, start, end, found, tc.start, tc.end, tc.found)
			}
		})
	}

	t.Run("Missing file", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing.ts")
		if _, _, found, err := ts_ast.LocateSymbol(missing, "User"); err != nil || found {
			t.Errorf("expected not found and no error, got found=%v err=%v", found, err)
		}
		if _, err := os.Stat(missing); !os.IsNotExist(err) {
			t.Errorf("expected locate not to create %s", missing)
		}
	})
}

func TestRemoveSymbol(t *testing.T) {
	t.Run("Removes the symbol and keeps the rest", func(t *testing.T) {
		path := writeTS(t, symbolsSrc)
		removed, empty, err := ts_ast.RemoveSymbol(path, "User")
		if err != nil {
			t.Fatalf("remove: %v", err)
		}
		if !removed || empty {
			t.Errorf("expected removed and not empty, got removed=%v empty=%v", removed, empty)
		}
		src := readFile(t, path)
		if strings.Contains(src, "User") {
			t.Errorf("expected User and its JSDoc to be gone:\n%s", src)
		}
		for _, keep := range []string{"Account", "IssueRefund", "helper", "limit"} {
			if _, _, found, err := ts_ast.LocateSymbol(path, keep); err != nil || !found {
				t.Errorf("expected %s to remain, got found=%v err=%v", keep, found, err)
			}
		}
	})

	t.Run("Removes a describe block", func(t *testing.T) {
		path := writeTS(t, symbolsSrc)
		if removed, _, err := ts_ast.RemoveSymbol(path, "IssueRefund"); err != nil || !removed {
			t.Fatalf("expected removed, got removed=%v err=%v", removed, err)
		}
		if src := readFile(t, path); strings.Contains(src, "describe(") {
			t.Errorf("expected the describe block to be gone:\n%s", src)
		}
	})

	t.Run("Reports empty when only imports remain", func(t *testing.T) {
		path := writeTS(t, "import { Money } from \"./Money\";\n\nexport class User {\n  id: string;\n}\n")
		removed, empty, err := ts_ast.RemoveSymbol(path, "User")
		if err != nil {
			t.Fatalf("remove: %v", err)
		}
		if !removed || !empty {
			t.Errorf("expected removed and empty, got removed=%v empty=%v", removed, empty)
		}
	})

	t.Run("Missing symbol or file is a no-op", func(t *testing.T) {
		path := writeTS(t, symbolsSrc)
		if removed, empty, err := ts_ast.RemoveSymbol(path, "Nope"); err != nil || removed || empty {
			t.Errorf("expected a no-op, got removed=%v empty=%v err=%v", removed, empty, err)
		}
		if src := readFile(t, path); src != symbolsSrc {
			t.Errorf("expected the file to be unchanged:\n%s", src)
		}
		missing := filepath.Join(t.TempDir(), "missing.ts")
		if removed, empty, err := ts_ast.RemoveSymbol(missing, "User"); err != nil || removed || empty {
			t.Errorf("expected a no-op, got removed=%v empty=%v err=%v", removed, empty, err)
		}
		if _, err := os.Stat(missing); !os.IsNotExist(err) {
			t.Errorf("expected remove not to create %s", missing)
		}
	})
}

func TestGeneratePort(t *testing.T) {
	t.Run("Adds an empty exported interface beside other symbols", func(t *testing.T) {
		path := writeTS(t, "export class User {}\n")
		port := ir.Port{Name: "PaymentReader", Domain: "refunds"}
		for i := 0; i < 2; i++ {
			if err := ts_ast.GeneratePort(path, port); err != nil {
				t.Fatalf("generate %d: %v", i, err)
			}
		}
		src := readFile(t, path)
		if n := strings.Count(src, "export interface PaymentReader {"); n != 1 {
			t.Errorf("expected exactly one PaymentReader interface, got %d:\n%s", n, src)
		}
		for _, symbol := range []string{"User", "PaymentReader"} {
			if _, _, found, err := ts_ast.LocateSymbol(path, symbol); err != nil || !found {
				t.Errorf("expected %s, got found=%v err=%v:\n%s", symbol, found, err, src)
			}
		}
	})
}

func TestGenerateUseCaseTest(t *testing.T) {
	t.Run("Adds its describe block beside another use case's", func(t *testing.T) {
		path := writeTS(t, "describe(\"Other\", () => {\n});\n")
		uc := &ir.UseCase{Name: "IssueRefund"}
		if err := ts_ast.GenerateUseCaseTest(path, uc, []ir.Scenario{{ID: "happy"}}); err != nil {
			t.Fatalf("generate: %v", err)
		}
		for _, symbol := range []string{"Other", "IssueRefund"} {
			if _, _, found, err := ts_ast.LocateSymbol(path, symbol); err != nil || !found {
				t.Errorf("expected describe %q, got found=%v err=%v:\n%s", symbol, found, err, readFile(t, path))
			}
		}
		if src := readFile(t, path); !strings.Contains(src, `it("happy"`) {
			t.Errorf("expected the happy scenario:\n%s", src)
		}
	})
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
