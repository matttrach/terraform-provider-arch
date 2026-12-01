// Copyright (c) HashiCorp, Inc.

package go_ast

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/dave/dst"
)

// A symbol owns these top-level declarations:
//   - the type spec named after it (with its doc comment),
//   - the plain function named after it,
//   - every method whose receiver is that type (T or *T).
//
// Constructors such as NewT are separate symbols.

// LocateSymbol returns the 1-based, inclusive line span covering every declaration
// owned by name in src. found is false when nothing in src belongs to name.
// If the owned declarations are not contiguous, the span covers everything between them.
func LocateSymbol(src []byte, name string) (start int, end int, found bool, err error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, parser.ParseComments)
	if err != nil {
		return 0, 0, false, fmt.Errorf("failed to parse source: %w", err)
	}

	for _, decl := range f.Decls {
		var from, to token.Pos
		switch d := decl.(type) {
		case *ast.GenDecl:
			if d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.Name.Name != name {
					continue
				}
				if len(d.Specs) == 1 {
					from, to = withDoc(d.Doc, d.Pos()), d.End()
				} else {
					from, to = withDoc(ts.Doc, ts.Pos()), ts.End()
				}
			}
		case *ast.FuncDecl:
			if ownsFunc(name, d.Name.Name, astRecvName(d.Recv)) {
				from, to = withDoc(d.Doc, d.Pos()), d.End()
			}
		}
		if from == token.NoPos {
			continue
		}
		s, e := fset.Position(from).Line, fset.Position(to).Line
		if !found || s < start {
			start = s
		}
		if !found || e > end {
			end = e
		}
		found = true
	}
	return start, end, found, nil
}

// RemoveSymbol deletes every declaration owned by name, then prunes imports that only
// the removed declarations used. It reports whether anything was removed.
func (e *Editor) RemoveSymbol(name string) bool {
	usedBefore := e.usedPackageNames()

	removed := false
	var decls []dst.Decl
	for _, decl := range e.File.Decls {
		switch d := decl.(type) {
		case *dst.GenDecl:
			if d.Tok == token.TYPE {
				var specs []dst.Spec
				for _, spec := range d.Specs {
					if ts, ok := spec.(*dst.TypeSpec); ok && ts.Name.Name == name {
						removed = true
						continue
					}
					specs = append(specs, spec)
				}
				if len(specs) == 0 {
					continue
				}
				d.Specs = specs
			}
		case *dst.FuncDecl:
			if ownsFunc(name, d.Name.Name, dstRecvName(d.Recv)) {
				removed = true
				continue
			}
		}
		decls = append(decls, decl)
	}
	e.File.Decls = decls

	if removed {
		usedAfter := e.usedPackageNames()
		e.pruneImports(func(pkg string) bool { return usedBefore[pkg] && !usedAfter[pkg] })
	}
	return removed
}

// IsEmpty reports whether the file holds nothing but its package clause and imports.
func (e *Editor) IsEmpty() bool {
	for _, decl := range e.File.Decls {
		if d, ok := decl.(*dst.GenDecl); ok && d.Tok == token.IMPORT {
			continue
		}
		return false
	}
	return true
}

func ownsFunc(symbol string, funcName string, recvName string) bool {
	if recvName == "" {
		return funcName == symbol
	}
	return recvName == symbol
}

func withDoc(doc *ast.CommentGroup, pos token.Pos) token.Pos {
	if doc != nil {
		return doc.Pos()
	}
	return pos
}

func astRecvName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	expr := recv.List[0].Type
	for {
		switch t := expr.(type) {
		case *ast.StarExpr:
			expr = t.X
		case *ast.IndexExpr:
			expr = t.X
		case *ast.IndexListExpr:
			expr = t.X
		case *ast.Ident:
			return t.Name
		default:
			return ""
		}
	}
}

func dstRecvName(recv *dst.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	expr := recv.List[0].Type
	for {
		switch t := expr.(type) {
		case *dst.StarExpr:
			expr = t.X
		case *dst.IndexExpr:
			expr = t.X
		case *dst.IndexListExpr:
			expr = t.X
		case *dst.Ident:
			return t.Name
		default:
			return ""
		}
	}
}

// usedPackageNames collects the identifiers used as package qualifiers (the X in X.Sel).
func (e *Editor) usedPackageNames() map[string]bool {
	used := make(map[string]bool)
	dst.Inspect(e.File, func(n dst.Node) bool {
		if sel, ok := n.(*dst.SelectorExpr); ok {
			if id, ok := sel.X.(*dst.Ident); ok {
				used[id.Name] = true
			}
		}
		return true
	})
	return used
}

// pruneImports drops the imports whose package name satisfies drop. Blank and dot imports are kept.
func (e *Editor) pruneImports(drop func(pkg string) bool) {
	shouldDrop := func(imp *dst.ImportSpec) bool {
		name := importName(imp)
		return name != "" && name != "_" && name != "." && drop(name)
	}

	var imports []*dst.ImportSpec
	for _, imp := range e.File.Imports {
		if !shouldDrop(imp) {
			imports = append(imports, imp)
		}
	}
	e.File.Imports = imports

	var decls []dst.Decl
	for _, decl := range e.File.Decls {
		if d, ok := decl.(*dst.GenDecl); ok && d.Tok == token.IMPORT {
			var specs []dst.Spec
			for _, spec := range d.Specs {
				if imp, ok := spec.(*dst.ImportSpec); ok && shouldDrop(imp) {
					continue
				}
				specs = append(specs, spec)
			}
			if len(specs) == 0 {
				continue
			}
			d.Specs = specs
		}
		decls = append(decls, decl)
	}
	e.File.Decls = decls
}

var majorVersion = regexp.MustCompile(`^v[0-9]+$`)

// importName is the alias, or a best-effort guess at the package name from the import path.
func importName(imp *dst.ImportSpec) string {
	if imp.Name != nil {
		return imp.Name.Name
	}
	p, err := strconv.Unquote(imp.Path.Value)
	if err != nil {
		return ""
	}
	name := path.Base(p)
	if majorVersion.MatchString(name) {
		name = path.Base(path.Dir(p))
	}
	name = strings.TrimPrefix(name, "go-")
	if i := strings.Index(name, "."); i > 0 {
		name = name[:i]
	}
	return name
}
