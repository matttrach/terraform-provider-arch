// Copyright (c) matttrach

// Package workspace_client wraps the transactional staging workflow
// (lock, copy, verify, commit, cleanup) behind a small interface so resources
// can be unit-tested with an in-memory implementation.
package workspace_client

type WorkspaceClient interface {
	// Open locks the target and returns a staging directory to write into.
	// The caller must call release (and Cleanup) when done, even on error paths after Open succeeds.
	Open(target string) (staging string, release func(), err error)
	// Verify runs the target's own test suite inside the staging directory.
	Verify(staging string, language string) error
	// Commit writes what changed in the staging directory back onto the target. It
	// writes nothing and returns an error if the target changed since Open.
	Commit(staging string, target string) error
	// Cleanup removes the staging directory.
	Cleanup(staging string) error
}
