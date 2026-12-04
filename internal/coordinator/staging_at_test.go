// Copyright matttrach 2026

package coordinator_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
)

// NewStagingWorkspaceAt stages only the target, even inside a module, and commits new files
// (including new directories) back into it.
func TestNewStagingWorkspaceAt_StagesOnlyTheTarget(t *testing.T) {
	module := t.TempDir()
	if err := os.WriteFile(filepath.Join(module, "go.mod"), []byte("module example.com/outer\n\ngo 1.26.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(module, "apps", "site")
	if err := os.MkdirAll(target, 0o750); err != nil {
		t.Fatal(err)
	}

	sw, err := coordinator.NewStagingWorkspaceAt(target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sw.Cleanup() }()

	canonical, _ := filepath.EvalSymlinks(target)
	if sw.Root != canonical {
		t.Errorf("expected the target %s to be the build root, got %s", canonical, sw.Root)
	}
	if sw.StagingPath != sw.StagingRoot {
		t.Errorf("expected the target to be the staging root, got %s in %s", sw.StagingPath, sw.StagingRoot)
	}
	if _, err := os.Stat(filepath.Join(sw.StagingRoot, "go.mod")); !os.IsNotExist(err) {
		t.Errorf("the outer module was staged: %v", err)
	}

	if err := os.MkdirAll(filepath.Join(sw.StagingPath, "test"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sw.StagingPath, "test", "a.ts"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sw.StagingPath, "go.mod"), []byte("module example.com/site\n\ngo 1.26.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sw.Verify("go"); err != nil {
		t.Errorf("a module with no packages should verify: %v", err)
	}
	if err := sw.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"go.mod", filepath.Join("test", "a.ts")} {
		if _, err := os.Stat(filepath.Join(target, p)); err != nil {
			t.Errorf("expected %s to be committed: %v", p, err)
		}
	}
}

func TestNewStagingWorkspaceAt_RequiresADirectory(t *testing.T) {
	dir := t.TempDir()
	if _, err := coordinator.NewStagingWorkspaceAt(filepath.Join(dir, "missing")); err == nil {
		t.Error("expected an error for a missing target")
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := coordinator.NewStagingWorkspaceAt(file); err == nil {
		t.Error("expected an error for a file target")
	}
}
