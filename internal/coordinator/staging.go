// Copyright (c) HashiCorp, Inc.

package coordinator

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// StagingWorkspace represents an isolated copy of a target repository
// where generated code and tests are applied and verified before committing.
type StagingWorkspace struct {
	OriginalPath string
	StagingPath  string
}

// NewStagingWorkspace creates a temporary shadow copy of the target repository.
func NewStagingWorkspace(originalPath string) (*StagingWorkspace, error) {
	absOriginal, err := filepath.Abs(originalPath)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve absolute path for %s: %w", originalPath, err)
	}

	runID := uuid.New().String()
	stagingPath := filepath.Join(os.TempDir(), fmt.Sprintf("arch-tx-%s", runID))

	// For MVP, we use `cp -R` to copy the repository.
	// In production, rsync or git worktree/clone might be faster.
	cmd := exec.Command("cp", "-R", absOriginal, stagingPath)
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("failed to copy repository to staging: %w", err)
	}

	return &StagingWorkspace{
		OriginalPath: absOriginal,
		StagingPath:  stagingPath,
	}, nil
}

// Verify runs tests inside the staging workspace to ensure changes are valid.
func (s *StagingWorkspace) Verify(language string) error {
	var cmd *exec.Cmd
	if language == "typescript" {
		cmd = exec.Command("npm", "test")
	} else {
		cmd = exec.Command("go", "test", "-race", "./...")
	}
	cmd.Dir = s.StagingPath

	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("shadow staging verification failed:\n%s\n%w", string(out), err)
	}
	return nil
}

// Commit copies the modified files back to the original repository.
// Currently this is a simplistic bulk copy.
func (s *StagingWorkspace) Commit() error {
	// Easiest approach for MVP is rsync or cp from staging back to original
	// We'll use cp with -a to preserve attributes. Note that trailing slash on stagingPath is important for rsync.
	// But `cp -a stagingPath/* originalPath/` works on macOS/Linux.

	// Ensure we handle hidden files correctly
	cmdStr := fmt.Sprintf("cp -a %s/. %s/", s.StagingPath, s.OriginalPath)
	cmd := exec.Command("sh", "-c", cmdStr)

	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to commit staging changes: %w\nOutput: %s", err, string(out))
	}

	return nil
}

// Cleanup removes the temporary staging directory.
func (s *StagingWorkspace) Cleanup() error {
	if !strings.HasPrefix(s.StagingPath, os.TempDir()) {
		return fmt.Errorf("safety check failed: refusing to delete non-temp directory %s", s.StagingPath)
	}
	return os.RemoveAll(s.StagingPath)
}
