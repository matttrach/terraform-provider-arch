// Copyright matttrach 2026

package go_ast_test

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/go_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// normalize collapses all whitespace so assertions are independent of gofmt alignment.
func normalize(b []byte) string {
	return strings.Join(strings.Fields(string(b)), " ")
}

func TestEditor_GeneratePort(t *testing.T) {
	editor, err := go_ast.ParseSource([]byte("package refunds\n"))
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}
	if err := editor.GeneratePort(ir.Port{Name: "PaymentReader", Domain: "refunds"}); err != nil {
		t.Fatalf("failed to generate: %v", err)
	}
	out, err := editor.Bytes()
	if err != nil {
		t.Fatalf("failed to restore: %v", err)
	}

	got := normalize(out)
	if want := "package refunds // PaymentReader is a port of the refunds domain. type PaymentReader interface{}"; got != want {
		t.Errorf("expected %q, got %q", want, got)
	}
	if _, _, found, err := go_ast.LocateSymbol(out, "PaymentReader"); err != nil || !found {
		t.Errorf("expected PaymentReader to be locatable, got found=%v err=%v", found, err)
	}
}

func generateUseCase(t *testing.T, uc *ir.UseCase, modulePath string) string {
	t.Helper()
	editor, err := go_ast.ParseSource([]byte("package application\n"))
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}
	if err := editor.GenerateUseCase(uc, modulePath); err != nil {
		t.Fatal(err)
	}
	out, err := editor.Bytes()
	if err != nil {
		t.Fatalf("failed to restore: %v", err)
	}
	return normalize(out)
}

func TestEditor_GenerateUseCase(t *testing.T) {
	t.Run("imports the domain package from the module path", func(t *testing.T) {
		got := generateUseCase(t, &ir.UseCase{
			Name:   "IssueRefund",
			Domain: "billing",
			Dependencies: map[string]ir.Dependency{
				"Payments": {Port: "PaymentReader", Method: "GetPayment"},
			},
		}, "github.com/acme/shop")

		wantImport := `billing "github.com/acme/shop/domain/billing"`
		if !strings.Contains(got, wantImport) {
			t.Errorf("expected import %s, got:\n%s", wantImport, got)
		}
		wantStruct := "type IssueRefund struct { Payments billing.PaymentReader }"
		if !strings.Contains(got, wantStruct) {
			t.Errorf("expected struct %q, got:\n%s", wantStruct, got)
		}
		if strings.Contains(got, "example.com/mytarget") {
			t.Errorf("unexpected hard-coded module path, got:\n%s", got)
		}
	})

	t.Run("orders dependency fields by name", func(t *testing.T) {
		uc := &ir.UseCase{
			Name:   "IssueRefund",
			Domain: "refunds",
			Dependencies: map[string]ir.Dependency{
				"Payments": {Port: "PaymentReader"},
				"Accounts": {Port: "AccountReader"},
				"Ledger":   {Port: "LedgerWriter"},
			},
		}
		want := "type IssueRefund struct { Accounts refunds.AccountReader Ledger refunds.LedgerWriter Payments refunds.PaymentReader }"
		// Map iteration order is randomized; repeat to catch non-determinism.
		for i := 0; i < 10; i++ {
			if got := generateUseCase(t, uc, "example.com/m"); !strings.Contains(got, want) {
				t.Fatalf("expected struct %q, got:\n%s", want, got)
			}
		}
	})

	t.Run("adds no import without dependencies", func(t *testing.T) {
		got := generateUseCase(t, &ir.UseCase{Name: "IssueRefund", Domain: "refunds"}, "github.com/acme/shop")

		if strings.Contains(got, "import") {
			t.Errorf("expected no import, got:\n%s", got)
		}
		if !strings.Contains(got, "type IssueRefund struct{}") {
			t.Errorf("expected empty struct IssueRefund, got:\n%s", got)
		}
		wantCtor := "func NewIssueRefund() *IssueRefund { return &IssueRefund{} }"
		if !strings.Contains(got, wantCtor) {
			t.Errorf("expected constructor %q, got:\n%s", wantCtor, got)
		}
	})

	t.Run("adds a constructor taking the dependencies in field order", func(t *testing.T) {
		uc := &ir.UseCase{
			Name:   "IssueRefund",
			Domain: "refunds",
			Dependencies: map[string]ir.Dependency{
				"payments": {Port: "PaymentReader"},
				"ledger":   {Port: "LedgerWriter"},
			},
		}
		want := "// NewIssueRefund builds IssueRefund from its dependencies. " +
			"func NewIssueRefund(ledger refunds.LedgerWriter, payments refunds.PaymentReader) *IssueRefund " +
			"{ return &IssueRefund{ ledger: ledger, payments: payments, } }"
		for i := 0; i < 10; i++ {
			if got := generateUseCase(t, uc, "example.com/m"); !strings.Contains(got, want) {
				t.Fatalf("expected constructor %q, got:\n%s", want, got)
			}
		}
	})

	t.Run("the constructor is a separate symbol", func(t *testing.T) {
		editor, err := go_ast.ParseSource([]byte("package application\n"))
		if err != nil {
			t.Fatalf("failed to parse: %v", err)
		}
		if err := editor.GenerateUseCase(&ir.UseCase{
			Name:         "IssueRefund",
			Domain:       "refunds",
			Dependencies: map[string]ir.Dependency{"payments": {Port: "PaymentReader"}},
		}, "example.com/m"); err != nil {
			t.Fatalf("failed to generate: %v", err)
		}
		out, err := editor.Bytes()
		if err != nil {
			t.Fatalf("failed to restore: %v", err)
		}

		lines := strings.Split(string(out), "\n")
		span := func(symbol string) string {
			start, end, found, err := go_ast.LocateSymbol(out, symbol)
			if err != nil || !found {
				t.Fatalf("expected %s to be locatable, got found=%v err=%v", symbol, found, err)
			}
			return strings.Join(lines[start-1:end], "\n")
		}
		if s := span("IssueRefund"); strings.Contains(s, "func NewIssueRefund") {
			t.Errorf("expected the struct span to exclude the constructor, got:\n%s", s)
		}
		if s := span("NewIssueRefund"); !strings.HasPrefix(s, "// NewIssueRefund") || strings.Contains(s, "type IssueRefund") {
			t.Errorf("expected the constructor span to hold only the constructor and its doc, got:\n%s", s)
		}
	})
}

func TestEditor_GenerateAdapter(t *testing.T) {
	editor, err := go_ast.ParseSource([]byte("package adapters\n"))
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}
	if err := editor.GenerateAdapter(ir.Adapter{Name: "PaymentReaderSQL", Port: "PaymentReader", Domain: "refunds", Type: "sql"}, "github.com/acme/shop"); err != nil {
		t.Fatalf("failed to generate: %v", err)
	}
	out, err := editor.Bytes()
	if err != nil {
		t.Fatalf("failed to restore: %v", err)
	}

	got := normalize(out)
	for _, want := range []string{
		`refunds "github.com/acme/shop/domain/refunds"`,
		"// PaymentReaderSQL is the sql adapter for refunds.PaymentReader. type PaymentReaderSQL struct { refunds.UnimplementedPaymentReader }",
		"var _ refunds.PaymentReader = (*PaymentReaderSQL)(nil)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q, got:\n%s", want, got)
		}
	}

	start, end, found, err := go_ast.LocateSymbol(out, "PaymentReaderSQL")
	if err != nil || !found {
		t.Fatalf("expected PaymentReaderSQL to be locatable, got found=%v err=%v", found, err)
	}
	lines := strings.Split(string(out), "\n")
	if span := strings.Join(lines[start-1:end], "\n"); !strings.Contains(span, "(*PaymentReaderSQL)(nil)") {
		t.Errorf("expected the located span to include the assertion, got:\n%s", span)
	}
}

func generateCompositionRoot(t *testing.T, root ir.CompositionRoot) []byte {
	t.Helper()
	editor, err := go_ast.ParseSource([]byte("package main\n"))
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}
	editor.GenerateCompositionRoot(root, "github.com/acme/shop")
	out, err := editor.Bytes()
	if err != nil {
		t.Fatalf("failed to restore: %v", err)
	}
	return out
}

func TestEditor_GenerateCompositionRoot(t *testing.T) {
	t.Run("wires adapters into use case constructors", func(t *testing.T) {
		root := ir.CompositionRoot{
			Name: "RefundsAPI",
			UseCases: []ir.UseCaseWiring{
				{Name: "ListRefunds"},
				{Name: "IssueRefund", Bindings: map[string]string{
					"payments": "PaymentReaderSQL",
					"ledger":   "LedgerWriterSQL",
				}},
			},
		}
		// Map iteration order is randomized; repeat to catch non-determinism.
		for i := 0; i < 10; i++ {
			got := normalize(generateCompositionRoot(t, root))
			for _, want := range []string{
				`"github.com/acme/shop/adapters"`,
				`"github.com/acme/shop/application"`,
				"// RefundsAPI holds the wired use cases. " +
					"type RefundsAPI struct { ListRefunds *application.ListRefunds IssueRefund *application.IssueRefund }",
				"// NewRefundsAPI wires concrete adapters into the use cases. " +
					"func NewRefundsAPI() *RefundsAPI { return &RefundsAPI{ " +
					"ListRefunds: application.NewListRefunds(), " +
					"IssueRefund: application.NewIssueRefund(&adapters.LedgerWriterSQL{}, &adapters.PaymentReaderSQL{}), } }",
				"func main() { _ = NewRefundsAPI() }",
			} {
				if !strings.Contains(got, want) {
					t.Fatalf("expected %q, got:\n%s", want, got)
				}
			}
		}
	})

	t.Run("imports only the packages it uses", func(t *testing.T) {
		got := normalize(generateCompositionRoot(t, ir.CompositionRoot{
			Name:     "RefundsAPI",
			UseCases: []ir.UseCaseWiring{{Name: "ListRefunds"}},
		}))
		if strings.Contains(got, "/adapters") {
			t.Errorf("expected no adapters import without bindings, got:\n%s", got)
		}
		if !strings.Contains(got, `"github.com/acme/shop/application"`) {
			t.Errorf("expected the application import, got:\n%s", got)
		}

		got = normalize(generateCompositionRoot(t, ir.CompositionRoot{Name: "RefundsAPI"}))
		if strings.Contains(got, "import") {
			t.Errorf("expected no imports without use cases, got:\n%s", got)
		}
		for _, want := range []string{
			"type RefundsAPI struct{}",
			"func NewRefundsAPI() *RefundsAPI { return &RefundsAPI{} }",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("expected %q, got:\n%s", want, got)
			}
		}
	})

	t.Run("each declaration is a separate symbol", func(t *testing.T) {
		out := generateCompositionRoot(t, ir.CompositionRoot{
			Name:     "RefundsAPI",
			UseCases: []ir.UseCaseWiring{{Name: "IssueRefund", Bindings: map[string]string{"payments": "PaymentReaderSQL"}}},
		})
		lines := strings.Split(string(out), "\n")
		span := func(symbol string) string {
			start, end, found, err := go_ast.LocateSymbol(out, symbol)
			if err != nil || !found {
				t.Fatalf("expected %s to be locatable, got found=%v err=%v", symbol, found, err)
			}
			return strings.Join(lines[start-1:end], "\n")
		}
		if s := span("RefundsAPI"); !strings.Contains(s, "type RefundsAPI struct") || strings.Contains(s, "func ") {
			t.Errorf("expected the struct span to hold only the struct, got:\n%s", s)
		}
		if s := span("NewRefundsAPI"); !strings.HasPrefix(s, "// NewRefundsAPI") || strings.Contains(s, "func main") {
			t.Errorf("expected the constructor span to hold only the constructor and its doc, got:\n%s", s)
		}
		if s := span("main"); !strings.HasPrefix(s, "func main()") {
			t.Errorf("expected the main span to hold only main, got:\n%s", s)
		}
	})
}

func generateUseCaseTest(t *testing.T, scenarios []ir.Scenario) []byte {
	t.Helper()
	editor, err := go_ast.ParseSource([]byte("package application\n"))
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}
	editor.GenerateUseCaseTest(&ir.UseCase{Name: "IssueRefund", Domain: "refunds"}, scenarios)
	out, err := editor.Bytes()
	if err != nil {
		t.Fatalf("failed to restore: %v", err)
	}
	return out
}

func TestEditor_GenerateUseCaseTest(t *testing.T) {
	t.Run("orders scenario fields by key", func(t *testing.T) {
		scenarios := []ir.Scenario{{
			ID:    "happy",
			Given: map[string]string{"payment": "settled", "account": "open", "currency": "usd", "amount": "10"},
			Then:  map[string]string{"status": "ok", "refund": "issued", "event": "sent"},
		}}
		first := string(generateUseCaseTest(t, scenarios))
		// Map iteration order is randomized; repeat to catch non-determinism.
		for i := 0; i < 20; i++ {
			if got := string(generateUseCaseTest(t, scenarios)); got != first {
				t.Fatalf("expected identical output on every run, got:\n%s\nthen:\n%s", first, got)
			}
		}
		got := normalize([]byte(first))
		want := `given := struct { Account string Amount string Currency string Payment string }`
		if !strings.Contains(got, want) {
			t.Errorf("expected %q, got:\n%s", want, got)
		}
		if a, b := strings.Index(got, "then.Event"), strings.Index(got, "then.Status"); a < 0 || b < 0 || a > b {
			t.Errorf("expected then assertions in key order, got:\n%s", got)
		}
	})

	t.Run("escapes values and maps keys to valid identifiers", func(t *testing.T) {
		out := generateUseCaseTest(t, []ir.Scenario{{
			ID: `quote " and \ backslash`,
			When: map[string]string{
				"note":       "say \"hi\"\n\\path",
				"user-name":  "a",
				"user_name":  "b",
				"2fa":        "c",
				"!!":         "d",
				"unicode_ok": "café",
			},
		}})
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x_test.go", out, 0)
		if err != nil {
			t.Fatalf("expected valid Go, got %v:\n%s", err, out)
		}
		conf := types.Config{Importer: importer.Default()}
		if _, err := conf.Check("application", fset, []*ast.File{f}, nil); err != nil {
			t.Fatalf("expected the generated test to type-check, got %v:\n%s", err, out)
		}
		got := normalize(out)
		for _, want := range []string{
			`t.Run("quote \" and \\ backslash"`,
			`Note: "say \"hi\"\n\\path"`,
			`UserName: "a"`,
			`UserName2: "b"`,
			`F2fa: "c"`,
			`F: "d"`,
			`UnicodeOk: "café"`,
		} {
			if !strings.Contains(got, want) {
				t.Errorf("expected %q, got:\n%s", want, got)
			}
		}
	})
}
