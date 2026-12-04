// Copyright matttrach 2026

package validator

import (
	"fmt"
	"strings"

	"github.com/google/cel-go/cel"
)

// Validator type-checks and evaluates CEL rules over a behavior spec's security policy.
type Validator struct {
	env *cel.Env
}

// SecurityPolicy holds the values a security policy rule can use, one CEL variable each.
type SecurityPolicy struct {
	Authentication string
	RequiredRoles  []string
	TenantScoped   bool
	// RateLimitRPS is 0 when no rate limit is set.
	RateLimitRPS int64
	AuditLog     bool
}

// New returns a validator whose CEL environment declares the security policy variables:
// authentication (string), required_roles (list of strings), tenant_scoped (bool),
// rate_limit_rps (int) and audit_log (bool).
func New() (*Validator, error) {
	env, err := cel.NewEnv(
		cel.Variable("authentication", cel.StringType),
		cel.Variable("required_roles", cel.ListType(cel.StringType)),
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

// CompileSecurityPolicyRule type-checks a rule: it must be a CEL expression over the security
// policy variables that returns a bool.
func (v *Validator) CompileSecurityPolicyRule(expr string) error {
	_, err := v.compile(expr)
	return err
}

// CheckSecurityPolicy reports whether a rule holds for the policy.
func (v *Validator) CheckSecurityPolicy(expr string, policy SecurityPolicy) (bool, error) {
	ast, err := v.compile(expr)
	if err != nil {
		return false, err
	}

	prg, err := v.env.Program(ast)
	if err != nil {
		return false, fmt.Errorf("failed to create CEL program: %w", err)
	}

	roles := policy.RequiredRoles
	if roles == nil {
		roles = []string{}
	}
	out, _, err := prg.Eval(map[string]any{
		"authentication": policy.Authentication,
		"required_roles": roles,
		"tenant_scoped":  policy.TenantScoped,
		"rate_limit_rps": policy.RateLimitRPS,
		"audit_log":      policy.AuditLog,
	})
	if err != nil {
		return false, fmt.Errorf("failed to evaluate CEL expression: %w", err)
	}

	result, ok := out.Value().(bool)
	if !ok {
		// Unreachable: compile rejects rules that don't return a bool.
		return false, fmt.Errorf("CEL expression did not return a boolean")
	}

	return result, nil
}

// compile parses and type-checks a rule.
func (v *Validator) compile(expr string) (*cel.Ast, error) {
	return compileBool(v.env, expr)
}

// compileBool parses and type-checks an expression, which must return a bool.
func compileBool(env *cel.Env, expr string) (*cel.Ast, error) {
	if strings.TrimSpace(expr) == "" {
		return nil, fmt.Errorf("CEL expression is empty")
	}

	ast, issues := env.Compile(expr)
	if issues != nil && issues.Err() != nil {
		return nil, fmt.Errorf("failed to compile CEL expression: %w", issues.Err())
	}
	if !ast.OutputType().IsExactType(cel.BoolType) {
		return nil, fmt.Errorf("CEL expression must return a bool, not %s", ast.OutputType())
	}
	return ast, nil
}
