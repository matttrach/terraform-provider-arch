// Copyright (c) matttrach

package coordinator

import (
	"crypto/sha256"
	"encoding/hex"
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
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	canonical, err := filepath.EvalSymlinks(abs)
	if err != nil {
		// If the path doesn't exist yet, EvalSymlinks fails. Fall back to just Abs.
		canonical = abs
	}
	for dir := canonical; ; {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return canonical, nil
		}
		dir = parent
	}
}
