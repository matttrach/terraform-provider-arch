// Copyright matttrach 2026

package coordinator

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/gofrs/flock"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// Global instance. In a real provider, you might want this to be part of the provider's
// configured state/data rather than a raw global, but a global is often sufficient
// given Terraform runs one provider process per apply.
var Global *FileCoordinator

func init() {
	Global = New()
}

// FileCoordinator manages workspace locks to prevent concurrent resources, in this
// process or another provider process, from racing on reads/writes to the same target.
type FileCoordinator struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
	Specs map[string][]ir.Scenario
}

func New() *FileCoordinator {
	return &FileCoordinator{
		locks: make(map[string]*sync.Mutex),
		Specs: make(map[string][]ir.Scenario),
	}
}

func (c *FileCoordinator) SetSpec(lockID string, scenarios []ir.Scenario) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Specs[lockID] = scenarios
}

func (c *FileCoordinator) GetSpec(lockID string) ([]ir.Scenario, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	scenarios, ok := c.Specs[lockID]
	return scenarios, ok
}

// Lock blocks until an exclusive lock is acquired for the workspace containing path
// (see WorkspaceRoot), so targets that share a repository serialize with each other.
// The lock holds across processes: Terraform runs one provider process per provider
// configuration, so two aliases never share this FileCoordinator. An in-process mutex
// is taken first, then an OS file lock in the temp directory, which the OS releases if
// the process dies. It returns a release function that must be called when the
// operation is complete.
func (c *FileCoordinator) Lock(path string) (release func(), err error) {
	root, err := WorkspaceRoot(path)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	rootLock, ok := c.locks[root]
	if !ok {
		rootLock = &sync.Mutex{}
		c.locks[root] = rootLock
	}
	c.mu.Unlock()

	rootLock.Lock()

	fileLock := flock.New(LockFile(root))
	if err := fileLock.Lock(); err != nil {
		rootLock.Unlock()
		return nil, fmt.Errorf("failed to lock workspace %s: %w", root, err)
	}

	release = func() {
		_ = fileLock.Unlock()
		rootLock.Unlock()
	}

	return release, nil
}

// LockFile is the OS lock file for a workspace root. It lives in the temp directory so
// nothing is written into the user's repository; the name is a hash of the root.
func LockFile(root string) string {
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(os.TempDir(), "arch-lock-"+hex.EncodeToString(sum[:8])+".lock")
}

// WorkspaceRoot returns the canonical root of the workspace that contains path: the
// nearest directory at or above it that holds a .git entry (a directory, or a file for
// worktrees and submodules), or the canonical path itself when there is none.
func WorkspaceRoot(path string) (string, error) {
	canonical, err := canonicalPath(path)
	if err != nil {
		return "", err
	}
	if root, ok := gitRoot(canonical); ok {
		return root, nil
	}
	return canonical, nil
}

// BuildRoot returns the canonical directory to stage for the target at path: the smallest
// directory the target's build and test tools need to see. Searching up from the target,
// without going above its WorkspaceRoot, it is the first of:
//
//   - the nearest workspace root: a directory with a go.work file (a Go workspace), a
//     pnpm-workspace.yaml, or a package.json that declares workspaces (an npm, Yarn or pnpm
//     workspace, whose dependencies are hoisted there),
//   - the nearest directory with a go.mod or package.json file (the target's module or package),
//   - the target itself.
//
// Outside a git repository the WorkspaceRoot is the target, so the target itself is staged.
// The build root is always inside the WorkspaceRoot, so the workspace lock covers it.
func BuildRoot(path string) (string, error) {
	canonical, err := canonicalPath(path)
	if err != nil {
		return "", err
	}
	bound, err := WorkspaceRoot(canonical)
	if err != nil {
		return "", err
	}
	var workspace, module string
	for dir := canonical; ; dir = filepath.Dir(dir) {
		if workspace == "" && (exists(filepath.Join(dir, "go.work")) || isPackageWorkspace(dir)) {
			workspace = dir
		}
		if module == "" && (exists(filepath.Join(dir, "go.mod")) || exists(filepath.Join(dir, "package.json"))) {
			module = dir
		}
		if dir == bound || filepath.Dir(dir) == dir {
			break
		}
	}
	switch {
	case workspace != "":
		return workspace, nil
	case module != "":
		return module, nil
	default:
		return canonical, nil
	}
}

// canonicalPath returns path made absolute with symlinks resolved. A path that doesn't
// exist yet is only made absolute.
func canonicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if canonical, err := filepath.EvalSymlinks(abs); err == nil {
		return canonical, nil
	}
	// A path that doesn't exist yet can't be resolved; keep it absolute.
	return abs, nil
}

// gitRoot returns the nearest directory at or above dir that holds a .git entry.
func gitRoot(dir string) (string, bool) {
	for {
		if exists(filepath.Join(dir, ".git")) {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// isPackageWorkspace reports whether dir is the root of a JavaScript package workspace: it has
// a pnpm-workspace.yaml, or a package.json with a "workspaces" field.
func isPackageWorkspace(dir string) bool {
	if exists(filepath.Join(dir, "pnpm-workspace.yaml")) {
		return true
	}
	data, err := os.ReadFile(filepath.Join(dir, "package.json")) // #nosec G304 -- path is derived from the target repository directory
	if err != nil {
		return false
	}
	var pkg struct {
		Workspaces json.RawMessage `json:"workspaces"`
	}
	return json.Unmarshal(data, &pkg) == nil && len(pkg.Workspaces) > 0 && string(pkg.Workspaces) != "null"
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
