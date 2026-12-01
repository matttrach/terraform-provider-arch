// Copyright (c) HashiCorp, Inc.

package coordinator

import (
	"path/filepath"
	"sync"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// Global instance. In a real provider, you might want this to be part of the provider's
// configured state/data rather than a raw global, but a global is often sufficient
// given Terraform runs one provider process per apply.
var Global *FileCoordinator

func init() {
	Global = New()
}

// FileCoordinator manages in-memory file locks to prevent concurrent resources
// from racing on reads/writes to the same target file.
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

// Lock blocks until an exclusive lock is acquired for the given file path.
// It returns a release function that must be called when the file operation is complete.
func (c *FileCoordinator) Lock(path string) (release func(), err error) {
	// Resolve symlinks and clean the path to ensure canonical keys.
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	canonicalPath, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		// If the file doesn't exist yet, EvalSymlinks fails. Fallback to just Abs.
		canonicalPath = absPath
	}

	c.mu.Lock()
	fileLock, ok := c.locks[canonicalPath]
	if !ok {
		fileLock = &sync.Mutex{}
		c.locks[canonicalPath] = fileLock
	}
	c.mu.Unlock()

	// Acquire the lock for this specific file
	fileLock.Lock()

	release = func() {
		fileLock.Unlock()
	}

	return release, nil
}
