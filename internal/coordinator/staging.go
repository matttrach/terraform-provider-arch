// Copyright (c) matttrach

package coordinator

import (
	"bytes"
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

// Commit mirrors the staging workspace back onto the original repository
// (rsync -a --delete style): files that changed are copied with their mode,
// symlinks are recreated, and anything absent from staging is removed from
// the original. Unchanged files are left alone so their mtimes are kept.
func (s *StagingWorkspace) Commit() error {
	if err := filepath.WalkDir(s.StagingPath, func(src string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(s.StagingPath, src)
		if err != nil {
			return err
		}
		return mirrorEntry(src, filepath.Join(s.OriginalPath, rel), d)
	}); err != nil {
		return fmt.Errorf("failed to commit staging changes: %w", err)
	}

	if err := filepath.WalkDir(s.OriginalPath, func(dst string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(s.OriginalPath, dst)
		if err != nil {
			return err
		}
		if _, err := os.Lstat(filepath.Join(s.StagingPath, rel)); os.IsNotExist(err) {
			if err := os.RemoveAll(dst); err != nil {
				return err
			}
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		} else if err != nil {
			return err
		}
		return nil
	}); err != nil {
		return fmt.Errorf("failed to remove deleted files from original: %w", err)
	}

	return nil
}

// mirrorEntry makes dst match the staging entry src.
func mirrorEntry(src, dst string, d os.DirEntry) error {
	info, err := d.Info()
	if err != nil {
		return err
	}
	existing, statErr := os.Lstat(dst)
	if statErr != nil && !os.IsNotExist(statErr) {
		return statErr
	}
	exists := statErr == nil

	switch {
	case info.IsDir():
		if exists && !existing.IsDir() {
			if err := os.RemoveAll(dst); err != nil {
				return err
			}
		}
		if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
			return err
		}
		return os.Chmod(dst, info.Mode().Perm())

	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		if exists {
			if existing.Mode()&os.ModeSymlink != 0 {
				if cur, err := os.Readlink(dst); err == nil && cur == target {
					return nil
				}
			}
			if err := os.RemoveAll(dst); err != nil {
				return err
			}
		}
		return os.Symlink(target, dst)

	case info.Mode().IsRegular():
		content, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if exists {
			if existing.Mode().IsRegular() {
				if cur, err := os.ReadFile(dst); err == nil && bytes.Equal(cur, content) {
					if existing.Mode().Perm() == info.Mode().Perm() {
						return nil
					}
					return os.Chmod(dst, info.Mode().Perm())
				}
			} else if err := os.RemoveAll(dst); err != nil {
				return err
			}
		}
		if err := os.WriteFile(dst, content, info.Mode().Perm()); err != nil {
			return err
		}
		return os.Chmod(dst, info.Mode().Perm())

	default:
		// Sockets, devices and pipes have no place in a source tree.
		return nil
	}
}

// Cleanup removes the temporary staging directory.
func (s *StagingWorkspace) Cleanup() error {
	if !strings.HasPrefix(s.StagingPath, os.TempDir()) {
		return fmt.Errorf("safety check failed: refusing to delete non-temp directory %s", s.StagingPath)
	}
	return os.RemoveAll(s.StagingPath)
}
