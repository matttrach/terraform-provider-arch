// Copyright matttrach 2026

package ts_ast_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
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

	t.Run("Prunes imports that only the removed symbol used", func(t *testing.T) {
		path := writeTS(t, `import type { PaymentReader } from "../domain/refunds/PaymentReader";
import { Money, Unused } from "./Money";
import "./polyfill";

export class IssueRefund {
  constructor(private readonly payments: PaymentReader, private readonly fee: Money) {}
}

export const limit: Money = 5;
`)
		if removed, empty, err := ts_ast.RemoveSymbol(path, "IssueRefund"); err != nil || !removed || empty {
			t.Fatalf("expected removed and not empty, got removed=%v empty=%v err=%v", removed, empty, err)
		}
		src := readFile(t, path)
		if strings.Contains(src, "PaymentReader") {
			t.Errorf("expected the PaymentReader import to be pruned:\n%s", src)
		}
		// Money is still used, Unused was already unused (not ours to prune), and side-effect imports stay.
		for _, keep := range []string{"Money", "Unused", `import "./polyfill";`} {
			if !strings.Contains(src, keep) {
				t.Errorf("expected %q to remain:\n%s", keep, src)
			}
		}
	})

	t.Run("Reports empty when pruning leaves nothing", func(t *testing.T) {
		path := writeTS(t, "import type { PaymentReader } from \"./PaymentReader\";\n\nexport class IssueRefund {\n  constructor(private readonly payments: PaymentReader) {}\n}\n")
		removed, empty, err := ts_ast.RemoveSymbol(path, "IssueRefund")
		if err != nil || !removed || !empty {
			t.Fatalf("expected removed and empty, got removed=%v empty=%v err=%v", removed, empty, err)
		}
		if src := readFile(t, path); strings.TrimSpace(src) != "" {
			t.Errorf("expected an empty file:\n%s", src)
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
			// The code client regenerates by removing the symbol first.
			if _, _, err := ts_ast.RemoveSymbol(path, port.Name); err != nil {
				t.Fatalf("remove %d: %v", i, err)
			}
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

func TestGenerateUseCase(t *testing.T) {
	refundUseCase := func(deps map[string]ir.Dependency) *ir.UseCase {
		return &ir.UseCase{Name: "IssueRefund", Domain: "refunds", Dependencies: deps}
	}

	t.Run("Imports each port type from its domain once", func(t *testing.T) {
		path := writeTS(t, "")
		uc := refundUseCase(map[string]ir.Dependency{
			"payments": {Port: "PaymentReader"},
			"history":  {Port: "PaymentReader"},
			"ledger":   {Port: "LedgerWriter"},
		})
		if err := ts_ast.GenerateUseCase(path, uc); err != nil {
			t.Fatalf("generate: %v", err)
		}
		src := readFile(t, path)
		for _, want := range []string{
			`import type { PaymentReader } from "../domain/refunds/PaymentReader";`,
			`import type { LedgerWriter } from "../domain/refunds/LedgerWriter";`,
			"private readonly payments: PaymentReader",
			"private readonly ledger: LedgerWriter",
		} {
			if n := strings.Count(src, want); n != 1 {
				t.Errorf("expected %q exactly once, got %d:\n%s", want, n, src)
			}
		}
	})

	t.Run("No dependencies means no imports", func(t *testing.T) {
		path := writeTS(t, "")
		if err := ts_ast.GenerateUseCase(path, refundUseCase(nil)); err != nil {
			t.Fatalf("generate: %v", err)
		}
		if src := readFile(t, path); strings.Contains(src, "import") {
			t.Errorf("expected no imports:\n%s", src)
		}
	})

	t.Run("Regenerating with other dependencies drops stale imports", func(t *testing.T) {
		path := writeTS(t, "")
		if err := ts_ast.GenerateUseCase(path, refundUseCase(map[string]ir.Dependency{"payments": {Port: "PaymentReader"}})); err != nil {
			t.Fatalf("generate: %v", err)
		}
		// The code client regenerates by removing the symbol first.
		if _, _, err := ts_ast.RemoveSymbol(path, "IssueRefund"); err != nil {
			t.Fatalf("remove: %v", err)
		}
		if err := ts_ast.GenerateUseCase(path, refundUseCase(map[string]ir.Dependency{"ledger": {Port: "LedgerWriter"}})); err != nil {
			t.Fatalf("regenerate: %v", err)
		}
		src := readFile(t, path)
		if strings.Contains(src, "PaymentReader") {
			t.Errorf("expected the PaymentReader import to be gone:\n%s", src)
		}
		if !strings.Contains(src, `import type { LedgerWriter } from "../domain/refunds/LedgerWriter";`) {
			t.Errorf("expected the LedgerWriter import:\n%s", src)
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

func TestGenerateAdapter(t *testing.T) {
	adapter := ir.Adapter{Name: "PaymentReaderSQL", Port: "PaymentReader", Domain: "refunds", Type: "sql"}

	t.Run("Adds a class extending the unimplemented port", func(t *testing.T) {
		path := writeTS(t, "export class Other {}\n")
		for i := 0; i < 2; i++ {
			// The code client regenerates by removing the symbol first.
			if _, _, err := ts_ast.RemoveSymbol(path, adapter.Name); err != nil {
				t.Fatalf("remove %d: %v", i, err)
			}
			if err := ts_ast.GenerateAdapter(path, adapter); err != nil {
				t.Fatalf("generate %d: %v", i, err)
			}
		}
		src := readFile(t, path)
		for _, want := range []string{
			`import { UnimplementedPaymentReader } from "../domain/refunds/PaymentReader.ts";`,
			"export class PaymentReaderSQL extends UnimplementedPaymentReader {}",
		} {
			if n := strings.Count(src, want); n != 1 {
				t.Errorf("expected %q exactly once, got %d:\n%s", want, n, src)
			}
		}
		for _, symbol := range []string{"Other", "PaymentReaderSQL"} {
			if _, _, found, err := ts_ast.LocateSymbol(path, symbol); err != nil || !found {
				t.Errorf("expected %s, got found=%v err=%v:\n%s", symbol, found, err, src)
			}
		}
	})

	t.Run("Removing the adapter prunes its port import", func(t *testing.T) {
		path := writeTS(t, "")
		if err := ts_ast.GenerateAdapter(path, adapter); err != nil {
			t.Fatalf("generate: %v", err)
		}
		removed, empty, err := ts_ast.RemoveSymbol(path, adapter.Name)
		if err != nil || !removed || !empty {
			t.Fatalf("expected removed and empty, got removed=%v empty=%v err=%v", removed, empty, err)
		}
		if src := readFile(t, path); strings.TrimSpace(src) != "" {
			t.Errorf("expected an empty file:\n%s", src)
		}
	})

	t.Run("Imports a port owned by another package from that package", func(t *testing.T) {
		path := writeTS(t, "")
		external := adapter
		external.Module = "@acme/refunds"
		if err := ts_ast.GenerateAdapter(path, external); err != nil {
			t.Fatalf("generate: %v", err)
		}
		src := readFile(t, path)
		if want := `import { UnimplementedPaymentReader } from "@acme/refunds/domain/refunds/PaymentReader.ts";`; !strings.Contains(src, want) {
			t.Errorf("expected %q:\n%s", want, src)
		}
		if strings.Contains(src, "../domain/") {
			t.Errorf("expected no import from the target's own domain:\n%s", src)
		}
	})
}

func TestGenerateUseCasePortsFromAnotherPackage(t *testing.T) {
	path := writeTS(t, "")
	uc := &ir.UseCase{
		Name:         "IssueRefund",
		Domain:       "refunds",
		Module:       "@acme/refunds",
		Dependencies: map[string]ir.Dependency{"payments": {Port: "PaymentReader", Method: "Find"}},
	}
	if err := ts_ast.GenerateUseCase(path, uc); err != nil {
		t.Fatalf("generate: %v", err)
	}
	src := readFile(t, path)
	if want := `import type { PaymentReader } from "@acme/refunds/domain/refunds/PaymentReader";`; !strings.Contains(src, want) {
		t.Errorf("expected %q:\n%s", want, src)
	}
}

func TestGenerateCompositionRoot(t *testing.T) {
	root := ir.CompositionRoot{
		Name: "RefundsAPI",
		UseCases: []ir.UseCaseWiring{
			{Name: "ListRefunds", Bindings: map[string]string{"payments": "PaymentReaderSQL"}},
			{Name: "IssueRefund", Bindings: map[string]string{"payments": "PaymentReaderSQL", "ledger": "LedgerWriterSQL"}},
		},
	}

	t.Run("Wires adapters into use cases", func(t *testing.T) {
		path := writeTS(t, "export const other = 1;\n")
		if err := ts_ast.GenerateCompositionRoot(path, root); err != nil {
			t.Fatalf("generate: %v", err)
		}
		src := readFile(t, path)
		for _, want := range []string{
			`import { PaymentReaderSQL } from "../adapters/PaymentReaderSQL.ts";`,
			`import { LedgerWriterSQL } from "../adapters/LedgerWriterSQL.ts";`,
			`import { ListRefunds } from "../application/ListRefunds.ts";`,
			`import { IssueRefund } from "../application/IssueRefund.ts";`,
			"export interface RefundsAPI {\n    listRefunds: ListRefunds;\n    issueRefund: IssueRefund;\n}",
			"export function createRefundsAPI(): RefundsAPI {\n    return {\n" +
				"        listRefunds: new ListRefunds(new PaymentReaderSQL()),\n" +
				"        issueRefund: new IssueRefund(new LedgerWriterSQL(), new PaymentReaderSQL()),\n" +
				"    };\n}",
		} {
			if n := strings.Count(src, want); n != 1 {
				t.Errorf("expected %q exactly once, got %d:\n%s", want, n, src)
			}
		}
		for _, symbol := range []string{"other", "RefundsAPI", "createRefundsAPI"} {
			if _, _, found, err := ts_ast.LocateSymbol(path, symbol); err != nil || !found {
				t.Errorf("expected %s, got found=%v err=%v:\n%s", symbol, found, err, src)
			}
		}
	})

	t.Run("Removing both symbols prunes the imports", func(t *testing.T) {
		path := writeTS(t, "")
		if err := ts_ast.GenerateCompositionRoot(path, root); err != nil {
			t.Fatalf("generate: %v", err)
		}
		for _, symbol := range []string{"RefundsAPI", "createRefundsAPI"} {
			if removed, _, err := ts_ast.RemoveSymbol(path, symbol); err != nil || !removed {
				t.Fatalf("expected %s removed, got removed=%v err=%v", symbol, removed, err)
			}
		}
		if src := readFile(t, path); strings.TrimSpace(src) != "" {
			t.Errorf("expected an empty file:\n%s", src)
		}
	})
}

// archLayers are the directories generated code lives in.
var archLayers = []string{"domain", "application", "adapters", "app"}

func writeTarget(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, src := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTypeCheck(t *testing.T) {
	t.Run("Generated code passes with strict defaults", func(t *testing.T) {
		root := t.TempDir()
		// Outside the arch layers, so its missing node types are not reported.
		writeTarget(t, root, map[string]string{"test/globals.ts": "import { describe } from \"node:test\";\nObject.assign(globalThis, { describe });\n"})
		domain := filepath.Join(root, "domain", "refunds")
		application := filepath.Join(root, "application")
		adapters := filepath.Join(root, "adapters")
		app := filepath.Join(root, "app")
		for _, dir := range []string{domain, application, adapters, app} {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
		}
		uc := &ir.UseCase{Name: "IssueRefund", Domain: "refunds", Dependencies: map[string]ir.Dependency{"payments": {Port: "PaymentReader"}}}
		steps := []func() error{
			func() error {
				return ts_ast.GenerateEntity(filepath.Join(domain, "Refund.ts"), ir.Entity{Name: "Refund", Domain: "refunds"})
			},
			func() error {
				port := ir.Port{Name: "PaymentReader", Domain: "refunds"}
				if err := ts_ast.GeneratePort(filepath.Join(domain, "PaymentReader.ts"), port); err != nil {
					return err
				}
				return ts_ast.GeneratePortUnimplemented(filepath.Join(domain, "PaymentReader.ts"), port)
			},
			func() error { return ts_ast.GenerateUseCase(filepath.Join(application, "IssueRefund.ts"), uc) },
			func() error {
				return ts_ast.GenerateUseCaseTest(filepath.Join(application, "IssueRefund.spec.ts"), uc, []ir.Scenario{
					{ID: "happy", When: map[string]string{"amount": "10"}, Then: map[string]string{"expect_success": "true"}},
					{ID: "empty"},
				})
			},
			func() error {
				return ts_ast.GenerateAdapter(filepath.Join(adapters, "PaymentReaderSQL.ts"),
					ir.Adapter{Name: "PaymentReaderSQL", Port: "PaymentReader", Domain: "refunds", Type: "sql"})
			},
			func() error {
				return ts_ast.GenerateCompositionRoot(filepath.Join(app, "RefundsAPI.ts"), ir.CompositionRoot{
					Name:     "RefundsAPI",
					UseCases: []ir.UseCaseWiring{{Name: "IssueRefund", Bindings: map[string]string{"payments": "PaymentReaderSQL"}}},
				})
			},
		}
		for i, step := range steps {
			if err := step(); err != nil {
				t.Fatalf("generate step %d: %v", i, err)
			}
		}
		diagnostics, err := ts_ast.TypeCheck(root, archLayers)
		if err != nil {
			t.Fatalf("type check: %v", err)
		}
		if len(diagnostics) != 0 {
			t.Errorf("expected no diagnostics, got:\n%s", strings.Join(diagnostics, "\n"))
		}
	})

	t.Run("Reports type errors in the arch layers", func(t *testing.T) {
		root := t.TempDir()
		writeTarget(t, root, map[string]string{
			"application/Bad.ts": "export const total: number = \"ten\";\n",
			"scripts/Ignored.ts": "export const total: number = \"ten\";\n",
		})
		diagnostics, err := ts_ast.TypeCheck(root, archLayers)
		if err != nil {
			t.Fatalf("type check: %v", err)
		}
		if len(diagnostics) != 1 || !strings.Contains(diagnostics[0], "application/Bad.ts:1:14") || !strings.Contains(diagnostics[0], "TS2322") {
			t.Errorf("expected one TS2322 diagnostic for application/Bad.ts, got:\n%s", strings.Join(diagnostics, "\n"))
		}
	})

	t.Run("Reports a class that does not implement its port", func(t *testing.T) {
		root := t.TempDir()
		writeTarget(t, root, map[string]string{
			"domain/refunds/PaymentReader.ts": "export interface PaymentReader {\n  read(): string;\n}\n\nexport class UnimplementedPaymentReader implements PaymentReader {}\n",
		})
		if err := os.MkdirAll(filepath.Join(root, "adapters"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := ts_ast.GenerateAdapter(filepath.Join(root, "adapters", "PaymentReaderSQL.ts"),
			ir.Adapter{Name: "PaymentReaderSQL", Port: "PaymentReader", Domain: "refunds", Type: "sql"}); err != nil {
			t.Fatalf("generate: %v", err)
		}
		diagnostics, err := ts_ast.TypeCheck(root, archLayers)
		if err != nil {
			t.Fatalf("type check: %v", err)
		}
		if len(diagnostics) != 1 || !strings.Contains(diagnostics[0], "domain/refunds/PaymentReader.ts") || !strings.Contains(diagnostics[0], "TS2420") {
			t.Errorf("expected one TS2420 diagnostic for domain/refunds/PaymentReader.ts, got:\n%s", strings.Join(diagnostics, "\n"))
		}
	})

	t.Run("Reports a composition root missing a binding", func(t *testing.T) {
		root := t.TempDir()
		writeTarget(t, root, map[string]string{
			"domain/refunds/PaymentReader.ts": "export interface PaymentReader {}\n",
		})
		for _, dir := range []string{"application", "app"} {
			if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
				t.Fatal(err)
			}
		}
		uc := &ir.UseCase{Name: "IssueRefund", Domain: "refunds", Dependencies: map[string]ir.Dependency{"payments": {Port: "PaymentReader"}}}
		if err := ts_ast.GenerateUseCase(filepath.Join(root, "application", "IssueRefund.ts"), uc); err != nil {
			t.Fatalf("generate use case: %v", err)
		}
		if err := ts_ast.GenerateCompositionRoot(filepath.Join(root, "app", "RefundsAPI.ts"),
			ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{{Name: "IssueRefund"}}}); err != nil {
			t.Fatalf("generate composition root: %v", err)
		}
		diagnostics, err := ts_ast.TypeCheck(root, archLayers)
		if err != nil {
			t.Fatalf("type check: %v", err)
		}
		if len(diagnostics) != 1 || !strings.Contains(diagnostics[0], "app/RefundsAPI.ts") || !strings.Contains(diagnostics[0], "TS2554") {
			t.Errorf("expected one TS2554 diagnostic for app/RefundsAPI.ts, got:\n%s", strings.Join(diagnostics, "\n"))
		}
	})

	t.Run("Uses the target tsconfig.json when present", func(t *testing.T) {
		root := t.TempDir()
		writeTarget(t, root, map[string]string{"application/Loose.ts": "export function echo(value) {\n  return value;\n}\n"})
		diagnostics, err := ts_ast.TypeCheck(root, archLayers)
		if err != nil {
			t.Fatalf("type check: %v", err)
		}
		if len(diagnostics) != 1 || !strings.Contains(diagnostics[0], "TS7006") {
			t.Fatalf("expected an implicit any error under strict defaults, got:\n%s", strings.Join(diagnostics, "\n"))
		}

		writeTarget(t, root, map[string]string{"tsconfig.json": "{\"compilerOptions\": {\"strict\": false, \"noEmit\": true}}\n"})
		diagnostics, err = ts_ast.TypeCheck(root, archLayers)
		if err != nil {
			t.Fatalf("type check: %v", err)
		}
		if len(diagnostics) != 0 {
			t.Errorf("expected the non-strict tsconfig to allow implicit any, got:\n%s", strings.Join(diagnostics, "\n"))
		}
	})

	t.Run("Ignores a types package that is not installed", func(t *testing.T) {
		root := t.TempDir()
		writeTarget(t, root, map[string]string{
			"tsconfig.json":     "{\"compilerOptions\": {\"strict\": true, \"noEmit\": true, \"types\": [\"node\"]}}\n",
			"application/Ok.ts": "export const total: number = 10;\n",
		})
		diagnostics, err := ts_ast.TypeCheck(root, archLayers)
		if err != nil {
			t.Fatalf("type check: %v", err)
		}
		if len(diagnostics) != 0 {
			t.Errorf("expected the uninstalled types package to be ignored, got:\n%s", strings.Join(diagnostics, "\n"))
		}
	})
}

func TestImports(t *testing.T) {
	t.Run("Lists every module specifier a file depends on, in source order", func(t *testing.T) {
		root := t.TempDir()
		writeTarget(t, root, map[string]string{
			"domain/refunds/Refund.ts": "import { Money } from \"./Money.js\";\n" +
				"import type { PaymentReader } from \"../../adapters/PaymentReaderSQL.js\";\n" +
				"import \"./polyfill.js\";\n" +
				"// import { Ignored } from \"../../app/Commented.js\";\n" +
				"const note = \"import { NotReal } from '../../app/InString.js'\";\n" +
				"export { Rate } from \"../../application/Rate.js\";\n" +
				"export * from \"node:crypto\";\n" +
				"export async function load() {\n  return import(\"../../app/RefundsAPI.js\");\n}\n" +
				"const legacy = require(\"../../adapters/Legacy\");\n",
			"domain/refunds/Money.ts": "export type Money = number;\n",
		})
		refund := filepath.Join(root, "domain", "refunds", "Refund.ts")
		money := filepath.Join(root, "domain", "refunds", "Money.ts")
		got, err := ts_ast.Imports([]string{refund, money})
		if err != nil {
			t.Fatalf("Imports() error: %v", err)
		}
		want := map[string][]string{
			refund: {
				"./Money.js",
				"../../adapters/PaymentReaderSQL.js",
				"./polyfill.js",
				"../../application/Rate.js",
				"node:crypto",
				"../../app/RefundsAPI.js",
				"../../adapters/Legacy",
			},
			money: {},
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("Imports() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("Reports a file it cannot read", func(t *testing.T) {
		if _, err := ts_ast.Imports([]string{filepath.Join(t.TempDir(), "Missing.ts")}); err == nil {
			t.Error("expected an error for a missing file")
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
