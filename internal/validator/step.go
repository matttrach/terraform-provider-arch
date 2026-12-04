// Copyright matttrach 2026

package validator

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/google/cel-go/cel"
	celast "github.com/google/cel-go/common/ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// StepEnv compiles the expressions of a use case's steps and result: CEL over the contract inputs
// and the results of earlier steps. A value of any type can be passed whole by naming it alone;
// only string, int, double and bool values can be used in a CEL expression.
type StepEnv struct {
	inputs map[string]ir.ValueType
	vars   map[string]ir.ValueType
	env    *cel.Env
}

// identifier matches an expression that is only a name.
var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// NewStepEnv declares the inputs (name to contract type, see InputType) and the step results
// (name to value type). Step results shadow inputs of the same name; callers reject such names.
func NewStepEnv(inputs map[string]string, vars map[string]ir.ValueType) (*StepEnv, error) {
	declared := make(map[string]ir.ValueType, len(inputs))
	for name, contractType := range inputs {
		if t, ok := InputType(contractType); ok {
			declared[name] = t
		}
	}
	scalars := make(map[string]ir.ValueType, len(declared)+len(vars))
	for name, t := range declared {
		scalars[name] = t
	}
	for name, t := range vars {
		delete(scalars, name)
		if t.Scalar() {
			scalars[name] = t
		}
	}
	opts := make([]cel.EnvOption, 0, len(scalars))
	for _, name := range sortedKeys(scalars) {
		opts = append(opts, cel.Variable(name, celType(scalars[name])))
	}
	env, err := cel.NewEnv(opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to create CEL env: %w", err)
	}
	return &StepEnv{inputs: declared, vars: vars, env: env}, nil
}

// Compile compiles an expression of any type. A bare name refers to a step result or an input
// of any type; anything else is CEL, which must return a string, int, double or bool.
func (e *StepEnv) Compile(expr string) (ir.Expr, error) {
	name := strings.TrimSpace(expr)
	if identifier.MatchString(name) {
		if t, ok := e.vars[name]; ok {
			return ir.Expr{Op: ir.OpVar, Type: t, Value: name}, nil
		}
		if t, ok := e.inputs[name]; ok {
			return ir.Expr{Op: ir.OpInput, Type: t, Value: name}, nil
		}
	}
	if name == "" {
		return ir.Expr{}, fmt.Errorf("CEL expression is empty")
	}
	ast, issues := e.env.Compile(expr)
	if issues != nil && issues.Err() != nil {
		err := fmt.Errorf("failed to compile CEL expression: %w", issues.Err())
		for _, v := range sortedKeys(e.vars) {
			if !e.vars[v].Scalar() && strings.Contains(issues.Err().Error(), "'"+v+"'") {
				return ir.Expr{}, fmt.Errorf("%w; %s is a %s, which can only be passed whole, by naming it alone", err, v, e.vars[v])
			}
		}
		return ir.Expr{}, err
	}
	scalarVars := make(map[string]ir.ValueType, len(e.vars))
	for name, t := range e.vars {
		if t.Scalar() {
			scalarVars[name] = t
		}
	}
	native := ast.NativeRep()
	t := &translator{ast: native, inputs: e.inputs, vars: scalarVars}
	if native.Expr().Kind() == celast.MapKind {
		return t.stringMap(native.Expr())
	}
	return t.expr(native.Expr())
}

// stringMap translates a map literal with string literal keys and string values, such as
// {'photo_id': key, 'source': 'upload'}, into an OpMap of type map(string). Only a whole
// expression can be a map literal.
func (t *translator) stringMap(e celast.Expr) (ir.Expr, error) {
	m := e.AsMap()
	args := make([]ir.Expr, 0, 2*m.Size())
	seen := make(map[string]bool, m.Size())
	for _, entry := range m.Entries() {
		me := entry.AsMapEntry()
		if me.IsOptional() {
			return ir.Expr{}, fmt.Errorf("optional map entries are not supported")
		}
		key := me.Key()
		if key.Kind() != celast.LiteralKind {
			return ir.Expr{}, fmt.Errorf("map keys must be string literals")
		}
		k, ok := key.AsLiteral().Value().(string)
		if !ok {
			return ir.Expr{}, fmt.Errorf("map keys must be string literals")
		}
		if seen[k] {
			return ir.Expr{}, fmt.Errorf("map key %q is repeated", k)
		}
		seen[k] = true
		value, err := t.expr(me.Value())
		if err != nil {
			return ir.Expr{}, fmt.Errorf("map value %q: %w", k, err)
		}
		if value.Type != ir.TypeString {
			return ir.Expr{}, fmt.Errorf("map value %q must be a string, not %s", k, value.Type)
		}
		args = append(args, ir.Expr{Op: ir.OpLiteral, Type: ir.TypeString, Value: k}, value)
	}
	return ir.Expr{Op: ir.OpMap, Type: ir.TypeStringMap, Args: args}, nil
}

// CompileBool compiles a condition, which must return a bool.
func (e *StepEnv) CompileBool(expr string) (ir.Expr, error) {
	out, err := e.Compile(expr)
	if err != nil {
		return ir.Expr{}, err
	}
	if out.Type != ir.TypeBool {
		return ir.Expr{}, fmt.Errorf("the condition must return a bool, not %s", out.Type)
	}
	return out, nil
}

// OutputType parses the type of a contract output: the field type syntax (see ir.ParseFieldType),
// where uuid also means string and number means double, as for inputs.
func OutputType(contractType string) (ir.FieldType, error) {
	switch strings.TrimSpace(contractType) {
	case "uuid":
		return ir.FieldType{Kind: ir.KindString}, nil
	case "number":
		return ir.FieldType{Kind: ir.KindDouble}, nil
	}
	return ir.ParseFieldType(contractType)
}
