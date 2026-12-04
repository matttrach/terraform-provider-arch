// Copyright matttrach 2026

package project_client

import (
	"github.com/matttrach/terraform-provider-arch/internal/scaffold"
)

// MemoryProjectClient keeps projects in memory instead of on disk. Files maps a target to the
// files it holds, by path. Set CreateErr or DeleteErr to simulate failures.
type MemoryProjectClient struct {
	Files     map[string]map[string][]byte
	CreateErr error
	DeleteErr error

	Installed []string // targets Create installed dependencies in
	Deleted   []string // targets Delete was called for
}

var _ ProjectClient = &MemoryProjectClient{} // make sure the MemoryProjectClient implements the ProjectClient

func (c *MemoryProjectClient) target(target string) map[string][]byte {
	if c.Files == nil {
		c.Files = map[string]map[string][]byte{}
	}
	if c.Files[target] == nil {
		c.Files[target] = map[string][]byte{}
	}
	return c.Files[target]
}

func (c *MemoryProjectClient) Create(target string, spec scaffold.Spec, install bool) (Result, error) {
	if c.CreateErr != nil {
		return Result{}, c.CreateErr
	}
	files, err := scaffold.Files(spec)
	if err != nil {
		return Result{}, err
	}
	existing := c.target(target)
	var result Result
	for _, f := range files {
		if _, ok := existing[f.Path]; ok {
			result.Skipped = append(result.Skipped, f.Path)
			continue
		}
		existing[f.Path] = f.Content
		result.Written = append(result.Written, WrittenFile{Path: f.Path, SHA256: Sum(f.Content)})
	}
	if install && spec.Language == "typescript" {
		c.Installed = append(c.Installed, target)
	}
	return result, nil
}

func (c *MemoryProjectClient) Exists(target string, language string) (bool, error) {
	_, ok := c.target(target)[scaffold.Manifest(language)]
	return ok, nil
}

func (c *MemoryProjectClient) Delete(target string, _ string, files []WrittenFile, _ bool) ([]string, error) {
	if c.DeleteErr != nil {
		return nil, c.DeleteErr
	}
	c.Deleted = append(c.Deleted, target)
	existing := c.target(target)
	var kept []string
	for _, f := range files {
		content, ok := existing[f.Path]
		if !ok {
			continue
		}
		if Sum(content) != f.SHA256 {
			kept = append(kept, f.Path)
			continue
		}
		delete(existing, f.Path)
	}
	return kept, nil
}
