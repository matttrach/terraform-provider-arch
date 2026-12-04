// Copyright matttrach 2026

package validator_test

import (
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

func newValidator(t *testing.T) *validator.Validator {
	t.Helper()
	v, err := validator.New()
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	return v
}

func TestCompileSecurityPolicyRule(t *testing.T) {
	t.Run("Accepts boolean expressions over every policy variable", func(t *testing.T) {
		v := newValidator(t)
		for _, expr := range []string{
			`!tenant_scoped || audit_log`,
			`authentication != "none"`,
			`"refund_agent" in required_roles`,
			`size(required_roles) > 0`,
			`rate_limit_rps > 0 && rate_limit_rps <= 100`,
		} {
			if err := v.CompileSecurityPolicyRule(expr); err != nil {
				t.Errorf("CompileSecurityPolicyRule(%q) error: %v", expr, err)
			}
		}
	})

	t.Run("Rejects rules that are not boolean CEL over the policy", func(t *testing.T) {
		v := newValidator(t)
		testCases := []struct {
			name string
			expr string
			want string
		}{
			{"empty", "", "empty"},
			{"blank", "  ", "empty"},
			{"a syntax error", "audit_log &&", "Syntax error"},
			{"an undeclared variable", "mfa_required", "undeclared reference to 'mfa_required'"},
			{"a mistyped comparison", `rate_limit_rps == "10"`, "no matching overload"},
			{"an int result", "rate_limit_rps", "must return a bool, not int"},
			{"a string result", "authentication", "must return a bool, not string"},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				err := v.CompileSecurityPolicyRule(tc.expr)
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("CompileSecurityPolicyRule(%q) error = %v; want it to contain %q", tc.expr, err, tc.want)
				}
			})
		}
	})
}

func TestCheckSecurityPolicy(t *testing.T) {
	t.Run("Evaluates a rule against the policy", func(t *testing.T) {
		v := newValidator(t)
		strict := validator.SecurityPolicy{
			Authentication: "jwt",
			RequiredRoles:  []string{"refund_agent"},
			TenantScoped:   true,
			RateLimitRPS:   50,
			AuditLog:       true,
		}
		lax := validator.SecurityPolicy{Authentication: "none", TenantScoped: true}
		testCases := []struct {
			name   string
			expr   string
			policy validator.SecurityPolicy
			want   bool
		}{
			{"tenant scoping with an audit log", `!tenant_scoped || audit_log`, strict, true},
			{"tenant scoping without an audit log", `!tenant_scoped || audit_log`, lax, false},
			{"authenticated", `authentication != "none"`, strict, true},
			{"unauthenticated", `authentication != "none"`, lax, false},
			{"a required role", `"refund_agent" in required_roles`, strict, true},
			{"no roles", `"refund_agent" in required_roles`, lax, false},
			{"a rate limit within bounds", `rate_limit_rps > 0 && rate_limit_rps <= 100`, strict, true},
			{"no rate limit is zero", `rate_limit_rps == 0`, lax, true},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				got, err := v.CheckSecurityPolicy(tc.expr, tc.policy)
				if err != nil {
					t.Fatalf("CheckSecurityPolicy(%q) error: %v", tc.expr, err)
				}
				if got != tc.want {
					t.Errorf("CheckSecurityPolicy(%q) = %v; want %v", tc.expr, got, tc.want)
				}
			})
		}
	})

	t.Run("Reports invalid rules and evaluation errors", func(t *testing.T) {
		v := newValidator(t)
		testCases := []struct {
			name string
			expr string
			want string
		}{
			{"an invalid rule", "rate_limit_rps", "must return a bool, not int"},
			{"an out of bounds index", `required_roles[0] == "admin"`, "index out of bounds"},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := v.CheckSecurityPolicy(tc.expr, validator.SecurityPolicy{Authentication: "jwt"})
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("CheckSecurityPolicy(%q) error = %v; want it to contain %q", tc.expr, err, tc.want)
				}
			})
		}
	})
}
