// Copyright matttrach 2026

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
//   - every method whose receiver is that type (T or *T),
//   - every var spec that only asserts T implements an interface, such as
//     var _ I = (*T)(nil), var _ I = (T)(nil), var _ I = T{} or var _ I = &T{}.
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

	include := func(from, to token.Pos) {
		s, e := fset.Position(from).Line, fset.Position(to).Line
		if !found || s < start {
			start = s
		}
		if !found || e > end {
			end = e
		}
		found = true
	}

	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			var owned []ast.Spec
			for _, spec := range d.Specs {
				if astOwnsSpec(spec, name) {
					owned = append(owned, spec)
				}
			}
			if len(owned) > 0 && len(owned) == len(d.Specs) {
				include(withDoc(d.Doc, d.Pos()), d.End())
				continue
			}
			for _, spec := range owned {
				include(withDoc(astSpecDoc(spec), spec.Pos()), spec.End())
			}
		case *ast.FuncDecl:
			if ownsFunc(name, d.Name.Name, astRecvName(d.Recv)) {
				include(withDoc(d.Doc, d.Pos()), d.End())
			}
		}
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
			if d.Tok == token.TYPE || d.Tok == token.VAR {
				var specs []dst.Spec
				for _, spec := range d.Specs {
					if dstOwnsSpec(spec, name) {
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

// astOwnsSpec reports whether spec is the type spec named symbol, or a var spec that
// only asserts symbol implements an interface.
func astOwnsSpec(spec ast.Spec, symbol string) bool {
	switch s := spec.(type) {
	case *ast.TypeSpec:
		return s.Name.Name == symbol
	case *ast.ValueSpec:
		if len(s.Values) == 0 || len(s.Names) != len(s.Values) {
			return false
		}
		for _, n := range s.Names {
			if n.Name != "_" {
				return false
			}
		}
		for _, v := range s.Values {
			if astAssertedType(v) != symbol {
				return false
			}
		}
		return true
	}
	return false
}

func astSpecDoc(spec ast.Spec) *ast.CommentGroup {
	switch s := spec.(type) {
	case *ast.TypeSpec:
		return s.Doc
	case *ast.ValueSpec:
		return s.Doc
	}
	return nil
}

// astAssertedType returns T for the values (*T)(nil), (T)(nil), T{} and &T{}, or "".
func astAssertedType(expr ast.Expr) string {
	switch e := ast.Unparen(expr).(type) {
	case *ast.CallExpr:
		if len(e.Args) != 1 {
			return ""
		}
		if arg, ok := ast.Unparen(e.Args[0]).(*ast.Ident); !ok || arg.Name != "nil" {
			return ""
		}
		fun := ast.Unparen(e.Fun)
		if star, ok := fun.(*ast.StarExpr); ok {
			fun = ast.Unparen(star.X)
		}
		if id, ok := fun.(*ast.Ident); ok {
			return id.Name
		}
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			if lit, ok := ast.Unparen(e.X).(*ast.CompositeLit); ok {
				return astAssertedType(lit)
			}
		}
	case *ast.CompositeLit:
		if id, ok := e.Type.(*ast.Ident); ok {
			return id.Name
		}
	}
	return ""
}

// dstOwnsSpec is astOwnsSpec for dst nodes.
func dstOwnsSpec(spec dst.Spec, symbol string) bool {
	switch s := spec.(type) {
	case *dst.TypeSpec:
		return s.Name.Name == symbol
	case *dst.ValueSpec:
		if len(s.Values) == 0 || len(s.Names) != len(s.Values) {
			return false
		}
		for _, n := range s.Names {
			if n.Name != "_" {
				return false
			}
		}
		for _, v := range s.Values {
			if dstAssertedType(v) != symbol {
				return false
			}
		}
		return true
	}
	return false
}

// dstAssertedType is astAssertedType for dst nodes.
func dstAssertedType(expr dst.Expr) string {
	switch e := dstUnparen(expr).(type) {
	case *dst.CallExpr:
		if len(e.Args) != 1 {
			return ""
		}
		if arg, ok := dstUnparen(e.Args[0]).(*dst.Ident); !ok || arg.Name != "nil" {
			return ""
		}
		fun := dstUnparen(e.Fun)
		if star, ok := fun.(*dst.StarExpr); ok {
			fun = dstUnparen(star.X)
		}
		if id, ok := fun.(*dst.Ident); ok {
			return id.Name
		}
	case *dst.UnaryExpr:
		if e.Op == token.AND {
			if lit, ok := dstUnparen(e.X).(*dst.CompositeLit); ok {
				return dstAssertedType(lit)
			}
		}
	case *dst.CompositeLit:
		if id, ok := e.Type.(*dst.Ident); ok {
			return id.Name
		}
	}
	return ""
}

func dstUnparen(expr dst.Expr) dst.Expr {
	for {
		p, ok := expr.(*dst.ParenExpr)
		if !ok {
			return expr
		}
		expr = p.X
	}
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
