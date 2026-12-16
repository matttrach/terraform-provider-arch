// Copyright matttrach 2026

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
//
// The whole build root of the target (see BuildRoot) is staged, so a target in a
// subdirectory of a module or workspace still sees its go.mod, go.work or package.json.
// The target's copy is at StagingPath, inside StagingRoot.
type StagingWorkspace struct {
	OriginalPath string // the target, as given
	StagingPath  string // the target's copy in staging, where code is generated and verified
	Root         string // the build root that was staged, which contains the target
	StagingRoot  string // the copy of Root

	// manifest records what was copied into staging; Commit needs it to work
	// out what changed. It is only set by NewStagingWorkspace.
	manifest manifest
	// linked holds the paths, relative to Root, of directories that were linked
	// rather than copied (see linkedDirs). Commit never writes into them.
	linked map[string]bool
}

// NewStagingWorkspace creates a temporary shadow copy of the target's build root.
// Everything except .git is copied, and the state of each copied entry is recorded
// so Commit can write back only what changed. Dependency directories such as
// node_modules are linked instead of copied, unless they contain the target.
func NewStagingWorkspace(originalPath string) (*StagingWorkspace, error) {
	return newStagingWorkspace(originalPath, BuildRoot)
}

// NewStagingWorkspaceAt stages the target directory on its own, as its own build root, instead
// of searching for one above it. It is for a target that is becoming a project root, such as an
// empty directory being scaffolded: its build root would otherwise be whatever module or
// workspace happens to contain it. The target must exist.
func NewStagingWorkspaceAt(originalPath string) (*StagingWorkspace, error) {
	return newStagingWorkspace(originalPath, func(target string) (string, error) {
		info, err := os.Stat(target)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("%s is not a directory", target)
		}
		return target, nil
	})
}

// newStagingWorkspace stages the build root that buildRoot returns for the canonical target.
func newStagingWorkspace(originalPath string, buildRoot func(target string) (string, error)) (*StagingWorkspace, error) {
	absOriginal, err := filepath.Abs(originalPath)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve absolute path for %s: %w", originalPath, err)
	}
	target, err := canonicalPath(absOriginal)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve %s: %w", originalPath, err)
	}
	root, err := buildRoot(target)
	if err != nil {
		return nil, fmt.Errorf("failed to find the build root of %s: %w", originalPath, err)
	}
	targetRel, err := filepath.Rel(root, target)
	if err != nil {
		return nil, fmt.Errorf("failed to locate %s inside %s: %w", target, root, err)
	}

	runID := uuid.New().String()
	stagingRoot := filepath.Join(os.TempDir(), fmt.Sprintf("arch-tx-%s", runID))

	// Never link the target or a directory that contains it: writes there must stay in staging.
	link := func(rel string) bool {
		return linkedDirs[filepath.Base(rel)] &&
			targetRel != rel && !strings.HasPrefix(targetRel, rel+string(filepath.Separator))
	}
	m, linked, err := copyTree(root, stagingRoot, link)
	if err != nil {
		_ = os.RemoveAll(stagingRoot)
		return nil, fmt.Errorf("failed to copy repository to staging: %w", err)
	}
	linkedSet := make(map[string]bool, len(linked))
	for _, rel := range linked {
		linkedSet[rel] = true
	}

	return &StagingWorkspace{
		OriginalPath: absOriginal,
		StagingPath:  filepath.Join(stagingRoot, targetRel),
		Root:         root,
		StagingRoot:  stagingRoot,
		manifest:     m,
		linked:       linkedSet,
	}, nil
}

// typeScriptLayers are the target directories generated TypeScript lives in. Only type errors
// there fail verification; the rest of the target is left to its own tooling.
var typeScriptLayers = []string{"domain", "application", "adapters", "presenters", "app"}

// Verify runs tests inside the staging workspace to ensure changes are valid.
// The dependency rule is checked first, so a layer that imports outward fails even when it
// compiles. A TypeScript target is then type-checked, because its test runner only strips types.
// A Go target is tested with relative go.work and go.mod paths that leave the build root
// pointed at the originals (see goTool); that needs Root, which NewStagingWorkspace sets.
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
		// Relative go.work and go.mod paths that leave the build root must still find the originals.
		tool, err := s.goTool()
		if err != nil {
			return fmt.Errorf("shadow staging verification failed:\n%w", err)
		}
		defer tool.cleanup()
		// A target inside a module may hold no Go packages: before anything is generated,
		// or after a destroy removed the last file. go test fails when ./... matches nothing.
		packages, err := goPackages(tool)
		if err != nil {
			return fmt.Errorf("shadow staging verification failed:\n%w", err)
		}
		if len(packages) == 0 {
			return nil
		}
		cmd = tool.command("test", "-race", "./...")
	}
	cmd.Dir = s.StagingPath

	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("shadow staging verification failed:\n%s\n%w", string(out), err)
	}
	return nil
}

// goPackages lists the Go packages ./... matches in the tool's directory.
func goPackages(tool goTool) ([]string, error) {
	cmd := tool.command("list", "./...")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("listing packages: %s\n%w", stderr.String(), err)
	}
	return strings.Fields(string(out)), nil
}

// Commit writes what staging changed back onto the original build root: entries
// added or modified in staging are written (files atomically, with their mode),
// and entries removed from staging are deleted. Everything else in the original,
// including .git, linked directories and anything created there after staging was
// copied, is left alone.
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

// Cleanup removes the temporary staging directory. Linked directories are removed
// as links; what they point to is not touched.
func (s *StagingWorkspace) Cleanup() error {
	dir := s.StagingRoot
	if dir == "" {
		dir = s.StagingPath
	}
	if !strings.HasPrefix(dir, os.TempDir()) {
		return fmt.Errorf("safety check failed: refusing to delete non-temp directory %s", dir)
	}
	return os.RemoveAll(dir)
}
