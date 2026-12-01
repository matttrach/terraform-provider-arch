// Copyright (c) matttrach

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
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", dir, err)
	}

	for current := abs; ; {
		goMod := filepath.Join(current, "go.mod")
		data, err := os.ReadFile(goMod) // #nosec G304 -- path is derived from the target repository directory
		switch {
		case err == nil:
			path := modfile.ModulePath(data)
			if path == "" {
				return "", fmt.Errorf("%s has no module directive", goMod)
			}
			return path, nil
		case !errors.Is(err, fs.ErrNotExist):
			return "", fmt.Errorf("reading %s: %w", goMod, err)
		}

		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("no go.mod found at or above %s", abs)
		}
		current = parent
	}
}
