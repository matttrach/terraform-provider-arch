// Copyright (c) HashiCorp, Inc.

package coordinator_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
)

func TestStagingWorkspace(t *testing.T) {
	// Create a temporary mock "repository" to clone
	origDir := t.TempDir()

	// Create a valid go module with a simple test in the origin
	_ = os.WriteFile(filepath.Join(origDir, "go.mod"), []byte("module example.com/test\n\ngo 1.21\n"), 0644)
	_ = os.WriteFile(filepath.Join(origDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0644)
	_ = os.WriteFile(filepath.Join(origDir, "main_test.go"), []byte("package main\nimport \"testing\"\nfunc TestMain(t *testing.T) {}\n"), 0644)

	sw, err := coordinator.NewStagingWorkspace(origDir)
	if err != nil {
		t.Fatalf("failed to create staging workspace: %v", err)
	}
	defer func() { _ = sw.Cleanup() }()

	if sw.StagingPath == "" || sw.StagingPath == origDir {
		t.Errorf("expected distinct staging path, got %q", sw.StagingPath)
	}

	// Verify the original tests pass in staging
	if err := sw.Verify(); err != nil {
		t.Fatalf("verify failed: %v", err)
	}

	// Add a new failing test file to the staging area to ensure verify actually catches errors
	_ = os.WriteFile(filepath.Join(sw.StagingPath, "fail_test.go"), []byte("package main\nimport \"testing\"\nfunc TestFail(t *testing.T) { t.Fail() }\n"), 0644)
	if err := sw.Verify(); err == nil {
		t.Fatalf("expected verify to fail with failing test, but it succeeded")
	}

	// Fix the test in staging
	_ = os.WriteFile(filepath.Join(sw.StagingPath, "fail_test.go"), []byte("package main\nimport \"testing\"\nfunc TestFail(t *testing.T) {}\n"), 0644)
	if err := sw.Verify(); err != nil {
		t.Fatalf("expected verify to succeed after fixing test, but got error: %v", err)
	}

	// Commit back to origin
	if err := sw.Commit(); err != nil {
		t.Fatalf("failed to commit: %v", err)
	}

	// Verify the fixed file is now in the origin
	if _, err := os.Stat(filepath.Join(origDir, "fail_test.go")); err != nil {
		t.Errorf("expected file to be committed to origin, but got error: %v", err)
	}
}
