// Copyright matttrach 2026

package drift

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestUseCaseDrift edits a generated fragment by hand, then checks that the next plan
// detects the edit, that apply restores the generated code, and that the plan after that is empty.
func TestUseCaseDrift(t *testing.T) {
	t.Parallel()

	cases := []struct {
		language string
		fixture  string
		file     string // the generated file to edit, relative to the target
		marker   string // a line of the use case symbol that the edit appends to
	}{
		{"go", "go_target", filepath.Join("application", "IssueRefund.go"), "type IssueRefund struct"},
		{"typescript", "ts_target", filepath.Join("application", "IssueRefund.ts"), "class IssueRefund"},
	}
	for _, tc := range cases {
		t.Run(tc.language, func(t *testing.T) {
			t.Parallel()

			id := util.GetID()
			useCase := "use_case_basic"
			repoRoot, err := util.GetRepoRoot(t)
			if err != nil {
				t.Fatalf("Error getting git root directory: %v", err)
			}
			testDir := filepath.Join(repoRoot, "test", "data", id)
			targetDir := filepath.Join(testDir, "target")

			if err := util.Setup(t, id, "test/data"); err != nil {
				util.TearDown(t, testDir, &terraform.Options{})
				t.Fatalf("Error creating test data directories: %s", err)
			}
			if err := util.CopyFixture(repoRoot, tc.fixture, targetDir); err != nil {
				util.TearDown(t, testDir, &terraform.Options{})
				t.Fatalf("Error copying fixture: %s", err)
			}
			terraformOptions := util.GetTerraformOptions(t, repoRoot, useCase, testDir, map[string]interface{}{
				"target_path": targetDir,
				"language":    tc.language,
			})
			defer func() {
				t.Log("Test complete, tearing down...")
				util.TearDown(t, testDir, terraformOptions)
			}()

			if _, err := terraform.InitAndApplyE(t, terraformOptions); err != nil {
				t.Fatalf("Error applying %s: %s", useCase, err)
			}

			// 1. Edit the generated use case by hand.
			path := filepath.Join(targetDir, tc.file)
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("Error reading %s: %s", path, err)
			}
			const edit = " // edited by hand"
			lines := strings.Split(string(src), "\n")
			edited := false
			for i, line := range lines {
				if strings.Contains(line, tc.marker) {
					lines[i] = line + edit
					edited = true
					break
				}
			}
			if !edited {
				t.Fatalf("Expected %s to contain %q:\n%s", path, tc.marker, src)
			}
			if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0644); err != nil {
				t.Fatalf("Error writing %s: %s", path, err)
			}

			// 2. The next plan detects the edit and warns about it.
			out, err := terraform.PlanE(t, terraformOptions)
			if err != nil {
				t.Fatalf("Error planning after the edit: %s", err)
			}
			if !strings.Contains(out, "Generated Code Was Edited") {
				t.Errorf("Expected the plan to warn about the edit, got:\n%s", out)
			}
			exitCode, err := terraform.PlanExitCodeE(t, terraformOptions)
			if err != nil {
				t.Fatalf("Error running the plan after the edit: %s", err)
			}
			if exitCode != 2 {
				t.Errorf("Expected the plan after the edit to have changes (exit code 2), got exit code %d", exitCode)
			}

			// 3. Apply restores the generated code.
			if _, err := terraform.ApplyE(t, terraformOptions); err != nil {
				t.Fatalf("Error applying after the edit: %s", err)
			}
			restored, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("Error reading %s: %s", path, err)
			}
			if strings.Contains(string(restored), edit) {
				t.Errorf("Expected apply to remove the edit from %s:\n%s", path, restored)
			}
			if out, err := util.RunTargetSuite(targetDir, tc.language); err != nil {
				t.Errorf("Target suite failed: %s\n%s", err, out)
			}

			// 4. The plan after the restore is empty.
			exitCode, err = terraform.PlanExitCodeE(t, terraformOptions)
			if err != nil {
				t.Errorf("Error running the plan after the restore: %s", err)
			}
			if exitCode != 0 {
				t.Errorf("Expected an empty plan after the restore (exit code 0), got exit code %d", exitCode)
			}
		})
	}
}
