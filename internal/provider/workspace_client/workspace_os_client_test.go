// Copyright (c) matttrach

package workspace_client_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
	"github.com/matttrach/terraform-provider-arch/internal/provider/workspace_client"
)

// A full transaction writes the staged change back and removes the staging directory.
func TestOsWorkspaceClient_Transaction(t *testing.T) {
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	c := &workspace_client.OsWorkspaceClient{}

	staging, release, err := c.Open(target)
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	defer release()
	if err := os.WriteFile(filepath.Join(staging, "a.txt"), []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := c.Commit(staging, target); err != nil {
		t.Fatalf("commit failed: %v", err)
	}
	if err := c.Cleanup(staging); err != nil {
		t.Fatalf("cleanup failed: %v", err)
	}

	if got, _ := os.ReadFile(filepath.Join(target, "a.txt")); string(got) != "new" {
		t.Errorf("expected a.txt to be %q, got %q", "new", got)
	}
	if _, err := os.Stat(staging); !os.IsNotExist(err) {
		t.Errorf("expected staging directory to be removed, got err=%v", err)
	}
	if err := c.Commit(staging, target); err == nil {
		t.Error("expected commit after cleanup to fail")
	}
}

// A conflict in the target surfaces as a *coordinator.ConflictError.
func TestOsWorkspaceClient_CommitConflict(t *testing.T) {
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	c := &workspace_client.OsWorkspaceClient{}
	staging, release, err := c.Open(target)
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	defer release()
	defer func() { _ = c.Cleanup(staging) }()

	if err := os.WriteFile(filepath.Join(staging, "a.txt"), []byte("ours"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte("theirs"), 0644); err != nil {
		t.Fatal(err)
	}
	var conflict *coordinator.ConflictError
	if err := c.Commit(staging, target); !errors.As(err, &conflict) {
		t.Fatalf("expected a *coordinator.ConflictError, got %v", err)
	}
}

// A staging directory can only be committed to the target it was opened for.
func TestOsWorkspaceClient_CommitRejectsOtherTarget(t *testing.T) {
	c := &workspace_client.OsWorkspaceClient{}
	staging, release, err := c.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	defer release()
	defer func() { _ = c.Cleanup(staging) }()

	if err := c.Commit(staging, t.TempDir()); err == nil {
		t.Fatal("expected commit to a different target to fail")
	}
}
