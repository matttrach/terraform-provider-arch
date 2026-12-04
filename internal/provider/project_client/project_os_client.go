// Copyright matttrach 2026

package project_client

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"

	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
	"github.com/matttrach/terraform-provider-arch/internal/scaffold"
)

// OsProjectClient scaffolds projects on disk. The zero value is ready to use.
type OsProjectClient struct{}

var _ ProjectClient = &OsProjectClient{} // make sure the OsProjectClient implements the ProjectClient

// Create stages the target on its own (see coordinator.NewStagingWorkspaceAt), writes the
// missing files and installs dependencies there, verifies the result and commits it back.
func (c *OsProjectClient) Create(target string, spec scaffold.Spec, install bool) (Result, error) {
	files, err := scaffold.Files(spec)
	if err != nil {
		return Result{}, err
	}
	// The directory is created before locking so the lock is taken on its canonical path,
	// the same one every other resource generating into it locks.
	if err := os.MkdirAll(target, 0o750); err != nil {
		return Result{}, fmt.Errorf("creating %s: %w", target, err)
	}
	release, err := coordinator.Global.Lock(target)
	if err != nil {
		return Result{}, fmt.Errorf("file lock error: %w", err)
	}
	defer release()

	sw, err := coordinator.NewStagingWorkspaceAt(target)
	if err != nil {
		return Result{}, fmt.Errorf("staging error: %w", err)
	}
	defer func() { _ = sw.Cleanup() }()

	var result Result
	for _, f := range files {
		dest := filepath.Join(sw.StagingPath, filepath.FromSlash(f.Path))
		if _, err := os.Lstat(dest); err == nil {
			result.Skipped = append(result.Skipped, f.Path)
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return Result{}, fmt.Errorf("checking %s: %w", f.Path, err)
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
			return Result{}, fmt.Errorf("creating the directory of %s: %w", f.Path, err)
		}
		if err := os.WriteFile(dest, f.Content, 0o644); err != nil { // #nosec G306 -- project files are meant to be readable
			return Result{}, fmt.Errorf("writing %s: %w", f.Path, err)
		}
		result.Written = append(result.Written, WrittenFile{Path: f.Path, SHA256: Sum(f.Content)})
	}

	if install && spec.Language == "typescript" {
		cmd := exec.Command("npm", "install", "--no-audit", "--no-fund", "--no-update-notifier")
		cmd.Dir = sw.StagingPath
		if out, err := cmd.CombinedOutput(); err != nil {
			return Result{}, fmt.Errorf("npm install failed:\n%s\n%w", out, err)
		}
	}

	if err := sw.Verify(spec.Language); err != nil {
		return Result{}, err
	}
	if err := sw.Commit(); err != nil {
		return Result{}, err
	}
	return result, nil
}

func (c *OsProjectClient) Exists(target string, language string) (bool, error) {
	_, err := os.Stat(filepath.Join(target, scaffold.Manifest(language)))
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// installed are the paths npm install creates in a TypeScript project.
var installed = []string{"node_modules", "package-lock.json"}

// Delete removes the files that still hold what was written, then the directories that
// removing them left empty. The target directory itself is left in place.
func (c *OsProjectClient) Delete(target string, language string, files []WrittenFile, install bool) ([]string, error) {
	if _, err := os.Stat(target); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	release, err := coordinator.Global.Lock(target)
	if err != nil {
		return nil, fmt.Errorf("file lock error: %w", err)
	}
	defer release()

	var kept []string
	dirs := map[string]bool{}
	for _, f := range files {
		p := filepath.Join(target, filepath.FromSlash(f.Path))
		content, err := os.ReadFile(p) // #nosec G304 -- path is a file the provider wrote into the target
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return kept, fmt.Errorf("reading %s: %w", f.Path, err)
		}
		if Sum(content) != f.SHA256 {
			kept = append(kept, f.Path)
			continue
		}
		if err := os.Remove(p); err != nil {
			return kept, fmt.Errorf("removing %s: %w", f.Path, err)
		}
		for d := path.Dir(f.Path); d != "."; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	if install && language == "typescript" {
		for _, name := range installed {
			if err := os.RemoveAll(filepath.Join(target, name)); err != nil {
				return kept, fmt.Errorf("removing %s: %w", name, err)
			}
		}
	}

	// Deepest first, so a parent is only tried once its children are gone.
	ordered := make([]string, 0, len(dirs))
	for d := range dirs {
		ordered = append(ordered, d)
	}
	sort.Slice(ordered, func(i, j int) bool { return len(ordered[i]) > len(ordered[j]) })
	for _, d := range ordered {
		p := filepath.Join(target, filepath.FromSlash(d))
		if entries, err := os.ReadDir(p); err == nil && len(entries) == 0 {
			_ = os.Remove(p)
		}
	}
	return kept, nil
}
