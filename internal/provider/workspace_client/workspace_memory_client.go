// Copyright (c) HashiCorp, Inc.

package workspace_client

// MemoryWorkspaceClient records the workflow calls instead of touching disk.
// Open returns the target itself as the staging path, so a memory code client
// sees the same paths whether or not a transaction is in flight.
// Set VerifyErr or CommitErr to simulate failures.
type MemoryWorkspaceClient struct {
	VerifyErr error
	CommitErr error

	Opened    []string
	Verified  []string
	Committed []string
	Cleaned   []string
	Released  int
}

var _ WorkspaceClient = &MemoryWorkspaceClient{} // make sure the MemoryWorkspaceClient implements the WorkspaceClient

func (c *MemoryWorkspaceClient) Open(target string) (string, func(), error) {
	c.Opened = append(c.Opened, target)
	return target, func() { c.Released++ }, nil
}

func (c *MemoryWorkspaceClient) Verify(staging string, _ string) error {
	c.Verified = append(c.Verified, staging)
	return c.VerifyErr
}

func (c *MemoryWorkspaceClient) Commit(_ string, target string) error {
	if c.CommitErr != nil {
		return c.CommitErr
	}
	c.Committed = append(c.Committed, target)
	return nil
}

func (c *MemoryWorkspaceClient) Cleanup(staging string) error {
	c.Cleaned = append(c.Cleaned, staging)
	return nil
}
