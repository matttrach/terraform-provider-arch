// Copyright matttrach 2026

package coordinator

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/mod/modfile"
)

// goTool runs the go command in a staged target. Staging copies the build root somewhere else,
// so a relative path in go.work or go.mod that leaves the build root, such as
// `replace example.com/billing => ../billing` pointing at a sibling repository, would resolve
// next to the staging copy instead of next to the original. goTool points such paths back at
// the original through an alternate go.work (GOWORK) or go.mod (-modfile) written outside
// staging, so the target's own files are never changed and nothing extra is committed.
type goTool struct {
	dir     string   // the staged target, where the go command runs
	flags   []string // build flags for every subcommand, such as -modfile
	env     []string // environment added to the current one, such as GOWORK
	cleanup func()   // removes the alternate files; never nil
}

// command returns the go command for the subcommand sub with the tool's flags, then args.
func (g goTool) command(sub string, args ...string) *exec.Cmd {
	cmd := exec.Command("go", append(append([]string{sub}, g.flags...), args...)...) // #nosec G204 -- the arguments are built by the provider
	cmd.Dir = g.dir
	if len(g.env) > 0 {
		// Environ includes the PWD that matches Dir, so the go command sees the same,
		// unresolved staging path as the alternate files. When a key is repeated, exec
		// uses the last value.
		cmd.Env = append(cmd.Environ(), g.env...)
	}
	return cmd
}

// goTool prepares the go command for the staged target. When the workspace has no build root
// (it wasn't opened with NewStagingWorkspace), or no relative path leaves it, the go command
// runs unchanged. Call cleanup when done.
//
// In workspace mode (a go.work in the staged build root, and GOWORK unset), every relative
// `use` and `replace` path in go.work is made absolute, because the alternate go.work lives in
// another directory: paths inside the build root point into staging, paths that leave it point
// at the original. In module mode (no go.work, or GOWORK=off), relative `replace` paths in the
// target's go.mod that leave the build root point at the original; the go command still resolves
// the others against the staged module. Nothing changes when GOWORK names a go.work of its own
// choosing, or when the module is vendored, since vendored builds don't read replacement
// directories.
func (s *StagingWorkspace) goTool() (goTool, error) {
	tool := goTool{dir: s.StagingPath, cleanup: func() {}}
	if s.Root == "" || s.StagingRoot == "" {
		return tool, nil
	}
	gowork := os.Getenv("GOWORK")
	if gowork != "" && gowork != "off" {
		return tool, nil
	}
	if gowork == "" {
		if work, ok := s.nearest("go.work"); ok {
			return s.workTool(tool, work)
		}
	}
	if goMod, ok := s.nearest("go.mod"); ok {
		return s.modTool(tool, goMod)
	}
	return tool, nil
}

// nearest returns the nearest file called name at or above the staged target, without going
// above the staged build root.
func (s *StagingWorkspace) nearest(name string) (string, bool) {
	for dir := s.StagingPath; ; dir = filepath.Dir(dir) {
		if p := filepath.Join(dir, name); exists(p) {
			return p, true
		}
		if dir == s.StagingRoot || !within(s.StagingRoot, dir) {
			return "", false
		}
	}
}

// workTool makes every relative path in the staged go.work absolute in an alternate go.work.
func (s *StagingWorkspace) workTool(tool goTool, work string) (goTool, error) {
	dir := filepath.Dir(work)
	if vendored(dir) {
		return tool, nil
	}
	data, err := os.ReadFile(work) // #nosec G304 -- path is inside the staging copy
	if err != nil {
		return tool, fmt.Errorf("reading %s: %w", work, err)
	}
	f, err := modfile.ParseWork(work, data, nil)
	if err != nil {
		return tool, fmt.Errorf("parsing %s: %w", work, err)
	}
	changed := false
	var uses []string
	for _, u := range f.Use {
		// Unlike replacements, use paths need no ./ prefix to be relative.
		if !filepath.IsAbs(u.Path) {
			uses = append(uses, u.Path)
		}
	}
	for _, use := range uses {
		abs, _ := s.resolve(dir, use)
		if err := f.DropUse(use); err != nil {
			return tool, fmt.Errorf("rewriting %s: %w", work, err)
		}
		if err := f.AddUse(abs, ""); err != nil {
			return tool, fmt.Errorf("rewriting %s: %w", work, err)
		}
		changed = true
	}
	for _, r := range relativeReplaces(f.Replace) {
		abs, _ := s.resolve(dir, r.New.Path)
		if err := f.AddReplace(r.Old.Path, r.Old.Version, abs, ""); err != nil {
			return tool, fmt.Errorf("rewriting %s: %w", work, err)
		}
		changed = true
	}
	if !changed {
		return tool, nil
	}
	f.Cleanup()
	alt, cleanup, err := writeAlternate(work, "go.work", modfile.Format(f.Syntax))
	if err != nil {
		return tool, err
	}
	tool.env = []string{"GOWORK=" + alt}
	tool.cleanup = cleanup
	return tool, nil
}

// modTool points the relative replace paths in the staged go.mod that leave the build root at
// the original, in an alternate go.mod.
func (s *StagingWorkspace) modTool(tool goTool, goMod string) (goTool, error) {
	dir := filepath.Dir(goMod)
	if vendored(dir) {
		return tool, nil
	}
	data, err := os.ReadFile(goMod) // #nosec G304 -- path is inside the staging copy
	if err != nil {
		return tool, fmt.Errorf("reading %s: %w", goMod, err)
	}
	f, err := modfile.Parse(goMod, data, nil)
	if err != nil {
		return tool, fmt.Errorf("parsing %s: %w", goMod, err)
	}
	changed := false
	for _, r := range relativeReplaces(f.Replace) {
		abs, staged := s.resolve(dir, r.New.Path)
		if staged {
			continue
		}
		if err := f.AddReplace(r.Old.Path, r.Old.Version, abs, ""); err != nil {
			return tool, fmt.Errorf("rewriting %s: %w", goMod, err)
		}
		changed = true
	}
	if !changed {
		return tool, nil
	}
	f.Cleanup()
	out, err := f.Format()
	if err != nil {
		return tool, fmt.Errorf("rewriting %s: %w", goMod, err)
	}
	alt, cleanup, err := writeAlternate(goMod, "go.mod", out)
	if err != nil {
		return tool, err
	}
	// The go command reads go.sum from beside the alternate go.mod.
	tool.flags = []string{"-modfile=" + alt}
	tool.cleanup = cleanup
	return tool, nil
}

// resolve resolves the relative path rel, found in a file in the staged directory dir. When it
// stays inside the staged build root, it returns the staged path and true; otherwise the path it
// has next to the original, and false.
func (s *StagingWorkspace) resolve(dir string, rel string) (string, bool) {
	staged := filepath.Join(dir, filepath.FromSlash(rel))
	if within(s.StagingRoot, staged) {
		return staged, true
	}
	inside, err := filepath.Rel(s.StagingRoot, dir)
	if err != nil {
		// Unreachable: dir is inside the staged build root.
		return staged, true
	}
	return filepath.Join(s.Root, inside, filepath.FromSlash(rel)), false
}

// relativeReplaces returns copies of the replace directives whose replacement is a relative directory.
func relativeReplaces(replaces []*modfile.Replace) []modfile.Replace {
	var relative []modfile.Replace
	for _, r := range replaces {
		if isRelativeDir(r.New.Path) {
			relative = append(relative, *r)
		}
	}
	return relative
}

// isRelativeDir reports whether p is a relative directory path, as go.mod and go.work write them.
func isRelativeDir(p string) bool {
	return modfile.IsDirectoryPath(p) && !filepath.IsAbs(p)
}

// within reports whether p is root or inside it. Both are clean absolute paths.
func within(root string, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// vendored reports whether the module or workspace in dir builds from its vendor directory.
func vendored(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "vendor", "modules.txt"))
	return err == nil
}

// writeAlternate writes content as name in a new temporary directory outside staging, beside a
// copy of the checksum file of src (go.sum for go.mod, go.work.sum for go.work) if there is one.
// It returns the alternate file and a function that removes the directory.
func writeAlternate(src string, name string, content []byte) (string, func(), error) {
	dir, err := os.MkdirTemp("", "arch-go-")
	if err != nil {
		return "", nil, fmt.Errorf("creating the alternate %s: %w", name, err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	alt := filepath.Join(dir, name)
	if err := os.WriteFile(alt, content, 0600); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("writing the alternate %s: %w", name, err)
	}
	sumName := "go.sum"
	if name == "go.work" {
		sumName = "go.work.sum"
	}
	sum, err := os.ReadFile(filepath.Join(filepath.Dir(src), sumName)) // #nosec G304 -- path is inside the staging copy
	switch {
	case err == nil:
		if err := os.WriteFile(filepath.Join(dir, sumName), sum, 0600); err != nil {
			cleanup()
			return "", nil, fmt.Errorf("writing the alternate %s: %w", sumName, err)
		}
	case !errors.Is(err, fs.ErrNotExist):
		cleanup()
		return "", nil, fmt.Errorf("reading %s: %w", sumName, err)
	}
	return alt, cleanup, nil
}
