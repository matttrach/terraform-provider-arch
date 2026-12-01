// Copyright (c) HashiCorp, Inc.

package validator

import (
	"fmt"

	"github.com/google/cel-go/cel"
)

// Validator evaluates CEL expressions for domain constraints and invariants.
type Validator struct {
	env *cel.Env
}

// New returns a new CEL validator with common architectural variables configured.
func New() (*Validator, error) {
	// For example, we might want to evaluate invariants with variables like:
	// - amount_cents (int)
	// - status (string)
	// Here we just set up a generic environment. In a real scenario, the
	// environment variables would be dynamically built from the contract inputs.
	env, err := cel.NewEnv(
		cel.Variable("tenant_scoped", cel.BoolType),
		cel.Variable("rate_limit_rps", cel.IntType),
		cel.Variable("audit_log", cel.BoolType),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create CEL env: %w", err)
	}

	return &Validator{
		env: env,
	}, nil
}

// CheckSecurityPolicy ensures that a security policy constraint expression evaluates to true.
func (v *Validator) CheckSecurityPolicy(expr string, vars map[string]interface{}) (bool, error) {
	if expr == "" {
		return true, nil
	}

	ast, issues := v.env.Compile(expr)
	if issues != nil && issues.Err() != nil {
		return false, fmt.Errorf("failed to compile CEL expression: %w", issues.Err())
	}

	prg, err := v.env.Program(ast)
	if err != nil {
		return false, fmt.Errorf("failed to create CEL program: %w", err)
	}

	out, _, err := prg.Eval(vars)
	if err != nil {
		return false, fmt.Errorf("failed to evaluate CEL expression: %w", err)
	}

	result, ok := out.Value().(bool)
	if !ok {
		return false, fmt.Errorf("CEL expression did not return a boolean")
	}

	return result, nil
}
