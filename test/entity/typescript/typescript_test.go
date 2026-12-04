// Copyright matttrach 2026

package typescript

import (
	"path/filepath"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestEntityTypescript applies the entity_basic use-case against the ts_target fixture.
func TestEntityTypescript(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "entity_basic"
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

	generated := []string{
		filepath.Join(targetDir, "domain", "billing", "User.ts"),
	}

	// 1. The expected generated files exist.
	for _, path := range generated {
		exists, err := util.CheckFileExists(path)
		if err != nil {
			t.Fatalf("Error checking file %s: %s", path, err)
		}
		if !exists {
			t.Errorf("Expected generated file %s to exist", path)
		}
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

	// Stability: adding a second entity to the same domain leaves the first entity's id alone.
	userID, err := terraform.OutputE(t, terraformOptions, "user_id")
	if err != nil {
		t.Fatalf("Error reading user_id: %s", err)
	}
	if want := "domain/billing/User.ts#User"; userID != want {
		t.Errorf("Expected user_id %q, got %q", want, userID)
	}
	terraformOptions.Vars["extra_entities"] = []string{"Account"}
	_, err = terraform.ApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s with an extra entity: %s", useCase, err)
	}
	generated = append(generated, filepath.Join(targetDir, "domain", "billing", "Account.ts"))
	if got, err := terraform.OutputE(t, terraformOptions, "user_id"); err != nil || got != userID {
		t.Errorf("Expected user_id to stay %q after adding Account, got %q (err=%v)", userID, got, err)
	}
	out, err = util.RunTargetSuite(targetDir, language)
	if err != nil {
		t.Errorf("Target suite failed after adding Account: %s\n%s", err, out)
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
