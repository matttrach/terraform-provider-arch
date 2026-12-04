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

// Expression builders for the tests.
func lit(t ir.ValueType, v any) ir.Expr         { return ir.Expr{Op: ir.OpLiteral, Type: t, Value: v} }
func input(t ir.ValueType, name string) ir.Expr { return ir.Expr{Op: ir.OpInput, Type: t, Value: name} }
func op(o ir.Op, t ir.ValueType, args ...ir.Expr) ir.Expr {
	return ir.Expr{Op: o, Type: t, Args: args}
}
func boolOp(o ir.Op, args ...ir.Expr) ir.Expr { return op(o, ir.TypeBool, args...) }
func intOp(o ir.Op, args ...ir.Expr) ir.Expr  { return op(o, ir.TypeInt, args...) }

// inputUseCase is a use case whose inputs cover every value type.
func inputUseCase(invariants ...ir.Invariant) *ir.UseCase {
	return &ir.UseCase{
		Name:   "IssueRefund",
		Domain: "refunds",
		Inputs: []ir.Input{
			{Name: "amount", Type: ir.TypeInt},
			{Name: "express", Type: ir.TypeBool},
			{Name: "payment_id", Type: ir.TypeString},
			{Name: "rate", Type: ir.TypeDouble},
		},
		Invariants: invariants,
	}
}

func generateInput(t *testing.T, uc *ir.UseCase) string {
	t.Helper()
	editor, err := go_ast.ParseSource([]byte("package application\n"))
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}
	if err := editor.GenerateUseCaseInput(uc); err != nil {
		t.Fatalf("GenerateUseCaseInput() error = %v", err)
	}
	out, err := editor.Bytes()
	if err != nil {
		t.Fatalf("failed to restore: %v", err)
	}
	typeCheck(t, "application", map[string]string{"input.go": string(out)})
	return normalize(out)
}

// stdImporter imports standard library packages from source. It is shared, because it caches
// the packages it imports.
var stdImporter = importer.ForCompiler(token.NewFileSet(), "source", nil)

// typeCheck type-checks the files as one package that only imports the standard library.
func typeCheck(t *testing.T, pkg string, files map[string]string) {
	t.Helper()
	fset := token.NewFileSet()
	var parsed []*ast.File
	for name, src := range files {
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatalf("failed to parse generated %s: %v\n%s", name, err, src)
		}
		parsed = append(parsed, f)
	}
	conf := types.Config{Importer: stdImporter}
	if _, err := conf.Check(pkg, fset, parsed, nil); err != nil {
		t.Fatalf("generated code does not type-check: %v\n%v", err, files)
	}
}

func TestEditor_GenerateUseCaseInput(t *testing.T) {
	t.Run("generates a struct with one field per input, without invariants", func(t *testing.T) {
		got := generateInput(t, inputUseCase())
		want := "package application " +
			"// IssueRefundInput holds the inputs of IssueRefund. " +
			"type IssueRefundInput struct { Amount int64 Express bool PaymentID string Rate float64 }"
		if got != want {
			t.Errorf("expected\n%s\ngot\n%s", want, got)
		}
	})

	t.Run("generates a predicate per invariant and Validate", func(t *testing.T) {
		got := generateInput(t, inputUseCase(
			ir.Invariant{Name: "amount_positive", CEL: "amount >\n  0", Expr: boolOp(ir.OpGt, input(ir.TypeInt, "amount"), lit(ir.TypeInt, int64(0)))},
			ir.Invariant{Name: "id_set", CEL: `payment_id != ""`, Expr: boolOp(ir.OpNe, input(ir.TypeString, "payment_id"), lit(ir.TypeString, ""))},
		))
		want := "package application import \"errors\" " +
			"// IssueRefundInput holds the inputs of IssueRefund. " +
			"type IssueRefundInput struct { Amount int64 Express bool PaymentID string Rate float64 } " +
			"// AmountPositive reports whether the invariant amount_positive holds: amount > 0 " +
			"func (in IssueRefundInput) AmountPositive() bool { return in.Amount > 0 } " +
			"// IDSet reports whether the invariant id_set holds: payment_id != \"\" " +
			"func (in IssueRefundInput) IDSet() bool { return in.PaymentID != \"\" } " +
			"// Validate returns an error for the first invariant, in name order, that does not hold. " +
			"func (in IssueRefundInput) Validate() error { " +
			"if !in.AmountPositive() { return errors.New(\"invariant amount_positive does not hold\") } " +
			"if !in.IDSet() { return errors.New(\"invariant id_set does not hold\") } " +
			"return nil }"
		if got != want {
			t.Errorf("expected\n%s\ngot\n%s", want, got)
		}
	})

	t.Run("the struct and its methods are one symbol", func(t *testing.T) {
		editor, err := go_ast.ParseSource([]byte("package application\n"))
		if err != nil {
			t.Fatalf("failed to parse: %v", err)
		}
		if err := editor.GenerateUseCaseInput(inputUseCase(ir.Invariant{
			Name: "has_prefix",
			CEL:  `payment_id.startsWith("pay_")`,
			Expr: boolOp(ir.OpStartsWith, input(ir.TypeString, "payment_id"), lit(ir.TypeString, "pay_")),
		})); err != nil {
			t.Fatalf("GenerateUseCaseInput() error = %v", err)
		}
		if !editor.RemoveSymbol("IssueRefundInput") {
			t.Fatalf("expected IssueRefundInput to be removed")
		}
		out, err := editor.Bytes()
		if err != nil {
			t.Fatalf("failed to restore: %v", err)
		}
		if got := normalize(out); got != "package application" {
			t.Errorf("expected only the package clause to remain, got %q", got)
		}
	})

	t.Run("renders expressions", func(t *testing.T) {
		a, b, c := input(ir.TypeBool, "express"), boolOp(ir.OpGt, input(ir.TypeInt, "amount"), lit(ir.TypeInt, int64(1))), input(ir.TypeBool, "express")
		amount, one, two := input(ir.TypeInt, "amount"), lit(ir.TypeInt, int64(1)), lit(ir.TypeInt, int64(2))
		testCases := []struct {
			name    string
			expr    ir.Expr
			want    string
			imports []string
		}{
			{"or of and needs no parens", boolOp(ir.OpOr, boolOp(ir.OpAnd, a, b), c), "in.Express && in.Amount > 1 || in.Express", nil},
			{"and of or needs parens", boolOp(ir.OpAnd, boolOp(ir.OpOr, a, b), c), "(in.Express || in.Amount > 1) && in.Express", nil},
			{"right-nested and needs no parens", boolOp(ir.OpAnd, a, boolOp(ir.OpAnd, b, c)), "in.Express && in.Amount > 1 && in.Express", nil},
			{"right-nested or needs no parens", boolOp(ir.OpOr, a, boolOp(ir.OpOr, b, c)), "in.Express || in.Amount > 1 || in.Express", nil},
			// go/printer drops the spaces around the operators that bind tighter than a comparison.
			{"left-nested subtraction", boolOp(ir.OpGt, intOp(ir.OpSub, intOp(ir.OpSub, amount, one), two), one), "in.Amount-1-2 > 1", nil},
			{"right-nested subtraction", boolOp(ir.OpGt, intOp(ir.OpSub, amount, intOp(ir.OpSub, one, two)), one), "in.Amount-(1-2) > 1", nil},
			{"sum times", boolOp(ir.OpGt, intOp(ir.OpMul, intOp(ir.OpAdd, amount, one), two), one), "(in.Amount+1)*2 > 1", nil},
			{"times plus", boolOp(ir.OpGt, intOp(ir.OpAdd, intOp(ir.OpMul, amount, one), two), one), "in.Amount*1+2 > 1", nil},
			{"negative literal", boolOp(ir.OpGt, intOp(ir.OpSub, amount, lit(ir.TypeInt, int64(-1))), one), "in.Amount - -1 > 1", nil},
			{"negated negative literal", boolOp(ir.OpGt, intOp(ir.OpNeg, lit(ir.TypeInt, int64(-1))), one), "-(-1) > 1", nil},
			{"negated input", boolOp(ir.OpGt, intOp(ir.OpNeg, amount), one), "-in.Amount > 1", nil},
			{"negated sum", boolOp(ir.OpGt, intOp(ir.OpNeg, intOp(ir.OpAdd, amount, one)), one), "-(in.Amount + 1) > 1", nil},
			{"not of a comparison", boolOp(ir.OpNot, b), "!(in.Amount > 1)", nil},
			{"not of not", boolOp(ir.OpNot, boolOp(ir.OpNot, a)), "!!in.Express", nil},
			{"equality of comparisons", boolOp(ir.OpEq, b, boolOp(ir.OpLt, amount, two)), "in.Amount > 1 == (in.Amount < 2)", nil},
			{"bool literal", lit(ir.TypeBool, true), "true", nil},
			{
				"double literals keep a decimal point",
				boolOp(ir.OpOr,
					boolOp(ir.OpLe, op(ir.OpMul, ir.TypeDouble, ir.Expr{Op: ir.OpInput, Type: ir.TypeDouble, Value: "rate"}, lit(ir.TypeDouble, 1.0)), lit(ir.TypeDouble, 2.5)),
					boolOp(ir.OpGe, ir.Expr{Op: ir.OpInput, Type: ir.TypeDouble, Value: "rate"}, lit(ir.TypeDouble, 1e21))),
				"in.Rate*1.0 <= 2.5 || in.Rate >= 1e+21",
				nil,
			},
			{"string literals are quoted", boolOp(ir.OpEq, op(ir.OpAdd, ir.TypeString, input(ir.TypeString, "payment_id"), lit(ir.TypeString, "a\"b\n")), lit(ir.TypeString, "é")), `in.PaymentID+"a\"b\n" == "é"`, nil},
			{"size counts code points", boolOp(ir.OpLe, intOp(ir.OpSize, input(ir.TypeString, "payment_id")), two), "int64(utf8.RuneCountInString(in.PaymentID)) <= 2", []string{`"unicode/utf8"`}},
			{"startsWith", boolOp(ir.OpStartsWith, input(ir.TypeString, "payment_id"), lit(ir.TypeString, "p")), `strings.HasPrefix(in.PaymentID, "p")`, []string{`"strings"`}},
			{"endsWith", boolOp(ir.OpEndsWith, input(ir.TypeString, "payment_id"), lit(ir.TypeString, "p")), `strings.HasSuffix(in.PaymentID, "p")`, []string{`"strings"`}},
			{"contains", boolOp(ir.OpContains, input(ir.TypeString, "payment_id"), lit(ir.TypeString, "p")), `strings.Contains(in.PaymentID, "p")`, []string{`"strings"`}},
			{"in", boolOp(ir.OpIn, input(ir.TypeString, "payment_id"), lit(ir.TypeString, "a"), lit(ir.TypeString, "b")), `slices.Contains([]string{"a", "b"}, in.PaymentID)`, []string{`"slices"`}},
			{"in over ints", boolOp(ir.OpIn, amount, one, two), `slices.Contains([]int64{1, 2}, in.Amount)`, []string{`"slices"`}},
			{
				"conditional",
				boolOp(ir.OpGt, intOp(ir.OpCond, a, one, two), one),
				"func() int64 { if in.Express { return 1 } return 2 }() > 1",
				nil,
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				got := generateInput(t, inputUseCase(ir.Invariant{Name: "check", CEL: "check", Expr: tc.expr}))
				want := "func (in IssueRefundInput) Check() bool { return " + tc.want + " }"
				if !strings.Contains(got, want) {
					t.Errorf("expected\n%s\ngot\n%s", want, got)
				}
				for _, imp := range tc.imports {
					if !strings.Contains(got, imp) {
						t.Errorf("expected import %s, got\n%s", imp, got)
					}
				}
			})
		}
	})
}

func TestEditor_GenerateUseCaseInputTest(t *testing.T) {
	uc := inputUseCase(
		ir.Invariant{Name: "amount_positive", CEL: "amount > 0", Expr: boolOp(ir.OpGt, input(ir.TypeInt, "amount"), lit(ir.TypeInt, int64(0)))},
		ir.Invariant{Name: "express", CEL: "express", Expr: input(ir.TypeBool, "express")},
	)
	uc.InvariantCases = []ir.InvariantCase{
		{
			Scenario: "happy",
			Values:   map[string]any{"amount": int64(5), "express": true, "payment_id": `p"1`, "rate": 0.5},
			Holds:    map[string]bool{"amount_positive": true, "express": true},
		},
		{
			Scenario: "zero amount",
			Values:   map[string]any{"amount": int64(0), "express": true, "payment_id": "", "rate": 2.0},
			Holds:    map[string]bool{"amount_positive": false, "express": true},
		},
	}
	editor, err := go_ast.ParseSource([]byte("package application_test\n"))
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}
	if err := editor.GenerateUseCaseInputTest(uc, "github.com/acme/shop"); err != nil {
		t.Fatalf("GenerateUseCaseInputTest() error = %v", err)
	}
	out, err := editor.Bytes()
	if err != nil {
		t.Fatalf("failed to restore: %v", err)
	}
	got := normalize(out)
	want := `package application_test import ( "github.com/acme/shop/application" "testing" ) ` +
		`// TestIssueRefundInput checks that each invariant gives the result CEL gives for each scenario's inputs. ` +
		`func TestIssueRefundInput(t *testing.T) { ` +
		`t.Run("happy", func(t *testing.T) { ` +
		`in := application.IssueRefundInput{ Amount: 5, Express: true, PaymentID: "p\"1", Rate: 0.5, } ` +
		`if !in.AmountPositive() { t.Error("expected invariant amount_positive to hold") } ` +
		`if !in.Express() { t.Error("expected invariant express to hold") } ` +
		`if err := in.Validate(); err != nil { t.Errorf("expected Validate to succeed, got %v", err) } }) ` +
		`t.Run("zero amount", func(t *testing.T) { ` +
		`in := application.IssueRefundInput{ Amount: 0, Express: true, PaymentID: "", Rate: 2.0, } ` +
		`if in.AmountPositive() { t.Error("expected invariant amount_positive not to hold") } ` +
		`if !in.Express() { t.Error("expected invariant express to hold") } ` +
		`if err := in.Validate(); err == nil { t.Error("expected Validate to fail") } }) }`
	if got != want {
		t.Errorf("expected\n%s\ngot\n%s", want, got)
	}
	if _, _, found, err := go_ast.LocateSymbol(out, "TestIssueRefundInput"); err != nil || !found {
		t.Errorf("expected TestIssueRefundInput to be locatable, got found=%v err=%v", found, err)
	}
}
