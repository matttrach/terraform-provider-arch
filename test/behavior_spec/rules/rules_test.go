// Copyright matttrach 2026

package rules

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestBehaviorSpecRules applies the behavior_spec_rules use-case with rules the security policy
// satisfies, rules that are false for it, and rules that don't type-check.
func TestBehaviorSpecRules(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		// rules overrides the use-case's default rules when set.
		rules []string
		// want lists the parts of the error the plan must fail with; none means it succeeds.
		want []string
	}{
		{"Rules that hold", nil, nil},
		{
			"A rule that is false",
			// Terratest doesn't escape quotes inside list variables, so rules here avoid string literals.
			[]string{"!tenant_scoped || audit_log", "rate_limit_rps > 100"},
			[]string{"Security policy rule not satisfied", "evaluates to false for this security policy"},
		},
		{
			"A rule that does not type-check",
			[]string{"mfa_required"},
			[]string{"Invalid security policy rule", "undeclared reference to 'mfa_required'"},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			id := util.GetID()
			useCase := "behavior_spec_rules"
			repoRoot, err := util.GetRepoRoot(t)
			if err != nil {
				t.Fatalf("Error getting git root directory: %v", err)
			}
			testDir := filepath.Join(repoRoot, "test", "data", id)
			targetDir := filepath.Join(testDir, "target")

			err = util.Setup(t, id, "test/data")
			if err != nil {
				t.Log("Test failed, tearing down...")
				util.TearDown(t, testDir, &terraform.Options{})
				t.Fatalf("Error creating test data directories: %s", err)
			}
			err = util.CopyFixture(repoRoot, "go_target", targetDir)
			if err != nil {
				t.Log("Test failed, tearing down...")
				util.TearDown(t, testDir, &terraform.Options{})
				t.Fatalf("Error copying fixture: %s", err)
			}
			vars := map[string]interface{}{"target_path": targetDir}
			if tc.rules != nil {
				vars["rules"] = tc.rules
			}
			terraformOptions := util.GetTerraformOptions(t, repoRoot, useCase, testDir, vars)
			defer func() {
				t.Log("Test complete, tearing down...")
				util.TearDown(t, testDir, terraformOptions)
			}()

			if len(tc.want) == 0 {
				// 1. The apply succeeds and outputs the lock ID of the spec.
				_, err = terraform.InitAndApplyE(t, terraformOptions)
				if err != nil {
					t.Fatalf("Error applying %s: %s", useCase, err)
				}
				lockID, err := terraform.OutputE(t, terraformOptions, "spec_lock_id")
				if err != nil {
					t.Fatalf("Error reading spec_lock_id: %s", err)
				}
				if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(lockID) {
					t.Errorf("Expected spec_lock_id to be a SHA-256 hex digest, got %q", lockID)
				}

				// 2. Idempotency: a second plan has no changes.
				exitCode, err := terraform.PlanExitCodeE(t, terraformOptions)
				if err != nil {
					t.Errorf("Error running second plan: %s", err)
				}
				if exitCode != 0 {
					t.Errorf("Expected an empty second plan (exit code 0), got exit code %d", exitCode)
				}
				return
			}

			// The plan fails before anything is applied, naming the problem.
			out, err := terraform.InitAndPlanE(t, terraformOptions)
			if err == nil {
				t.Fatalf("Expected planning %s to fail", useCase)
			}
			got := flatten(out + err.Error())
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("Expected the plan error to contain %q, got:\n%s", want, got)
				}
			}
		})
	}
}

// flatten undoes Terraform's diagnostic layout, the box-drawing prefixes and line wrapping, so
// messages can be matched whole.
func flatten(s string) string {
	s = strings.NewReplacer("│", " ", "╷", " ", "╵", " ").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}
