// Copyright matttrach 2026

package basic

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestProjectBasic builds a project from a directory that doesn't exist, generates an entity
// into it, and destroys both, leaving the directory empty.
func TestProjectBasic(t *testing.T) {
	cases := []struct {
		language string
		files    []string // files the project and the entity write
	}{
		{"go", []string{"go.mod", filepath.Join("domain", "catalog", "Bird.go")}},
		{"typescript", []string{
			"package.json", "tsconfig.json",
			filepath.Join("test", "globals.ts"), filepath.Join("test", "describe.d.ts"), filepath.Join("test", "load.spec.ts"),
			filepath.Join("node_modules", "typescript", "package.json"), "package-lock.json",
			filepath.Join("domain", "catalog", "Bird.ts"),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.language, func(t *testing.T) {
			projectBasic(t, tc.language, tc.files)
		})
	}
}

func projectBasic(t *testing.T, language string, files []string) {
	id := util.GetID()
	useCase := "project_basic"
	repoRoot, err := util.GetRepoRoot(t)
	if err != nil {
		t.Fatalf("Error getting git root directory: %v", err)
	}
	testDir := filepath.Join(repoRoot, "test", "data", id)
	// The target doesn't exist: arch_project creates it.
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
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	// 1. The project and the entity exist.
	for _, f := range files {
		path := filepath.Join(targetDir, f)
		exists, err := util.CheckFileExists(path)
		if err != nil {
			t.Fatalf("Error checking file %s: %s", path, err)
		}
		if !exists {
			t.Errorf("Expected %s to exist", path)
		}
	}

	// 2. The new project passes its own suite.
	out, err := util.RunTargetSuite(targetDir, language)
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}

	// 3. Idempotency: a second plan has no changes.
	util.AssertEmptyPlan(t, terraformOptions)

	// 4. Destroy removes the entity, then the project, leaving the target empty.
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
