// Copyright matttrach 2026

package go_ast

import (
	"go/token"

	"github.com/dave/dst"
)

// AddInterface adds a new interface definition to the file.
func (e *Editor) AddInterface(name string, methods []*dst.Field) {
	// Giving the braces positions keeps them on one line, so an empty interface prints as
	// interface{}; with methods, that would also squash the methods onto one line.
	empty := len(methods) == 0
	interfaceType := &dst.InterfaceType{
		Methods: &dst.FieldList{
			Opening: empty,
			List:    methods,
			Closing: empty,
		},
	}

	typeSpec := &dst.TypeSpec{
		Name: &dst.Ident{Name: name},
		Type: interfaceType,
	}

	genDecl := &dst.GenDecl{
		Tok: token.TYPE,
		Specs: []dst.Spec{
			typeSpec,
		},
	}

	genDecl.Decs.Before = dst.EmptyLine

	e.File.Decls = append(e.File.Decls, genDecl)
}

// AddFunction adds a new function or method to the file.
func (e *Editor) AddFunction(name string, recv *dst.FieldList, params *dst.FieldList, results *dst.FieldList, body *dst.BlockStmt) {
	funcDecl := &dst.FuncDecl{
		Name: &dst.Ident{Name: name},
		Type: &dst.FuncType{
			Params:  params,
			Results: results,
		},
		Body: body,
	}

	if recv != nil {
		funcDecl.Recv = recv
	}

	funcDecl.Decs.Before = dst.EmptyLine

	e.File.Decls = append(e.File.Decls, funcDecl)
}

// AddTestFunction adds a standard Go test function (e.g., TestUseCase).
func (e *Editor) AddTestFunction(name string, body *dst.BlockStmt) {
	funcDecl := &dst.FuncDecl{
		Name: &dst.Ident{Name: name},
		Type: &dst.FuncType{
			Params: &dst.FieldList{
				List: []*dst.Field{
					{Names: []*dst.Ident{{Name: "t"}}, Type: &dst.StarExpr{X: &dst.SelectorExpr{X: &dst.Ident{Name: "testing"}, Sel: &dst.Ident{Name: "T"}}}},
				},
			},
			Results: &dst.FieldList{},
		},
		Body: body,
	}

	funcDecl.Decs.Before = dst.EmptyLine

	e.File.Decls = append(e.File.Decls, funcDecl)
}
