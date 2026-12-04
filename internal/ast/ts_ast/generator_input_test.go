// Copyright matttrach 2026

package ts_ast_test

import (
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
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

func TestGenerateUseCaseInput(t *testing.T) {
	t.Run("Adds a class with one property per input, without invariants", func(t *testing.T) {
		path := writeTS(t, "")
		if err := ts_ast.GenerateUseCaseInput(path, inputUseCase()); err != nil {
			t.Fatalf("generate: %v", err)
		}
		want := "/** IssueRefundInput holds the inputs of IssueRefund. */\n" +
			"export class IssueRefundInput {\n" +
			"    readonly amount: number;\n" +
			"    readonly express: boolean;\n" +
			"    readonly paymentId: string;\n" +
			"    readonly rate: number;\n" +
			"\n" +
			"    constructor(init: { amount: number; express: boolean; paymentId: string; rate: number }) {\n" +
			"        this.amount = init.amount;\n" +
			"        this.express = init.express;\n" +
			"        this.paymentId = init.paymentId;\n" +
			"        this.rate = init.rate;\n" +
			"    }\n" +
			"}\n"
		if got := readFile(t, path); got != want {
			t.Errorf("expected\n%s\ngot\n%s", want, got)
		}
	})

	t.Run("Adds a predicate per invariant and validate, beside other symbols", func(t *testing.T) {
		path := writeTS(t, "export class IssueRefund {}\n")
		uc := inputUseCase(
			ir.Invariant{Name: "amount_positive", CEL: "amount >\n  0", Expr: boolOp(ir.OpGt, input(ir.TypeInt, "amount"), lit(ir.TypeInt, int64(0)))},
			ir.Invariant{Name: "id_set", CEL: `payment_id != "*/"`, Expr: boolOp(ir.OpNe, input(ir.TypeString, "payment_id"), lit(ir.TypeString, "*/"))},
		)
		uc.Inputs = uc.Inputs[:1]
		if err := ts_ast.GenerateUseCaseInput(path, uc); err != nil {
			t.Fatalf("generate: %v", err)
		}
		want := "export class IssueRefund {}\n" +
			"\n" +
			"/** IssueRefundInput holds the inputs of IssueRefund. */\n" +
			"export class IssueRefundInput {\n" +
			"    readonly amount: number;\n" +
			"\n" +
			"    constructor(init: { amount: number }) {\n" +
			"        this.amount = init.amount;\n" +
			"    }\n" +
			"\n" +
			"    /** amountPositive reports whether the invariant amount_positive holds: amount > 0 */\n" +
			"    amountPositive(): boolean {\n" +
			"        return this.amount > 0;\n" +
			"    }\n" +
			"\n" +
			"    /** idSet reports whether the invariant id_set holds: payment_id != \"*\\/\" */\n" +
			"    idSet(): boolean {\n" +
			"        return this.paymentId !== \"*/\";\n" +
			"    }\n" +
			"\n" +
			"    /** validate throws an Error for the first invariant, in name order, that does not hold. */\n" +
			"    validate(): void {\n" +
			"        if (!this.amountPositive()) {\n" +
			"            throw new Error(\"invariant amount_positive does not hold\");\n" +
			"        }\n" +
			"        if (!this.idSet()) {\n" +
			"            throw new Error(\"invariant id_set does not hold\");\n" +
			"        }\n" +
			"    }\n" +
			"}\n"
		if got := readFile(t, path); got != want {
			t.Errorf("expected\n%s\ngot\n%s", want, got)
		}
		removed, empty, err := ts_ast.RemoveSymbol(path, "IssueRefundInput")
		if err != nil || !removed || empty {
			t.Fatalf("expected removed and not empty, got removed=%v empty=%v err=%v", removed, empty, err)
		}
		if got := readFile(t, path); got != "export class IssueRefund {}\n" {
			t.Errorf("expected only IssueRefund to remain, got:\n%s", got)
		}
	})

	t.Run("Renders expressions", func(t *testing.T) {
		a, b, c := input(ir.TypeBool, "express"), boolOp(ir.OpGt, input(ir.TypeInt, "amount"), lit(ir.TypeInt, int64(1))), input(ir.TypeBool, "express")
		amount, one, two := input(ir.TypeInt, "amount"), lit(ir.TypeInt, int64(1)), lit(ir.TypeInt, int64(2))
		rate := ir.Expr{Op: ir.OpInput, Type: ir.TypeDouble, Value: "rate"}
		id := input(ir.TypeString, "payment_id")
		testCases := []struct {
			name string
			expr ir.Expr
			want string
		}{
			{"or of and needs no parens", boolOp(ir.OpOr, boolOp(ir.OpAnd, a, b), c), "this.express && this.amount > 1 || this.express"},
			{"and of or needs parens", boolOp(ir.OpAnd, boolOp(ir.OpOr, a, b), c), "(this.express || this.amount > 1) && this.express"},
			{"right-nested and needs no parens", boolOp(ir.OpAnd, a, boolOp(ir.OpAnd, b, c)), "this.express && this.amount > 1 && this.express"},
			{"left-nested subtraction", boolOp(ir.OpGt, intOp(ir.OpSub, intOp(ir.OpSub, amount, one), two), one), "this.amount - 1 - 2 > 1"},
			{"right-nested subtraction", boolOp(ir.OpGt, intOp(ir.OpSub, amount, intOp(ir.OpSub, one, two)), one), "this.amount - (1 - 2) > 1"},
			{"sum times", boolOp(ir.OpGt, intOp(ir.OpMul, intOp(ir.OpAdd, amount, one), two), one), "(this.amount + 1) * 2 > 1"},
			{"times plus", boolOp(ir.OpGt, intOp(ir.OpAdd, intOp(ir.OpMul, amount, one), two), one), "this.amount * 1 + 2 > 1"},
			{"negative literal", boolOp(ir.OpGt, intOp(ir.OpSub, amount, lit(ir.TypeInt, int64(-1))), one), "this.amount - -1 > 1"},
			{"negated negative literal", boolOp(ir.OpGt, intOp(ir.OpNeg, lit(ir.TypeInt, int64(-1))), one), "-(-1) > 1"},
			{"negated negation", boolOp(ir.OpGt, intOp(ir.OpNeg, intOp(ir.OpNeg, amount)), one), "-(-this.amount) > 1"},
			{"negated sum", boolOp(ir.OpGt, intOp(ir.OpNeg, intOp(ir.OpAdd, amount, one)), one), "-(this.amount + 1) > 1"},
			{"not of a comparison", boolOp(ir.OpNot, b), "!(this.amount > 1)"},
			{"not of not", boolOp(ir.OpNot, boolOp(ir.OpNot, a)), "!!this.express"},
			// Equality binds looser than a relation in TypeScript, unlike Go.
			{"equality of relations", boolOp(ir.OpEq, b, boolOp(ir.OpLt, amount, two)), "this.amount > 1 === this.amount < 2"},
			{"equality of equalities", boolOp(ir.OpEq, a, boolOp(ir.OpNe, amount, two)), "this.express === (this.amount !== 2)"},
			{"bool literal", lit(ir.TypeBool, true), "true"},
			{"double literals", boolOp(ir.OpOr, boolOp(ir.OpLe, op(ir.OpMul, ir.TypeDouble, rate, lit(ir.TypeDouble, 1.0)), lit(ir.TypeDouble, 2.5)), boolOp(ir.OpGe, rate, lit(ir.TypeDouble, 1e21))), "this.rate * 1 <= 2.5 || this.rate >= 1e+21"},
			{"string literals are quoted", boolOp(ir.OpEq, op(ir.OpAdd, ir.TypeString, id, lit(ir.TypeString, "a\"b\n<")), lit(ir.TypeString, "é")), `this.paymentId + "a\"b\n<" === "é"`},
			{"size counts code points", boolOp(ir.OpLe, intOp(ir.OpSize, id), two), "[...this.paymentId].length <= 2"},
			{"startsWith", boolOp(ir.OpStartsWith, id, lit(ir.TypeString, "p")), `this.paymentId.startsWith("p")`},
			{"endsWith", boolOp(ir.OpEndsWith, id, lit(ir.TypeString, "p")), `this.paymentId.endsWith("p")`},
			{"contains", boolOp(ir.OpContains, id, lit(ir.TypeString, "p")), `this.paymentId.includes("p")`},
			{"method of a sum", boolOp(ir.OpContains, op(ir.OpAdd, ir.TypeString, id, lit(ir.TypeString, "q")), lit(ir.TypeString, "p")), `(this.paymentId + "q").includes("p")`},
			{"in", boolOp(ir.OpIn, id, lit(ir.TypeString, "a"), lit(ir.TypeString, "b")), `["a", "b"].includes(this.paymentId)`},
			{"conditional", boolOp(ir.OpGt, intOp(ir.OpCond, a, one, two), one), "(this.express ? 1 : 2) > 1"},
			{"nested conditional", intOp(ir.OpCond, boolOp(ir.OpCond, a, b, c), a, boolOp(ir.OpOr, a, c)), "(this.express ? this.amount > 1 : this.express) ? this.express : this.express || this.express"},
		}
		// One class holds every case, so the type check runs once.
		var invariants []ir.Invariant
		for i, tc := range testCases {
			invariants = append(invariants, ir.Invariant{Name: "check_" + string(rune('a'+i)), CEL: tc.name, Expr: tc.expr})
		}
		root := t.TempDir()
		path := filepath.Join(root, "application", "IssueRefund.ts")
		writeTarget(t, root, map[string]string{"application/IssueRefund.ts": ""})
		if err := ts_ast.GenerateUseCaseInput(path, inputUseCase(invariants...)); err != nil {
			t.Fatalf("generate: %v", err)
		}
		src := readFile(t, path)
		for i, tc := range testCases {
			want := "check" + strings.ToUpper(string(rune('a'+i))) + "(): boolean {\n        return " + tc.want + ";\n"
			if !strings.Contains(src, want) {
				t.Errorf("%s: expected\n%s\ngot\n%s", tc.name, want, src)
			}
		}
		assertTypeChecks(t, root)
	})

	t.Run("Reports an unknown operation", func(t *testing.T) {
		path := writeTS(t, "")
		err := ts_ast.GenerateUseCaseInput(path, inputUseCase(ir.Invariant{Name: "check", Expr: ir.Expr{Op: "bogus"}}))
		if err == nil || !strings.Contains(err.Error(), `unsupported invariant operation "bogus"`) {
			t.Errorf("expected an unsupported operation error, got %v", err)
		}
	})
}

// assertTypeChecks fails on any type error in the target's arch layers.
func assertTypeChecks(t *testing.T, root string) {
	t.Helper()
	diagnostics, err := ts_ast.TypeCheck(root, archLayers)
	if err != nil {
		t.Fatalf("type check: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Errorf("expected no diagnostics, got:\n%s", strings.Join(diagnostics, "\n"))
	}
}

func TestGenerateUseCaseInputTest(t *testing.T) {
	uc := inputUseCase(
		ir.Invariant{Name: "amount_positive", CEL: "amount > 0", Expr: boolOp(ir.OpGt, input(ir.TypeInt, "amount"), lit(ir.TypeInt, int64(0)))},
		ir.Invariant{Name: "express_set", CEL: "express", Expr: input(ir.TypeBool, "express")},
	)
	uc.InvariantCases = []ir.InvariantCase{
		{
			Scenario: "happy",
			Values:   map[string]any{"amount": int64(5), "express": true, "payment_id": `p"1`, "rate": 0.5},
			Holds:    map[string]bool{"amount_positive": true, "express_set": true},
		},
		{
			Scenario: "zero amount",
			Values:   map[string]any{"express": true},
			Holds:    map[string]bool{"amount_positive": false, "express_set": true},
		},
	}

	t.Run("Adds a describe block that imports the class", func(t *testing.T) {
		path := writeTS(t, "describe(\"IssueRefund\", () => {\n});\n")
		if err := ts_ast.GenerateUseCaseInputTest(path, uc); err != nil {
			t.Fatalf("generate: %v", err)
		}
		want := "import { IssueRefundInput } from \"./IssueRefund.ts\";\n" +
			"\n" +
			"describe(\"IssueRefund\", () => {\n});\n" +
			"\n" +
			"describe(\"IssueRefundInput\", () => {\n" +
			"    it(\"happy\", () => {\n" +
			"        const input = new IssueRefundInput({ amount: 5, express: true, paymentId: \"p\\\"1\", rate: 0.5 });\n" +
			"        if (!input.amountPositive()) {\n" +
			"            throw new Error(\"expected invariant amount_positive to hold\");\n" +
			"        }\n" +
			"        if (!input.expressSet()) {\n" +
			"            throw new Error(\"expected invariant express_set to hold\");\n" +
			"        }\n" +
			"        let failed = false;\n" +
			"        try {\n" +
			"            input.validate();\n" +
			"        } catch {\n" +
			"            failed = true;\n" +
			"        }\n" +
			"        if (failed) {\n" +
			"            throw new Error(\"expected validate to succeed\");\n" +
			"        }\n" +
			"    });\n" +
			"    it(\"zero amount\", () => {\n" +
			"        const input = new IssueRefundInput({ amount: 0, express: true, paymentId: \"\", rate: 0 });\n" +
			"        if (input.amountPositive()) {\n" +
			"            throw new Error(\"expected invariant amount_positive not to hold\");\n" +
			"        }\n" +
			"        if (!input.expressSet()) {\n" +
			"            throw new Error(\"expected invariant express_set to hold\");\n" +
			"        }\n" +
			"        let failed = false;\n" +
			"        try {\n" +
			"            input.validate();\n" +
			"        } catch {\n" +
			"            failed = true;\n" +
			"        }\n" +
			"        if (!failed) {\n" +
			"            throw new Error(\"expected validate to fail\");\n" +
			"        }\n" +
			"    });\n" +
			"});\n"
		if got := readFile(t, path); got != want {
			t.Errorf("expected\n%s\ngot\n%s", want, got)
		}
	})

	t.Run("Removing the block prunes the import", func(t *testing.T) {
		path := writeTS(t, "describe(\"IssueRefund\", () => {\n});\n")
		if err := ts_ast.GenerateUseCaseInputTest(path, uc); err != nil {
			t.Fatalf("generate: %v", err)
		}
		removed, empty, err := ts_ast.RemoveSymbol(path, "IssueRefundInput")
		if err != nil || !removed || empty {
			t.Fatalf("expected removed and not empty, got removed=%v empty=%v err=%v", removed, empty, err)
		}
		if got := readFile(t, path); got != "describe(\"IssueRefund\", () => {\n});\n" {
			t.Errorf("expected only the IssueRefund block to remain, got:\n%s", got)
		}
	})
}

// TestUseCaseInputAgreesWithCEL compiles invariants covering every supported operation, evaluates
// them with CEL on each scenario, and runs the generated TypeScript spec, which fails if any
// generated predicate disagrees with CEL.
func TestUseCaseInputAgreesWithCEL(t *testing.T) {
	contract := map[string]string{"amount": "int", "rate": "number", "express": "bool", "payment_id": "uuid", "note": "string"}
	invariants := map[string]string{
		"amount_positive":  "amount > 0",
		"arithmetic":       "(amount + 1) * 2 - 3 >= -amount",
		"rate_bounds":      "rate >= 0.5 && rate < 10.0 || rate == -1.0",
		"express_or_small": "express ? amount < 100 : amount <= 10",
		"id_prefix":        `payment_id.startsWith("pay_") && !payment_id.endsWith("_x")`,
		"id_contains":      `payment_id.contains("_") || size(payment_id) == 0`,
		"note_short":       "size(note) <= 2",
		"concat":           `payment_id + "-" + note != "-"`,
		"note_in":          `note in ["é😀", "ok", ""]`,
		"amount_in":        "amount in [1, 5, -2]",
		"not_not":          "!(amount != 5) || amount - -1 > 0",
		"neg_neg":          "-(-amount) == amount",
		"bool_eq":          "(amount > 1) == express",
		"rate_math":        "-rate * 2.0 + 1.5 != -1.5",
	}
	scenarios := []struct {
		id   string
		when map[string]string
	}{
		{"happy", map[string]string{"amount": "5", "rate": "1.5", "express": "true", "payment_id": "pay_1", "note": "é😀"}},
		{"zero", nil},
		{"big", map[string]string{"amount": "200", "rate": "-1", "express": "false", "payment_id": "pay_x_x", "note": "long note"}},
		{"negative", map[string]string{"amount": "-2", "rate": "10", "express": "true", "payment_id": "abc", "note": "ok"}},
	}

	env, err := validator.NewInvariantEnv(contract)
	if err != nil {
		t.Fatalf("env: %v", err)
	}
	uc := &ir.UseCase{Name: "IssueRefund", Domain: "refunds"}
	for name, typ := range contract {
		vt, _ := validator.InputType(typ)
		uc.Inputs = append(uc.Inputs, ir.Input{Name: name, Type: vt})
	}
	sort.Slice(uc.Inputs, func(i, j int) bool { return uc.Inputs[i].Name < uc.Inputs[j].Name })
	for name, cel := range invariants {
		expr, err := env.Compile(cel)
		if err != nil {
			t.Fatalf("compile %s: %v", name, err)
		}
		uc.Invariants = append(uc.Invariants, ir.Invariant{Name: name, CEL: cel, Expr: expr})
	}
	sort.Slice(uc.Invariants, func(i, j int) bool { return uc.Invariants[i].Name < uc.Invariants[j].Name })
	held, failed := map[string]bool{}, map[string]bool{}
	for _, s := range scenarios {
		values, err := env.Values(s.when)
		if err != nil {
			t.Fatalf("values %s: %v", s.id, err)
		}
		c := ir.InvariantCase{Scenario: s.id, Values: values, Holds: map[string]bool{}}
		for name, cel := range invariants {
			holds, err := env.Eval(cel, values)
			if err != nil {
				t.Fatalf("eval %s on %s: %v", name, s.id, err)
			}
			c.Holds[name] = holds
			if holds {
				held[name] = true
			} else {
				failed[name] = true
			}
		}
		uc.InvariantCases = append(uc.InvariantCases, c)
	}
	// Each invariant should be seen both holding and failing, except the identity.
	for name := range invariants {
		if name != "neg_neg" && (!held[name] || !failed[name]) {
			t.Errorf("invariant %s: held=%v failed=%v; pick scenarios that exercise both", name, held[name], failed[name])
		}
	}

	generate := func(t *testing.T, uc *ir.UseCase) string {
		t.Helper()
		root := t.TempDir()
		writeTarget(t, root, map[string]string{
			"package.json":      `{"type": "module"}`,
			"test/globals.ts":   "import { describe, it } from \"node:test\";\nObject.assign(globalThis, { describe, it });\n",
			"application/.keep": "",
		})
		application := filepath.Join(root, "application")
		if err := ts_ast.GenerateUseCaseInput(filepath.Join(application, "IssueRefund.ts"), uc); err != nil {
			t.Fatalf("generate input: %v", err)
		}
		if err := ts_ast.GenerateUseCaseInputTest(filepath.Join(application, "IssueRefund.spec.ts"), uc); err != nil {
			t.Fatalf("generate input test: %v", err)
		}
		return root
	}
	runSpec := func(t *testing.T, root string) (string, error) {
		t.Helper()
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
			"--test-reporter=tap", "--test", "application/IssueRefund.spec.ts")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	t.Run("The generated spec passes", func(t *testing.T) {
		root := generate(t, uc)
		assertTypeChecks(t, root)
		out, err := runSpec(t, root)
		if err != nil || !strings.Contains(out, "# pass 4") || !strings.Contains(out, "# fail 0") {
			t.Errorf("expected 4 passing tests, got err=%v:\n%s\n%s", err, out, readFile(t, filepath.Join(root, "application", "IssueRefund.ts")))
		}
	})

	t.Run("A wrong expectation fails the spec", func(t *testing.T) {
		wrong := *uc
		wrong.InvariantCases = []ir.InvariantCase{uc.InvariantCases[0]}
		wrong.InvariantCases[0].Holds = map[string]bool{}
		for name, holds := range uc.InvariantCases[0].Holds {
			wrong.InvariantCases[0].Holds[name] = holds
		}
		wrong.InvariantCases[0].Holds["amount_positive"] = !wrong.InvariantCases[0].Holds["amount_positive"]
		out, err := runSpec(t, generate(t, &wrong))
		if err == nil || !strings.Contains(out, "expected invariant amount_positive") {
			t.Errorf("expected the spec to fail on amount_positive, got err=%v:\n%s", err, out)
		}
	})
}
