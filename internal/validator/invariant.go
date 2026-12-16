// Copyright matttrach 2026

package validator

import (
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/google/cel-go/cel"
	celast "github.com/google/cel-go/common/ast"
	"github.com/google/cel-go/common/operators"
	"github.com/google/cel-go/common/overloads"
	"github.com/google/cel-go/common/types"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// inputTypes maps the contract input types that invariants can use to their value type.
var inputTypes = map[string]ir.ValueType{
	"string": ir.TypeString,
	"uuid":   ir.TypeString,
	"int":    ir.TypeInt,
	"number": ir.TypeDouble,
	"bool":   ir.TypeBool,
}

// InputType returns the value type of a contract input type, and false for a type that
// invariants can't use and arch_use_case can't generate.
func InputType(contractType string) (ir.ValueType, bool) {
	t, ok := inputTypes[contractType]
	return t, ok
}

// InvariantEnv compiles and evaluates domain invariants: CEL expressions over a contract's inputs.
type InvariantEnv struct {
	env *cel.Env
	// inputs holds the type of each input declared as a CEL variable.
	inputs map[string]ir.ValueType
}

// NewInvariantEnv declares one CEL variable for each input (name to contract type) whose type
// InputType knows. Inputs of other types are left out, so an invariant that uses one fails to compile.
func NewInvariantEnv(inputs map[string]string) (*InvariantEnv, error) {
	declared := make(map[string]ir.ValueType)
	for name, contractType := range inputs {
		t, ok := InputType(contractType)
		if !ok {
			continue
		}
		declared[name] = t
	}
	return newInvariantEnv(declared)
}

// NewConstraintEnv declares one CEL variable for each field an entity's constraints can use (see
// ir.ConstraintInputs). Constraints compile and evaluate like invariants.
func NewConstraintEnv(entity ir.Entity) (*InvariantEnv, error) {
	return newInvariantEnv(ir.ConstraintInputs(entity))
}

func newInvariantEnv(declared map[string]ir.ValueType) (*InvariantEnv, error) {
	opts := make([]cel.EnvOption, 0, len(declared))
	for _, name := range sortedKeys(declared) {
		opts = append(opts, cel.Variable(name, celType(declared[name])))
	}
	env, err := cel.NewEnv(opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to create CEL env: %w", err)
	}
	return &InvariantEnv{env: env, inputs: declared}, nil
}

func sortedKeys(m map[string]ir.ValueType) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func celType(t ir.ValueType) *cel.Type {
	switch t {
	case ir.TypeInt:
		return cel.IntType
	case ir.TypeDouble:
		return cel.DoubleType
	case ir.TypeBool:
		return cel.BoolType
	default:
		return cel.StringType
	}
}

// Compile type-checks an invariant, which must return a bool, and translates it into a
// language-neutral expression. CEL outside the supported subset is rejected.
func (e *InvariantEnv) Compile(expr string) (ir.Expr, error) {
	ast, err := e.check(expr)
	if err != nil {
		return ir.Expr{}, err
	}
	native := ast.NativeRep()
	return (&translator{ast: native, inputs: e.inputs}).expr(native.Expr())
}

// Eval reports whether an invariant holds for the values, which must hold a value for every
// declared input (see Values).
func (e *InvariantEnv) Eval(expr string, values map[string]any) (bool, error) {
	ast, err := e.check(expr)
	if err != nil {
		return false, err
	}
	prg, err := e.env.Program(ast)
	if err != nil {
		return false, fmt.Errorf("failed to create CEL program: %w", err)
	}
	out, _, err := prg.Eval(values)
	if err != nil {
		return false, fmt.Errorf("failed to evaluate CEL expression: %w", err)
	}
	result, ok := out.Value().(bool)
	if !ok {
		// Unreachable: check rejects expressions that don't return a bool.
		return false, fmt.Errorf("CEL expression did not return a boolean")
	}
	return result, nil
}

// Values converts a scenario's string values into typed values for every declared input: a
// string, int64, float64 or bool. Inputs the scenario does not set get their zero value, and
// keys that are not declared inputs are ignored.
func (e *InvariantEnv) Values(when map[string]string) (map[string]any, error) {
	names := make([]string, 0, len(e.inputs))
	for name := range e.inputs {
		names = append(names, name)
	}
	sort.Strings(names)

	values := make(map[string]any, len(names))
	for _, name := range names {
		s, set := when[name]
		v, err := convert(e.inputs[name], s, set)
		if err != nil {
			return nil, fmt.Errorf("input %s: %w", name, err)
		}
		values[name] = v
	}
	return values, nil
}

// ParseValue converts a scenario's string value into a value of the scalar type t: a string,
// int64, float64 or bool.
func ParseValue(t ir.ValueType, s string) (any, error) {
	return convert(t, s, true)
}

func convert(t ir.ValueType, s string, set bool) (any, error) {
	switch t {
	case ir.TypeInt:
		if !set {
			return int64(0), nil
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%q is not an int", s)
		}
		return n, nil
	case ir.TypeDouble:
		if !set {
			return 0.0, nil
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return nil, fmt.Errorf("%q is not a number", s)
		}
		return f, nil
	case ir.TypeBool:
		switch {
		case !set:
			return false, nil
		case s == "true":
			return true, nil
		case s == "false":
			return false, nil
		}
		return nil, fmt.Errorf("%q is not a bool (true or false)", s)
	default:
		return s, nil
	}
}

// check parses and type-checks an invariant.
func (e *InvariantEnv) check(expr string) (*cel.Ast, error) {
	return compileBool(e.env, expr)
}

// ValidateInvariantName checks that an invariant name is snake_case, so it can name generated methods.
func ValidateInvariantName(name string) error {
	if !ir.IsSnakeCase(name) {
		return fmt.Errorf("invariant %q must be snake_case, such as amount_positive", name)
	}
	return nil
}

// ValidateUseCaseInput checks that a use case's <Name>Input type can be generated from its
// inputs (name to contract type) and invariant names: every name is snake_case, every input has a
// type InputType knows, and no two generated identifiers collide in Go or TypeScript.
func ValidateUseCaseInput(inputs map[string]string, invariants []string) error {
	inputNames := make([]string, 0, len(inputs))
	for name := range inputs {
		inputNames = append(inputNames, name)
	}
	sort.Strings(inputNames)
	invariantNames := append([]string(nil), invariants...)
	sort.Strings(invariantNames)

	for _, name := range inputNames {
		if !ir.IsSnakeCase(name) {
			return fmt.Errorf("input %q must be snake_case, such as payment_id", name)
		}
		if _, ok := InputType(inputs[name]); !ok {
			return fmt.Errorf("input %q has type %q; arch_use_case can only generate string, uuid, int, number and bool inputs",
				name, inputs[name])
		}
	}
	for _, name := range invariantNames {
		if err := ValidateInvariantName(name); err != nil {
			return err
		}
		if ir.GoName(name) == "Validate" {
			return fmt.Errorf("invariant %q collides with the generated Validate method", name)
		}
		if ir.TSName(name) == "constructor" {
			return fmt.Errorf("invariant %q collides with the TypeScript constructor", name)
		}
	}

	// Inputs become fields and invariants become methods of the same type, so all of their
	// names must differ, in both languages.
	type owner struct{ kind, name string }
	for _, lang := range []struct {
		label string
		ident func(string) string
	}{
		{"", ir.GoName},
		{" in TypeScript", ir.TSName},
	} {
		seen := make(map[string]owner)
		claim := func(o owner) error {
			id := lang.ident(o.name)
			if prev, ok := seen[id]; ok {
				if prev.kind == o.kind {
					return fmt.Errorf("%ss %q and %q both become %s%s", o.kind, prev.name, o.name, id, lang.label)
				}
				return fmt.Errorf("%s %q and %s %q both become %s%s", o.kind, o.name, prev.kind, prev.name, id, lang.label)
			}
			seen[id] = o
			return nil
		}
		for _, name := range inputNames {
			if err := claim(owner{"input", name}); err != nil {
				return err
			}
		}
		for _, name := range invariantNames {
			if err := claim(owner{"invariant", name}); err != nil {
				return err
			}
		}
	}
	return nil
}

// translator turns a checked CEL AST into an ir.Expr.
type translator struct {
	ast    *celast.AST
	inputs map[string]ir.ValueType
	// vars holds the type of each step result the expression can use; they become OpVar.
	vars map[string]ir.ValueType
}

// unaryOps and binaryOps map the CEL overloads in the supported subset to their operation.
var unaryOps = map[string]ir.Op{
	overloads.LogicalNot:     ir.OpNot,
	overloads.NegateInt64:    ir.OpNeg,
	overloads.NegateDouble:   ir.OpNeg,
	overloads.SizeString:     ir.OpSize,
	overloads.SizeStringInst: ir.OpSize,
	overloads.SizeList:       ir.OpSize,
	overloads.SizeListInst:   ir.OpSize,
	overloadJoin:             ir.OpJoin,
}

var binaryOps = map[string]ir.Op{
	overloads.LogicalAnd:          ir.OpAnd,
	overloads.LogicalOr:           ir.OpOr,
	overloads.Equals:              ir.OpEq,
	overloads.NotEquals:           ir.OpNe,
	overloads.LessInt64:           ir.OpLt,
	overloads.LessDouble:          ir.OpLt,
	overloads.LessEqualsInt64:     ir.OpLe,
	overloads.LessEqualsDouble:    ir.OpLe,
	overloads.GreaterInt64:        ir.OpGt,
	overloads.GreaterDouble:       ir.OpGt,
	overloads.GreaterEqualsInt64:  ir.OpGe,
	overloads.GreaterEqualsDouble: ir.OpGe,
	overloads.AddInt64:            ir.OpAdd,
	overloads.AddDouble:           ir.OpAdd,
	overloads.AddString:           ir.OpAdd,
	overloads.SubtractInt64:       ir.OpSub,
	overloads.SubtractDouble:      ir.OpSub,
	overloads.MultiplyInt64:       ir.OpMul,
	overloads.MultiplyDouble:      ir.OpMul,
	overloads.StartsWithString:    ir.OpStartsWith,
	overloads.EndsWithString:      ir.OpEndsWith,
	overloads.ContainsString:      ir.OpContains,
	overloadJoinString:            ir.OpJoin,
}

// unsupportedOperators are rejected before their operands, because their CEL semantics
// (errors on division by zero, out-of-range indexes) differ from Go and TypeScript.
var unsupportedOperators = map[string]string{
	operators.Divide:    "/",
	operators.Modulo:    "%",
	operators.Index:     "[]",
	operators.OptIndex:  "[?]",
	operators.OptSelect: "?.",
}

var orderingOperators = map[string]bool{
	operators.Less:          true,
	operators.LessEquals:    true,
	operators.Greater:       true,
	operators.GreaterEquals: true,
}

func (t *translator) expr(e celast.Expr) (ir.Expr, error) {
	switch e.Kind() {
	case celast.ListKind:
		return ir.Expr{}, fmt.Errorf("list literals are only supported as the right operand of in")
	case celast.MapKind:
		return ir.Expr{}, fmt.Errorf("maps are not supported in invariants")
	case celast.StructKind:
		return ir.Expr{}, fmt.Errorf("messages are not supported in invariants")
	case celast.SelectKind:
		// A presenter declares its entity's fields as qualified variables, such as photo.title,
		// which the checker resolves to the variable. Invariants declare none.
		if ref, ok := t.ast.ReferenceMap()[e.ID()]; ok && ref.Name != "" {
			if typ, ok := t.inputs[ref.Name]; ok {
				return ir.Expr{Op: ir.OpInput, Type: typ, Value: ref.Name}, nil
			}
		}
		return ir.Expr{}, fmt.Errorf("field selection and has() are not supported in invariants")
	case celast.ComprehensionKind:
		return ir.Expr{}, fmt.Errorf("macros such as all, exists, exists_one, map and filter are not supported in invariants")
	case celast.LiteralKind:
		return t.literal(e)
	case celast.IdentKind:
		return t.ident(e)
	case celast.CallKind:
		return t.call(e)
	}
	return ir.Expr{}, fmt.Errorf("unsupported CEL expression")
}

// valueType returns the checked type of e, which must be one of the supported value types.
func (t *translator) valueType(e celast.Expr) (ir.ValueType, error) {
	typ := t.ast.GetType(e.ID())
	switch typ.Kind() {
	case types.BoolKind:
		return ir.TypeBool, nil
	case types.IntKind:
		return ir.TypeInt, nil
	case types.DoubleKind:
		return ir.TypeDouble, nil
	case types.StringKind:
		return ir.TypeString, nil
	}
	return "", fmt.Errorf("type %s is not supported in invariants", typ)
}

func (t *translator) literal(e celast.Expr) (ir.Expr, error) {
	typ, err := t.valueType(e)
	if err != nil {
		return ir.Expr{}, err
	}
	switch v := e.AsLiteral().Value().(type) {
	case bool, int64, float64, string:
		return ir.Expr{Op: ir.OpLiteral, Type: typ, Value: v}, nil
	}
	// Unreachable: valueType only accepts the types above.
	return ir.Expr{}, fmt.Errorf("unsupported literal")
}

func (t *translator) ident(e celast.Expr) (ir.Expr, error) {
	name := e.AsIdent()
	if typ, ok := t.vars[name]; ok {
		return ir.Expr{Op: ir.OpVar, Type: typ, Value: name}, nil
	}
	typ, ok := t.inputs[name]
	if !ok {
		return ir.Expr{}, fmt.Errorf("identifier %s is not supported in invariants", name)
	}
	return ir.Expr{Op: ir.OpInput, Type: typ, Value: name}, nil
}

func (t *translator) call(e celast.Expr) (ir.Expr, error) {
	call := e.AsCall()
	fn := call.FunctionName()
	if symbol, ok := unsupportedOperators[fn]; ok {
		return ir.Expr{}, fmt.Errorf("the %s operator is not supported in invariants", symbol)
	}
	typ, err := t.valueType(e)
	if err != nil {
		return ir.Expr{}, err
	}

	operands := call.Args()
	if call.IsMemberFunction() {
		operands = append([]celast.Expr{call.Target()}, operands...)
	}

	ids := t.ast.GetOverloadIDs(e.ID())
	overload := ""
	if len(ids) == 1 {
		overload = ids[0]
	}

	if overload == overloads.InList {
		return t.in(typ, operands)
	}

	args := make([]ir.Expr, 0, len(operands))
	for _, operand := range operands {
		arg, err := t.expr(operand)
		if err != nil {
			return ir.Expr{}, err
		}
		args = append(args, arg)
	}

	var op ir.Op
	var ok bool
	switch {
	case overload == overloads.Conditional:
		op, ok = ir.OpCond, len(args) == 3
	case len(args) == 1:
		op, ok = unaryOps[overload]
	case len(args) == 2:
		op, ok = binaryOps[overload]
	}
	if !ok {
		if orderingOperators[fn] {
			return ir.Expr{}, fmt.Errorf("ordering comparisons are only supported on int and double values")
		}
		if symbol, isOperator := operators.FindReverse(fn); isOperator && symbol != "" {
			return ir.Expr{}, fmt.Errorf("the %s operator is not supported on these values in invariants", symbol)
		}
		return ir.Expr{}, fmt.Errorf("function %s is not supported in invariants", fn)
	}
	for _, arg := range args {
		// Only presenters declare lists, and only join and size take them.
		if arg.Type == ir.TypeStringList && op != ir.OpJoin && op != ir.OpSize {
			return ir.Expr{}, fmt.Errorf("lists are only supported as the receiver of join or the argument of size")
		}
	}
	if op == ir.OpJoin && len(args) == 1 {
		args = append(args, ir.Expr{Op: ir.OpLiteral, Type: ir.TypeString, Value: ""})
	}
	if (op == ir.OpEq || op == ir.OpNe) && args[0].Type != args[1].Type {
		// Unreachable without dyn values: the checker only allows equality between the same types.
		return ir.Expr{}, fmt.Errorf("equality is only supported between values of the same type")
	}
	return ir.Expr{Op: op, Type: typ, Args: args}, nil
}

// in translates `x in [a, b, ...]`. The list must be a non-empty literal whose elements have x's type.
func (t *translator) in(typ ir.ValueType, operands []celast.Expr) (ir.Expr, error) {
	if len(operands) != 2 || operands[1].Kind() != celast.ListKind {
		return ir.Expr{}, fmt.Errorf("list literals are only supported as the right operand of in")
	}
	elem, err := t.expr(operands[0])
	if err != nil {
		return ir.Expr{}, err
	}
	list := operands[1].AsList()
	if list.Size() == 0 {
		return ir.Expr{}, fmt.Errorf("in over an empty list is not supported in invariants")
	}
	if len(list.OptionalIndices()) > 0 {
		return ir.Expr{}, fmt.Errorf("optional list elements are not supported in invariants")
	}
	args := []ir.Expr{elem}
	for _, item := range list.Elements() {
		arg, err := t.expr(item)
		if err != nil {
			return ir.Expr{}, err
		}
		if arg.Type != elem.Type {
			return ir.Expr{}, fmt.Errorf("every element of the list must have the type of the left operand of in (%s)", elem.Type)
		}
		args = append(args, arg)
	}
	return ir.Expr{Op: ir.OpIn, Type: typ, Args: args}, nil
}
