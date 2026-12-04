// Copyright matttrach 2026

package go_ast

import (
	"fmt"
	"go/parser"
	"go/token"
	"strconv"
)

// Imports returns the import paths of the Go file at path, in source order.
func Imports(path string) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		return nil, fmt.Errorf("parsing imports of %s: %w", path, err)
	}
	imports := make([]string, 0, len(file.Imports))
	for _, spec := range file.Imports {
		imp, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			// Unreachable: the parser only accepts valid string literals.
			return nil, fmt.Errorf("parsing imports of %s: %w", path, err)
		}
		imports = append(imports, imp)
	}
	return imports, nil
}
