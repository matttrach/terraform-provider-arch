// Copyright matttrach 2026

package go_ast

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/mod/modfile"
)

// ModulePath returns the module path declared by the nearest go.mod file at
// or above dir. dir does not need to exist yet, which lets callers resolve the
// module for a file they are about to create.
func ModulePath(dir string) (string, error) {
	path, _, _, err := findModule(dir)
	return path, err
}

// ImportPath returns the Go import path of dir: the module path declared by the nearest
// go.mod file at or above dir, joined with dir's path inside that module. It is the module
// path itself when dir is the module root. Like ModulePath, dir does not need to exist yet.
func ImportPath(dir string) (string, error) {
	module, moduleDir, abs, err := findModule(dir)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(moduleDir, abs)
	if err != nil {
		return "", fmt.Errorf("resolving %s inside module %s: %w", abs, module, err)
	}
	if rel == "." {
		return module, nil
	}
	return module + "/" + filepath.ToSlash(rel), nil
}

// findModule returns the module path declared by the nearest go.mod file at or above dir,
// the directory holding that go.mod, and dir made absolute.
func findModule(dir string) (module, moduleDir, abs string, err error) {
	abs, err = filepath.Abs(dir)
	if err != nil {
		return "", "", "", fmt.Errorf("resolving %s: %w", dir, err)
	}

	for current := abs; ; {
		goMod := filepath.Join(current, "go.mod")
		data, err := os.ReadFile(goMod) // #nosec G304 -- path is derived from the target repository directory
		switch {
		case err == nil:
			path := modfile.ModulePath(data)
			if path == "" {
				return "", "", "", fmt.Errorf("%s has no module directive", goMod)
			}
			return path, current, abs, nil
		case !errors.Is(err, fs.ErrNotExist):
			return "", "", "", fmt.Errorf("reading %s: %w", goMod, err)
		}

		parent := filepath.Dir(current)
		if parent == current {
			return "", "", "", fmt.Errorf("no go.mod found at or above %s", abs)
		}
		current = parent
	}
}
