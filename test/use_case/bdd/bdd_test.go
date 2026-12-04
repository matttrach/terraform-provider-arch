// Copyright matttrach 2026

package bdd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// scenarioIDs are the ids of the example's core and edge scenarios, each of which names a test.
var scenarioIDs = []string{
	"core_found", "core_banned", "core_invalid",
	"edge_missing", "edge_hidden", "edge_store_down",
}

// TestUseCaseBDD generates a use case whose scenarios run its generated Execute against the
// generated fake, with no test written by hand, then checks a scenario Execute doesn't meet fails
// the apply and leaves the project as it was.
func TestUseCaseBDD(t *testing.T) {
	cases := []struct {
		language string
		// testPath is the generated test file, relative to the target.
		testPath string
		// runs is a snippet the test file holds when it runs Execute.
		runs string
	}{
		{"go", "application/GetPhoto_test.go", "uc.Execute(context.Background(), application.GetPhotoInput{"},
		{"typescript", "application/GetPhoto.spec.ts", "await uc.execute("},
	}
	for _, tc := range cases {
		t.Run(tc.language, func(t *testing.T) {
			useCaseBDD(t, tc.language, tc.testPath, tc.runs)
		})
	}
}

func useCaseBDD(t *testing.T, language, testPath, runs string) {
	id := util.GetID()
	useCase := "use_case_bdd"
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
	terraformOptions := util.GetTerraformOptions(t, repoRoot, useCase, testDir, map[string]interface{}{
		"target_path": targetDir,
		"language":    language,
		"wrong_views": false,
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	// 1. The generated test runs Execute, with a test per scenario.
	testFile := filepath.Join(targetDir, filepath.FromSlash(testPath))
	before := read(t, testFile)
	for _, s := range append([]string{runs}, scenarioIDs...) {
		if !strings.Contains(before, strings.Join(strings.Fields(s), " ")) {
			t.Errorf("Expected %s to contain %q, got:\n%s", testFile, s, before)
		}
	}

	// 2. The project's suite passes with only generated code.
	out, err := util.RunTargetSuite(targetDir, language)
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}

	// 3. Idempotency: a second plan has no changes.
	util.AssertEmptyPlan(t, terraformOptions)

	// 4. A scenario Execute doesn't meet fails the apply, and the project is left as it was.
	terraformOptions.Vars["wrong_views"] = true
	out, err = terraform.ApplyE(t, terraformOptions)
	if err == nil {
		t.Fatalf("Expected applying a scenario Execute doesn't meet to fail, got:\n%s", out)
	}
	if !strings.Contains(out, "TDD Verification Failed") {
		t.Errorf("Expected a TDD verification failure, got:\n%s", out)
	}
	if after := read(t, testFile); after != before {
		t.Errorf("Expected the failed apply to leave %s as it was, got:\n%s", testFile, after)
	}
	out, err = util.RunTargetSuite(targetDir, language)
	if err != nil {
		t.Errorf("Target suite failed after the failed apply: %s\n%s", err, out)
	}

	// 5. Restoring the scenario applies again with no changes left.
	terraformOptions.Vars["wrong_views"] = false
	_, err = terraform.ApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s again: %s", useCase, err)
	}
	util.AssertEmptyPlan(t, terraformOptions)

	// 6. Destroy leaves the target empty.
	_, err = terraform.DestroyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error destroying %s: %s", useCase, err)
	}
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		t.Fatalf("Error reading %s: %s", targetDir, err)
	}
	for _, e := range entries {
		t.Errorf("Expected destroy to leave %s empty, found %s", targetDir, e.Name())
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Error reading %s: %s", path, err)
	}
	// Collapse whitespace, as gofmt aligns struct fields in columns, and normalize Windows line endings.
	return strings.Join(strings.Fields(string(b)), " ")
}
