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
	if err := sw.Verify("go"); err != nil {
		t.Fatalf("verify failed: %v", err)
	}

	// Add a new failing test file to the staging area to ensure verify actually catches errors
	_ = os.WriteFile(filepath.Join(sw.StagingPath, "fail_test.go"), []byte("package main\nimport \"testing\"\nfunc TestFail(t *testing.T) { t.Fail() }\n"), 0644)
	if err := sw.Verify("go"); err == nil {
		t.Fatalf("expected verify to fail with failing test, but it succeeded")
	}

	// Fix the test in staging
	_ = os.WriteFile(filepath.Join(sw.StagingPath, "fail_test.go"), []byte("package main\nimport \"testing\"\nfunc TestFail(t *testing.T) {}\n"), 0644)
	if err := sw.Verify("go"); err != nil {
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

// Commit is a destructive mirror (rsync -a --delete style): whatever staging
// looks like, the origin looks like afterwards.
func TestStagingWorkspace_CommitMirrors(t *testing.T) {
	origDir := t.TempDir()
	write := func(root, rel, content string, mode os.FileMode) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(origDir, "keep.txt", "old", 0644)
	write(origDir, "gone.txt", "bye", 0644)
	write(origDir, "dir/keep2.txt", "stay", 0644)
	write(origDir, "dir/nested/old.txt", "bye", 0644)
	if err := os.Symlink("keep.txt", filepath.Join(origDir, "link")); err != nil {
		t.Fatal(err)
	}

	sw, err := coordinator.NewStagingWorkspace(origDir)
	if err != nil {
		t.Fatalf("failed to create staging workspace: %v", err)
	}
	defer func() { _ = sw.Cleanup() }()

	write(sw.StagingPath, "keep.txt", "new", 0644)
	write(sw.StagingPath, "new/file.sh", "#!/bin/sh", 0755)
	if err := os.Remove(filepath.Join(sw.StagingPath, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(sw.StagingPath, "dir", "nested")); err != nil {
		t.Fatal(err)
	}

	if err := sw.Commit(); err != nil {
		t.Fatalf("failed to commit: %v", err)
	}

	for _, gone := range []string{"gone.txt", "dir/nested"} {
		if _, err := os.Lstat(filepath.Join(origDir, gone)); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted from origin, got err=%v", gone, err)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(origDir, "keep.txt")); string(got) != "new" {
		t.Errorf("expected keep.txt to be overwritten with %q, got %q", "new", got)
	}
	if got, _ := os.ReadFile(filepath.Join(origDir, "dir", "keep2.txt")); string(got) != "stay" {
		t.Errorf("expected dir/keep2.txt to be untouched, got %q", got)
	}
	info, err := os.Stat(filepath.Join(origDir, "new", "file.sh"))
	if err != nil {
		t.Fatalf("expected new/file.sh in origin: %v", err)
	}
	if info.Mode().Perm() != 0755 {
		t.Errorf("expected new/file.sh mode 0755, got %v", info.Mode().Perm())
	}
	if target, err := os.Readlink(filepath.Join(origDir, "link")); err != nil || target != "keep.txt" {
		t.Errorf("expected link -> keep.txt to survive, got %q (err=%v)", target, err)
	}
}
