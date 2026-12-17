// Copyright matttrach 2026

package workspace_client

import (
	"fmt"
	"log"
	"path/filepath"
	"sync"
	"time"

	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
)

// logTiming writes how long a step took to Terraform's log at DEBUG level (TF_LOG=DEBUG),
// so a slow apply shows whether the time goes to waiting for the target's lock, copying
// it to the staging area, verifying it or copying the changes back.
func logTiming(step string, target string, start time.Time) {
	log.Printf("[DEBUG] arch: %s %s took %s", step, target, time.Since(start).Round(time.Millisecond))
}

// OsWorkspaceClient stages changes on disk using the coordinator package.
// It keeps each open workspace, keyed by the staged target path, until Cleanup, because
// Commit needs the snapshot taken when the workspace was opened and Cleanup needs to
// remove the whole staged build root. The zero value is ready to use.
type OsWorkspaceClient struct {
	open sync.Map // staged target path -> *coordinator.StagingWorkspace
}

var _ WorkspaceClient = &OsWorkspaceClient{} // make sure the OsWorkspaceClient implements the WorkspaceClient

func (c *OsWorkspaceClient) Open(target string) (string, func(), error) {
	start := time.Now()
	release, err := coordinator.Global.Lock(target)
	if err != nil {
		return "", nil, fmt.Errorf("file lock error: %w", err)
	}
	logTiming("waiting for the lock on", target, start)
	start = time.Now()
	sw, err := coordinator.NewStagingWorkspace(target)
	if err != nil {
		release()
		return "", nil, fmt.Errorf("staging error: %w", err)
	}
	logTiming("staging", target, start)
	c.open.Store(sw.StagingPath, sw)
	return sw.StagingPath, release, nil
}

func (c *OsWorkspaceClient) Verify(staging string, language string) error {
	sw, err := c.lookup(staging)
	if err != nil {
		// Not opened here: verify the directory on its own, without its original build root.
		sw = &coordinator.StagingWorkspace{StagingPath: staging}
	}
	defer logTiming("verifying", staging, time.Now())
	return sw.Verify(language)
}

func (c *OsWorkspaceClient) Commit(staging string, target string) error {
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return fmt.Errorf("failed to resolve absolute path for %s: %w", target, err)
	}
	sw, err := c.lookup(staging)
	if err != nil {
		return err
	}
	if sw.OriginalPath != absTarget {
		return fmt.Errorf("staging workspace %s was opened for %s, not %s", staging, sw.OriginalPath, absTarget)
	}
	defer logTiming("committing to", absTarget, time.Now())
	return sw.Commit()
}

func (c *OsWorkspaceClient) Cleanup(staging string) error {
	sw, err := c.lookup(staging)
	if err != nil {
		// Not opened here, or already cleaned up: remove the directory itself.
		sw = &coordinator.StagingWorkspace{StagingPath: staging}
	}
	c.open.Delete(staging)
	return sw.Cleanup()
}

// lookup returns the workspace Open staged at the given target path.
func (c *OsWorkspaceClient) lookup(staging string) (*coordinator.StagingWorkspace, error) {
	v, ok := c.open.Load(staging)
	if !ok {
		return nil, fmt.Errorf("no open staging workspace at %s", staging)
	}
	sw, ok := v.(*coordinator.StagingWorkspace)
	if !ok {
		return nil, fmt.Errorf("unexpected staging workspace type %T at %s", v, staging)
	}
	return sw, nil
}
