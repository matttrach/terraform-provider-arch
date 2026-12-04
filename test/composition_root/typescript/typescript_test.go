// Copyright matttrach 2026

package typescript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestCompositionRootTypescript applies the composition_root_basic use-case against the ts_target fixture.
func TestCompositionRootTypescript(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "composition_root_basic"
	language := "typescript"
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
	err = util.CopyFixture(repoRoot, "ts_target", targetDir)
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

	rootFile := filepath.Join(targetDir, "app", "RefundsAPI.ts")
	generated := []string{
		filepath.Join(targetDir, "domain", "refunds", "PaymentReader.ts"),
		filepath.Join(targetDir, "adapters", "PaymentReaderSQL.ts"),
		filepath.Join(targetDir, "application", "IssueRefund.ts"),
		filepath.Join(targetDir, "application", "IssueRefund.spec.ts"),
		rootFile,
	}

	// 1. The expected generated files exist, and the composition root wires the adapter into the use case.
	for _, path := range generated {
		exists, err := util.CheckFileExists(path)
		if err != nil {
			t.Fatalf("Error checking file %s: %s", path, err)
		}
		if !exists {
			t.Errorf("Expected generated file %s to exist", path)
		}
	}
	src, err := os.ReadFile(rootFile)
	if err != nil {
		t.Fatalf("Error reading %s: %s", rootFile, err)
	}
	for _, want := range []string{
		"export interface RefundsAPI",
		"export function createRefundsAPI(): RefundsAPI",
		"issueRefund: new IssueRefund(new PaymentReaderSQL())",
	} {
		if !strings.Contains(string(src), want) {
			t.Errorf("Expected %s to contain %q, got:\n%s", rootFile, want, src)
		}
	}

	// 2. The generated target passes its own suite, which loads the composition root.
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
	rootID, err := terraform.OutputE(t, terraformOptions, "composition_root_id")
	if err != nil {
		t.Fatalf("Error reading composition_root_id: %s", err)
	}
	if want := "app/RefundsAPI.ts#RefundsAPI"; rootID != want {
		t.Errorf("Expected composition_root_id %q, got %q", want, rootID)
	}

	// 4. Destroy removes the generated fragments, and files left empty.
	_, err = terraform.DestroyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error destroying %s: %s", useCase, err)
	}
	for _, path := range generated {
		exists, err := util.CheckFileExists(path)
		if err != nil {
			t.Fatalf("Error checking file %s: %s", path, err)
		}
		if exists {
			t.Errorf("Expected destroy to remove generated file %s", path)
		}
	}
}
