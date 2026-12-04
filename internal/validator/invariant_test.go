// Copyright matttrach 2026

package validator_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

// testInputs declares one input of every supported contract type, plus one ("blob") that
// invariants can't use.
var testInputs = map[string]string{
	"amount":     "int",
	"rate":       "number",
	"currency":   "string",
	"payment_id": "uuid",
	"express":    "bool",
	"blob":       "bytes",
}

func newInvariantEnv(t *testing.T) *validator.InvariantEnv {
	t.Helper()
	env, err := validator.NewInvariantEnv(testInputs)
	if err != nil {
		t.Fatalf("NewInvariantEnv() error: %v", err)
	}
	return env
}

func lit(v any, typ ir.ValueType) ir.Expr { return ir.Expr{Op: ir.OpLiteral, Type: typ, Value: v} }
func input(name string, typ ir.ValueType) ir.Expr {
	return ir.Expr{Op: ir.OpInput, Type: typ, Value: name}
}
func node(op ir.Op, typ ir.ValueType, args ...ir.Expr) ir.Expr {
	return ir.Expr{Op: op, Type: typ, Args: args}
}

func TestInputType(t *testing.T) {
	testCases := []struct {
		contractType string
		want         ir.ValueType
		ok           bool
	}{
		{"string", ir.TypeString, true},
		{"uuid", ir.TypeString, true},
		{"int", ir.TypeInt, true},
		{"number", ir.TypeDouble, true},
		{"bool", ir.TypeBool, true},
		{"bytes", "", false},
		{"", "", false},
	}
	for _, tc := range testCases {
		t.Run(tc.contractType, func(t *testing.T) {
			got, ok := validator.InputType(tc.contractType)
			if got != tc.want || ok != tc.ok {
				t.Errorf("InputType(%q) = %q, %v; want %q, %v", tc.contractType, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestCompileInvariant(t *testing.T) {
	amount := input("amount", ir.TypeInt)
	rate := input("rate", ir.TypeDouble)
	currency := input("currency", ir.TypeString)
	paymentID := input("payment_id", ir.TypeString)
	express := input("express", ir.TypeBool)
	b := ir.TypeBool

	t.Run("Translates the supported subset", func(t *testing.T) {
		env := newInvariantEnv(t)
		testCases := []struct {
			expr string
			want ir.Expr
		}{
			{`amount > 0`, node(ir.OpGt, b, amount, lit(int64(0), ir.TypeInt))},
			{`amount > -1`, node(ir.OpGt, b, amount, lit(int64(-1), ir.TypeInt))},
			{`!express || rate >= 1.5`, node(ir.OpOr, b, node(ir.OpNot, b, express), node(ir.OpGe, b, rate, lit(1.5, ir.TypeDouble)))},
			{`express && amount <= 10`, node(ir.OpAnd, b, express, node(ir.OpLe, b, amount, lit(int64(10), ir.TypeInt)))},
			{`rate < 2.0`, node(ir.OpLt, b, rate, lit(2.0, ir.TypeDouble))},
			{`express == true`, node(ir.OpEq, b, express, lit(true, b))},
			{`currency != 'USD'`, node(ir.OpNe, b, currency, lit("USD", ir.TypeString))},
			{`express ? amount > 100 : amount > 0`, node(ir.OpCond, b, express,
				node(ir.OpGt, b, amount, lit(int64(100), ir.TypeInt)),
				node(ir.OpGt, b, amount, lit(int64(0), ir.TypeInt)))},
			{`(express ? amount : 0) >= 0`, node(ir.OpGe, b,
				node(ir.OpCond, ir.TypeInt, express, amount, lit(int64(0), ir.TypeInt)),
				lit(int64(0), ir.TypeInt))},
			{`currency in ['USD', 'EUR']`, node(ir.OpIn, b, currency, lit("USD", ir.TypeString), lit("EUR", ir.TypeString))},
			{`size(currency) == 3`, node(ir.OpEq, b, node(ir.OpSize, ir.TypeInt, currency), lit(int64(3), ir.TypeInt))},
			{`currency.size() == 3`, node(ir.OpEq, b, node(ir.OpSize, ir.TypeInt, currency), lit(int64(3), ir.TypeInt))},
			{`payment_id.startsWith('pay_')`, node(ir.OpStartsWith, b, paymentID, lit("pay_", ir.TypeString))},
			{`currency.endsWith('D')`, node(ir.OpEndsWith, b, currency, lit("D", ir.TypeString))},
			{`currency.contains('S')`, node(ir.OpContains, b, currency, lit("S", ir.TypeString))},
			{`-amount < 0`, node(ir.OpLt, b, node(ir.OpNeg, ir.TypeInt, amount), lit(int64(0), ir.TypeInt))},
			{`-rate < 0.0`, node(ir.OpLt, b, node(ir.OpNeg, ir.TypeDouble, rate), lit(0.0, ir.TypeDouble))},
			{`amount * 2 - 1 > 0`, node(ir.OpGt, b,
				node(ir.OpSub, ir.TypeInt, node(ir.OpMul, ir.TypeInt, amount, lit(int64(2), ir.TypeInt)), lit(int64(1), ir.TypeInt)),
				lit(int64(0), ir.TypeInt))},
			{`rate + 0.5 > 1.0`, node(ir.OpGt, b, node(ir.OpAdd, ir.TypeDouble, rate, lit(0.5, ir.TypeDouble)), lit(1.0, ir.TypeDouble))},
			{`currency + payment_id != ''`, node(ir.OpNe, b, node(ir.OpAdd, ir.TypeString, currency, paymentID), lit("", ir.TypeString))},
		}
		for _, tc := range testCases {
			t.Run(tc.expr, func(t *testing.T) {
				got, err := env.Compile(tc.expr)
				if err != nil {
					t.Fatalf("Compile(%q) error: %v", tc.expr, err)
				}
				if diff := cmp.Diff(tc.want, got); diff != "" {
					t.Errorf("Compile(%q) mismatch (-want +got):\n%s", tc.expr, diff)
				}
			})
		}
	})

	t.Run("Rejects invalid invariants and CEL outside the subset", func(t *testing.T) {
		env := newInvariantEnv(t)
		testCases := []struct {
			name string
			expr string
			want string
		}{
			{"empty", "", "empty"},
			{"a syntax error", "amount >", "Syntax error"},
			{"a non-bool result", "amount", "must return a bool, not int"},
			{"an input of an unsupported type", "blob == 'x'", "undeclared reference to 'blob'"},
			{"a mistyped comparison", "amount + 1.5 > 0.0", "no matching overload"},
			{"division", "amount / 2 > 0", "the / operator is not supported"},
			{"modulo", "amount % 2 == 0", "the % operator is not supported"},
			{"matches", "currency.matches('^[A-Z]+$')", "matches is not supported"},
			{"a conversion", "int(currency) > 0", "int is not supported"},
			{"a macro", "[1, 2].all(x, x > 0)", "macros"},
			{"indexing", "['USD'][0] == currency", "the [] operator is not supported"},
			{"string ordering", "currency < 'USD'", "ordering comparisons are only supported on int and double values"},
			{"bool ordering", "express > false", "ordering comparisons are only supported on int and double values"},
			{"a list outside in", "[amount] == [1]", "list literals are only supported as the right operand of in"},
			{"a map", "{'a': 1}.size() > 0", "maps are not supported"},
			{"an empty list", "amount in []", "not supported"},
			{"in over a non-literal list", "amount in ([1] + [2])", "list literals are only supported as the right operand of in"},
			{"uint", "1u < 2u", "type uint is not supported"},
			{"null", "null == null", "type null_type is not supported"},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := env.Compile(tc.expr)
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("Compile(%q) error = %v; want it to contain %q", tc.expr, err, tc.want)
				}
			})
		}
	})
}

func TestEvalInvariant(t *testing.T) {
	values := func(t *testing.T, env *validator.InvariantEnv, when map[string]string) map[string]any {
		t.Helper()
		v, err := env.Values(when)
		if err != nil {
			t.Fatalf("Values(%v) error: %v", when, err)
		}
		return v
	}

	t.Run("Evaluates an invariant against input values", func(t *testing.T) {
		env := newInvariantEnv(t)
		testCases := []struct {
			expr string
			when map[string]string
			want bool
		}{
			{`amount > 0`, map[string]string{"amount": "5"}, true},
			{`amount > 0`, map[string]string{"amount": "-5"}, false},
			{`amount > 0`, map[string]string{}, false},
			{`currency in ['USD', 'EUR']`, map[string]string{"currency": "EUR"}, true},
			{`currency in ['USD', 'EUR']`, map[string]string{"currency": "GBP"}, false},
			{`!express || rate >= 1.5`, map[string]string{"express": "true", "rate": "1.5"}, true},
			{`!express || rate >= 1.5`, map[string]string{"express": "true", "rate": "1.25"}, false},
			{`size(currency) == 3`, map[string]string{"currency": "€€€"}, true},
			{`payment_id.startsWith('pay_')`, map[string]string{"payment_id": "pay_01"}, true},
		}
		for _, tc := range testCases {
			t.Run(tc.expr, func(t *testing.T) {
				got, err := env.Eval(tc.expr, values(t, env, tc.when))
				if err != nil {
					t.Fatalf("Eval(%q) error: %v", tc.expr, err)
				}
				if got != tc.want {
					t.Errorf("Eval(%q, %v) = %v; want %v", tc.expr, tc.when, got, tc.want)
				}
			})
		}
	})

	t.Run("Reports evaluation errors", func(t *testing.T) {
		env := newInvariantEnv(t)
		_, err := env.Eval("amount * 2 > 0", values(t, env, map[string]string{"amount": "9223372036854775807"}))
		if err == nil || !strings.Contains(err.Error(), "overflow") {
			t.Errorf("Eval() error = %v; want an overflow error", err)
		}
	})
}

func TestInvariantValues(t *testing.T) {
	t.Run("Converts scenario values and zeroes missing inputs", func(t *testing.T) {
		env := newInvariantEnv(t)
		got, err := env.Values(map[string]string{
			"amount":   "-12",
			"rate":     "1.5",
			"currency": "USD",
			"express":  "true",
			"unknown":  "ignored",
			"blob":     "ignored",
		})
		if err != nil {
			t.Fatalf("Values() error: %v", err)
		}
		want := map[string]any{
			"amount":     int64(-12),
			"rate":       1.5,
			"currency":   "USD",
			"payment_id": "",
			"express":    true,
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("Values() mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("Rejects values that do not match the input type", func(t *testing.T) {
		env := newInvariantEnv(t)
		testCases := []struct {
			name string
			when map[string]string
			want string
		}{
			{"a non-integer int", map[string]string{"amount": "abc"}, `input amount: "abc" is not an int`},
			{"a fractional int", map[string]string{"amount": "1.5"}, `input amount: "1.5" is not an int`},
			{"a non-number", map[string]string{"rate": "fast"}, `input rate: "fast" is not a number`},
			{"an infinite number", map[string]string{"rate": "Inf"}, `input rate: "Inf" is not a number`},
			{"a non-bool", map[string]string{"express": "yes"}, `input express: "yes" is not a bool (true or false)`},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := env.Values(tc.when)
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("Values(%v) error = %v; want it to contain %q", tc.when, err, tc.want)
				}
			})
		}
	})
}

func TestValidateInvariantName(t *testing.T) {
	for _, name := range []string{"amount_positive", "currency2"} {
		if err := validator.ValidateInvariantName(name); err != nil {
			t.Errorf("ValidateInvariantName(%q) error: %v", name, err)
		}
	}
	for _, name := range []string{"AmountPositive", "amount-positive", "", "2fa"} {
		err := validator.ValidateInvariantName(name)
		if err == nil || !strings.Contains(err.Error(), "must be snake_case") {
			t.Errorf("ValidateInvariantName(%q) error = %v; want a snake_case error", name, err)
		}
	}
}

func TestValidateUseCaseInput(t *testing.T) {
	t.Run("Accepts inputs and invariants that generate distinct identifiers", func(t *testing.T) {
		inputs := map[string]string{"amount": "int", "payment_id": "uuid", "currency": "string"}
		if err := validator.ValidateUseCaseInput(inputs, []string{"amount_positive", "supported_currency"}); err != nil {
			t.Errorf("ValidateUseCaseInput() error: %v", err)
		}
	})

	t.Run("Rejects inputs and invariants that cannot be generated", func(t *testing.T) {
		testCases := []struct {
			name       string
			inputs     map[string]string
			invariants []string
			want       string
		}{
			{"an input that is not snake_case", map[string]string{"paymentId": "uuid"}, nil,
				`input "paymentId" must be snake_case, such as payment_id`},
			{"an input of an unsupported type", map[string]string{"blob": "bytes"}, nil,
				`input "blob" has type "bytes"; arch_use_case can only generate string, uuid, int, number and bool inputs`},
			{"inputs with the same Go name", map[string]string{"a_b1": "int", "a_b_1": "int"}, nil,
				`inputs "a_b1" and "a_b_1" both become AB1`},
			{"an invariant that is not snake_case", map[string]string{"amount": "int"}, []string{"Positive"},
				`invariant "Positive" must be snake_case`},
			{"an invariant named like an input", map[string]string{"amount": "int"}, []string{"amount"},
				`invariant "amount" and input "amount" both become Amount`},
			{"an invariant named validate", map[string]string{"amount": "int"}, []string{"validate"},
				`invariant "validate" collides with the generated Validate method`},
			{"an invariant named constructor", map[string]string{"amount": "int"}, []string{"constructor"},
				`invariant "constructor" collides with the TypeScript constructor`},
			{"invariants with the same Go name", map[string]string{"amount": "int"}, []string{"is_ok1", "is_ok_1"},
				`invariants "is_ok1" and "is_ok_1" both become IsOk1`},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				err := validator.ValidateUseCaseInput(tc.inputs, tc.invariants)
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("ValidateUseCaseInput() error = %v; want it to contain %q", err, tc.want)
				}
			})
		}
	})
}
