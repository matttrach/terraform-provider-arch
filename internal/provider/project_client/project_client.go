// Copyright matttrach 2026

// Package project_client scaffolds, inspects and removes the project an arch_project manages,
// behind an interface so the resource can be unit-tested with an in-memory implementation.
package project_client

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/matttrach/terraform-provider-arch/internal/scaffold"
)

// WrittenFile is a file the provider wrote, with the SHA-256 of what it wrote. Path is
// relative to the project root and uses forward slashes.
type WrittenFile struct {
	Path   string
	SHA256 string
}

// Result is what Create did.
type Result struct {
	// Written are the files Create wrote, in scaffold order.
	Written []WrittenFile
	// Skipped are the files that already existed and were left alone.
	Skipped []string
}

type ProjectClient interface {
	// Create scaffolds the project into target, creating the directory if needed. Files that
	// already exist are skipped, never overwritten. When install is set, the project's
	// dependencies are installed. The new project's own test suite must pass before anything
	// is written to target.
	Create(target string, spec scaffold.Spec, install bool) (Result, error)
	// Exists reports whether target holds the language's project manifest.
	Exists(target string, language string) (bool, error)
	// Delete removes the given files from target, unless they changed since they were written,
	// and the installed dependencies when install is set. It returns the files it kept.
	Delete(target string, language string, files []WrittenFile, install bool) (kept []string, err error)
}

// Sum is the hex SHA-256 of content.
func Sum(content []byte) string {
	s := sha256.Sum256(content)
	return hex.EncodeToString(s[:])
}
