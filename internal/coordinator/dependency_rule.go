// Copyright matttrach 2026

package coordinator

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ast/go_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

// ruledLayers are the target directories whose imports the dependency rule restricts. The
// composition root (cmd/ or app/) may import every layer, so it is not scanned.
var ruledLayers = []string{"domain", "application", "adapters", "presenters"}

// checkDependencyRule fails when a production source file in the layers imports an outer layer.
// Test files are skipped: they may reach outward to set up fakes and fixtures.
func checkDependencyRule(root, language string) error {
	var imports map[string][]string
	var err error
	if language == "typescript" {
		imports, err = typeScriptImports(root)
	} else {
		imports, err = goImports(root)
	}
	if err != nil {
		return err
	}

	files := make([]string, 0, len(imports))
	for file := range imports {
		files = append(files, file)
	}
	sort.Strings(files)
	var errs []error
	for _, file := range files {
		if err := validator.ValidateDependencyRule(file, imports[file]); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// goImports returns the in-target imports of each non-test Go file in the layers, keyed by the
// file's slash-separated path relative to root. Import paths are made relative to root's import
// path, which is the module path when root is the module root and a path inside the module when
// root is a subdirectory of it; imports from elsewhere and the standard library are dropped.
func goImports(root string) (map[string][]string, error) {
	module, err := go_ast.ImportPath(root)
	if err != nil {
		return nil, err
	}
	imports := make(map[string][]string)
	err = walkLayers(root, func(rel string) bool {
		return strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go")
	}, func(dir string) bool {
		// The go tool ignores these directories.
		name := filepath.Base(dir)
		return name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
	}, func(rel string) error {
		all, err := go_ast.Imports(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		var local []string
		for _, imp := range all {
			if imp == module {
				local = append(local, ".")
			} else if after, ok := strings.CutPrefix(imp, module+"/"); ok {
				local = append(local, after)
			}
		}
		imports[rel] = local
		return nil
	})
	return imports, err
}

// typeScriptImports returns the relative imports of each non-test TypeScript file in the layers,
// resolved to slash-separated paths relative to root and keyed by the file's path relative to
// root. Package imports and imports that leave root are dropped.
func typeScriptImports(root string) (map[string][]string, error) {
	var files []string
	err := walkLayers(root, isTypeScriptSource, func(dir string) bool {
		return filepath.Base(dir) == "node_modules"
	}, func(rel string) error {
		files = append(files, rel)
		return nil
	})
	if err != nil || len(files) == 0 {
		return nil, err
	}

	abs := make([]string, len(files))
	for i, rel := range files {
		abs[i] = filepath.Join(root, filepath.FromSlash(rel))
	}
	specifiers, err := ts_ast.Imports(abs)
	if err != nil {
		return nil, fmt.Errorf("listing TypeScript imports: %w", err)
	}

	imports := make(map[string][]string, len(files))
	for i, rel := range files {
		var local []string
		for _, spec := range specifiers[abs[i]] {
			if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
				continue
			}
			resolved := path.Join(path.Dir(rel), spec)
			if resolved == ".." || strings.HasPrefix(resolved, "../") {
				continue
			}
			local = append(local, resolved)
		}
		imports[rel] = local
	}
	return imports, nil
}

// isTypeScriptSource reports whether rel is a TypeScript source file other than a test.
func isTypeScriptSource(rel string) bool {
	ext := path.Ext(rel)
	if ext != ".ts" && ext != ".tsx" && ext != ".mts" && ext != ".cts" {
		return false
	}
	stem := strings.TrimSuffix(rel, ext)
	return !strings.HasSuffix(stem, ".spec") && !strings.HasSuffix(stem, ".test")
}

// walkLayers calls visit with the slash-separated root-relative path of every file in the ruled
// layers that match accepts, skipping directories that skip reports. Missing layers are skipped.
func walkLayers(root string, accepts func(rel string) bool, skip func(dir string) bool, visit func(rel string) error) error {
	for _, layer := range ruledLayers {
		dir := filepath.Join(root, layer)
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if p != dir && skip(p) {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if !d.Type().IsRegular() || !accepts(rel) {
				return nil
			}
			return visit(rel)
		})
		if err != nil {
			return fmt.Errorf("checking imports in %s: %w", layer, err)
		}
	}
	return nil
}
