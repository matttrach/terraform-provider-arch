// Copyright (c) HashiCorp, Inc.

package workspace_client

import (
	"fmt"
	"path/filepath"

	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
)

// OsWorkspaceClient stages changes on disk using the coordinator package.
type OsWorkspaceClient struct{}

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
	sw := &coordinator.StagingWorkspace{OriginalPath: absTarget, StagingPath: staging}
	return sw.Commit()
}

func (c *OsWorkspaceClient) Cleanup(staging string) error {
	sw := &coordinator.StagingWorkspace{StagingPath: staging}
	return sw.Cleanup()
}
