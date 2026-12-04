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

// TestAdapterTypescript applies the adapter_basic use-case against the ts_target fixture.
func TestAdapterTypescript(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "adapter_basic"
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

	adapterFile := filepath.Join(targetDir, "adapters", "PaymentReaderSQL.ts")
	generated := []string{
		filepath.Join(targetDir, "domain", "refunds", "PaymentReader.ts"),
		adapterFile,
	}

	// 1. The expected generated files exist, and the adapter implements its port.
	for _, path := range generated {
		exists, err := util.CheckFileExists(path)
		if err != nil {
			t.Fatalf("Error checking file %s: %s", path, err)
		}
		if !exists {
			t.Errorf("Expected generated file %s to exist", path)
		}
	}
	src, err := os.ReadFile(adapterFile)
	if err != nil {
		t.Fatalf("Error reading %s: %s", adapterFile, err)
	}
	if want := "export class PaymentReaderSQL implements PaymentReader"; !strings.Contains(string(src), want) {
		t.Errorf("Expected %s to contain %q, got:\n%s", adapterFile, want, src)
	}

	// 2. The generated target passes its own suite.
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
	adapterID, err := terraform.OutputE(t, terraformOptions, "adapter_id")
	if err != nil {
		t.Fatalf("Error reading adapter_id: %s", err)
	}
	if want := "adapters/PaymentReaderSQL.ts#PaymentReaderSQL"; adapterID != want {
		t.Errorf("Expected adapter_id %q, got %q", want, adapterID)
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
