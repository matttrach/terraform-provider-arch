// Copyright (c) matttrach

package coordinator

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
)

// StagingWorkspace represents an isolated copy of a target repository
// where generated code and tests are applied and verified before committing.
type StagingWorkspace struct {
	OriginalPath string
	StagingPath  string

	// manifest records what was copied into staging; Commit needs it to work
	// out what changed. It is only set by NewStagingWorkspace.
	manifest manifest
}

// NewStagingWorkspace creates a temporary shadow copy of the target repository.
// Everything except .git is copied, and the state of each copied entry is recorded
// so Commit can write back only what changed.
func NewStagingWorkspace(originalPath string) (*StagingWorkspace, error) {
	absOriginal, err := filepath.Abs(originalPath)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve absolute path for %s: %w", originalPath, err)
	}

	runID := uuid.New().String()
	stagingPath := filepath.Join(os.TempDir(), fmt.Sprintf("arch-tx-%s", runID))

	m, err := copyTree(absOriginal, stagingPath)
	if err != nil {
		_ = os.RemoveAll(stagingPath)
		return nil, fmt.Errorf("failed to copy repository to staging: %w", err)
	}

	return &StagingWorkspace{
		OriginalPath: absOriginal,
		StagingPath:  stagingPath,
		manifest:     m,
	}, nil
}

// typeScriptLayers are the target directories generated TypeScript lives in. Only type errors
// there fail verification; the rest of the target is left to its own tooling.
var typeScriptLayers = []string{"domain", "application", "adapters", "app"}

// Verify runs tests inside the staging workspace to ensure changes are valid.
// The dependency rule is checked first, so a layer that imports outward fails even when it
// compiles. A TypeScript target is then type-checked, because its test runner only strips types.
func (s *StagingWorkspace) Verify(language string) error {
	if err := checkDependencyRule(s.StagingPath, language); err != nil {
		return fmt.Errorf("shadow staging dependency rule failed:\n%w", err)
	}

	var cmd *exec.Cmd
	if language == "typescript" {
		diagnostics, err := ts_ast.TypeCheck(s.StagingPath, typeScriptLayers)
		if err != nil {
			return fmt.Errorf("shadow staging type check error: %w", err)
		}
		if len(diagnostics) > 0 {
			return fmt.Errorf("shadow staging type check failed:\n%s", strings.Join(diagnostics, "\n"))
		}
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

// Commit writes what staging changed back onto the original repository: entries
// added or modified in staging are written (files atomically, with their mode),
// and entries removed from staging are deleted. Everything else in the original,
// including .git and anything created there after staging was copied, is left alone.
//
// It fails closed: if any entry it would write or delete changed in the original
// since it was copied, it returns a *ConflictError without writing anything.
func (s *StagingWorkspace) Commit() error {
	if s.manifest == nil {
		return fmt.Errorf("failed to commit staging changes: %s has no manifest; open it with NewStagingWorkspace", s.StagingPath)
	}
	changes, err := s.changes()
	if err != nil {
		return fmt.Errorf("failed to compare staging with its snapshot: %w", err)
	}
	conflicts, err := s.conflicts(changes)
	if err != nil {
		return fmt.Errorf("failed to check the target for conflicts: %w", err)
	}
	if len(conflicts) > 0 {
		return &ConflictError{Paths: conflicts}
	}
	if err := s.apply(changes); err != nil {
		return fmt.Errorf("failed to commit staging changes: %w", err)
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
