// Copyright (c) matttrach

package workspace_client

import (
	"fmt"
	"path/filepath"
	"sync"

	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
)

// OsWorkspaceClient stages changes on disk using the coordinator package.
// It keeps each open workspace, keyed by its staging path, until Cleanup, because
// Commit needs the snapshot taken when the workspace was opened. The zero value is
// ready to use.
type OsWorkspaceClient struct {
	open sync.Map // staging path -> *coordinator.StagingWorkspace
}

var _ WorkspaceClient = &OsWorkspaceClient{} // make sure the OsWorkspaceClient implements the WorkspaceClient

func (c *OsWorkspaceClient) Open(target string) (string, func(), error) {
	release, err := coordinator.Global.Lock(target)
	if err != nil {
		return "", nil, fmt.Errorf("file lock error: %w", err)
	}
	sw, err := coordinator.NewStagingWorkspace(target)
	if err != nil {
		release()
		return "", nil, fmt.Errorf("staging error: %w", err)
	}
	c.open.Store(sw.StagingPath, sw)
	return sw.StagingPath, release, nil
}

func (c *OsWorkspaceClient) Verify(staging string, language string) error {
	sw := &coordinator.StagingWorkspace{StagingPath: staging}
	return sw.Verify(language)
}

func (c *OsWorkspaceClient) Commit(staging string, target string) error {
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return fmt.Errorf("failed to resolve absolute path for %s: %w", target, err)
	}
	v, ok := c.open.Load(staging)
	if !ok {
		return fmt.Errorf("no open staging workspace at %s", staging)
	}
	sw, ok := v.(*coordinator.StagingWorkspace)
	if !ok {
		return fmt.Errorf("unexpected staging workspace type %T at %s", v, staging)
	}
	if sw.OriginalPath != absTarget {
		return fmt.Errorf("staging workspace %s was opened for %s, not %s", staging, sw.OriginalPath, absTarget)
	}
	return sw.Commit()
}

func (c *OsWorkspaceClient) Cleanup(staging string) error {
	c.open.Delete(staging)
	sw := &coordinator.StagingWorkspace{StagingPath: staging}
	return sw.Cleanup()
}
