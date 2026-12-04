// Copyright matttrach 2026

package edge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestUseCaseEdge applies the use_case_edge use-case in each language. The use case binds the
// edge scenarios to the behavior spec through edge_lock_id, and the generated test holds a case
// for each core scenario followed by a case for each edge scenario.
func TestUseCaseEdge(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		language string
		fixture  string
		// generated maps each generated file, relative to the target, to declarations it must contain.
		generated map[string][]string
	}{
		{
			"go",
			"go_target",
			map[string][]string{
				filepath.Join("domain", "refunds", "PaymentReader.go"): nil,
				filepath.Join("application", "IssueRefund.go"): {
					"type IssueRefundInput struct",
					"func (in IssueRefundInput) AmountPositive() bool",
				},
				filepath.Join("application", "IssueRefund_test.go"): {
					"func TestIssueRefund(t *testing.T)",
					`t.Run("core_settled_refund"`,
					`t.Run("edge_unsettled_payment"`,
					`t.Run("edge_negative_amount"`,
					"func TestIssueRefundInput(t *testing.T)",
				},
			},
		},
		{
			"typescript",
			"ts_target",
			map[string][]string{
				filepath.Join("domain", "refunds", "PaymentReader.ts"): nil,
				filepath.Join("application", "IssueRefund.ts"): {
					"export class IssueRefundInput",
					"amountPositive(): boolean",
				},
				filepath.Join("application", "IssueRefund.spec.ts"): {
					`describe("IssueRefund"`,
					`it("core_settled_refund"`,
					`it("edge_unsettled_payment"`,
					`it("edge_negative_amount"`,
					`describe("IssueRefundInput"`,
				},
			},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.language, func(t *testing.T) {
			t.Parallel()
			runEdge(t, tc.language, tc.fixture, tc.generated)
		})
	}
}

func runEdge(t *testing.T, language string, fixture string, generated map[string][]string) {
	id := util.GetID()
	useCase := "use_case_edge"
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
	err = util.CopyFixture(repoRoot, fixture, targetDir)
	if err != nil {
		t.Log("Test failed, tearing down...")
		util.TearDown(t, testDir, &terraform.Options{})
		t.Fatalf("Error copying fixture: %s", err)
	}
	terraformOptions := util.GetTerraformOptions(t, repoRoot, useCase, testDir, map[string]interface{}{
		"target_path": targetDir,
		"language":    language,
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	// 1. The expected generated files exist, and the test has a case for each core and edge scenario.
	for rel, wants := range generated {
		path := filepath.Join(targetDir, rel)
		exists, err := util.CheckFileExists(path)
		if err != nil {
			t.Fatalf("Error checking file %s: %s", path, err)
		}
		if !exists {
			t.Errorf("Expected generated file %s to exist", path)
			continue
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("Error reading file %s: %s", path, err)
		}
		for _, want := range wants {
			if !strings.Contains(string(content), want) {
				t.Errorf("Expected %s to contain %q, got:\n%s", path, want, content)
			}
		}
	}

	// 2. The generated target passes its own suite, which runs the core and edge cases.
	out, err := util.RunTargetSuite(targetDir, language)
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}

	// 3. Idempotency: a second plan has no changes.
	exitCode, err := terraform.PlanExitCodeE(t, terraformOptions)
	if err != nil {
		t.Errorf("Error running second plan: %s", err)
	}
	if exitCode != 0 {
		t.Errorf("Expected an empty second plan (exit code 0), got exit code %d", exitCode)
	}

	// 4. Destroy removes the generated fragments, and files left empty.
	_, err = terraform.DestroyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error destroying %s: %s", useCase, err)
	}
	for rel := range generated {
		path := filepath.Join(targetDir, rel)
		exists, err := util.CheckFileExists(path)
		if err != nil {
			t.Fatalf("Error checking file %s: %s", path, err)
		}
		if exists {
			t.Errorf("Expected destroy to remove generated file %s", path)
		}
	}
}
