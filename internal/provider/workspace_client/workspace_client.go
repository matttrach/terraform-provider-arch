// Copyright matttrach 2026

// Package workspace_client wraps the transactional staging workflow
// (lock, copy, verify, commit, cleanup) behind a small interface so resources
// can be unit-tested with an in-memory implementation.
package workspace_client

type WorkspaceClient interface {
	// Open locks the target's workspace, stages the target's build root (so a target in a
	// subdirectory of a module still sees its go.mod or package.json) and returns the
	// target's directory inside staging to write into.
	// The caller must call release (and Cleanup) when done, even on error paths after Open succeeds.
	Open(target string) (staging string, release func(), err error)
	// Verify runs the target's own test suite inside the staging directory.
	Verify(staging string, language string) error
	// Commit writes what changed in staging back onto the target's build root. It
	// writes nothing and returns an error if any of those files changed since Open.
	Commit(staging string, target string) error
	// Cleanup removes everything Open staged.
	Cleanup(staging string) error
}
