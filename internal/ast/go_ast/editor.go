// Copyright matttrach 2026

package go_ast

import (
	"bytes"
	"fmt"
	"go/parser"
	"go/token"
	"os"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"
)

// Editor wraps the dave/dst package to provide safe, deterministic updates to Go source files.
type Editor struct {
	Fset *token.FileSet
	File *dst.File
	Dec  *decorator.Decorator
	Rest *decorator.Restorer
}

// ParseFile parses a Go file from disk into a dst.File, preserving comments and spacing.
func ParseFile(filepath string) (*Editor, error) {
	src, err := os.ReadFile(filepath)
	if err != nil {
		return nil, fmt.Errorf("failed to read file %s: %w", filepath, err)
	}

	fset := token.NewFileSet()
	dec := decorator.NewDecorator(fset)

	f, err := dec.ParseFile(filepath, src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("failed to parse file %s: %w", filepath, err)
	}

	return &Editor{
		Fset: fset,
		File: f,
		Dec:  dec,
		Rest: decorator.NewRestorer(),
	}, nil
}

// ParseSource parses Go source code from a byte slice into a dst.File.
func ParseSource(src []byte) (*Editor, error) {
	fset := token.NewFileSet()
	dec := decorator.NewDecorator(fset)

	f, err := dec.ParseFile("", src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("failed to parse source: %w", err)
	}

	return &Editor{
		Fset: fset,
		File: f,
		Dec:  dec,
		Rest: decorator.NewRestorer(),
	}, nil
}

// Bytes restores the AST back into formatted Go source code.
func (e *Editor) Bytes() ([]byte, error) {
	var buf bytes.Buffer
	if err := e.Rest.Fprint(&buf, e.File); err != nil {
		return nil, fmt.Errorf("failed to restore file: %w", err)
	}
	return buf.Bytes(), nil
}

// EnsureImport adds an import path to the file if it does not already exist.
// Returns true if the import was added, false if it already existed.
func (e *Editor) EnsureImport(importPath string, alias string) bool {
	// Check if import exists in the file AST imports
	for _, imp := range e.File.Imports {
		if imp.Path.Value == fmt.Sprintf(`"%s"`, importPath) {
			if alias != "" && imp.Name != nil && imp.Name.Name != alias {
				// Update alias if different
				imp.Name.Name = alias
				return true
			}
			return false
		}
	}

	// Create new import spec
	newImp := &dst.ImportSpec{
		Path: &dst.BasicLit{
			Kind:  token.STRING,
			Value: fmt.Sprintf(`"%s"`, importPath),
		},
	}
	if alias != "" {
		newImp.Name = &dst.Ident{Name: alias}
	}

	// Make sure we add the import to the file imports list as well so it's tracked
	e.File.Imports = append(e.File.Imports, newImp)

	// Find the import declaration block, or create a new one.
	var importDecl *dst.GenDecl
	for _, decl := range e.File.Decls {
		if genDecl, ok := decl.(*dst.GenDecl); ok && genDecl.Tok == token.IMPORT {
			importDecl = genDecl
			break
		}
	}

	if importDecl != nil {
		importDecl.Specs = append(importDecl.Specs, newImp)
	} else {
		// No import block exists, create one at the top
		importDecl = &dst.GenDecl{
			Tok:   token.IMPORT,
			Specs: []dst.Spec{newImp},
		}
		// Insert after package declaration
		e.File.Decls = append([]dst.Decl{importDecl}, e.File.Decls...)
	}

	return true
}

// AddStruct adds a new struct definition to the file and returns its declaration.
func (e *Editor) AddStruct(name string, fields []*dst.Field) *dst.GenDecl {
	// As in AddInterface, brace positions keep an empty struct on one line: struct{}.
	empty := len(fields) == 0
	structType := &dst.StructType{
		Fields: &dst.FieldList{
			Opening: empty,
			List:    fields,
			Closing: empty,
		},
	}

	typeSpec := &dst.TypeSpec{
		Name: &dst.Ident{Name: name},
		Type: structType,
	}

	genDecl := &dst.GenDecl{
		Tok: token.TYPE,
		Specs: []dst.Spec{
			typeSpec,
		},
	}

	// Add some spacing before the new struct
	genDecl.Decs.Before = dst.EmptyLine

	e.File.Decls = append(e.File.Decls, genDecl)
	return genDecl
}

// SaveToFile restores the AST back into formatted Go source code and writes it to the specified path.
func (e *Editor) SaveToFile(filepath string) error {
	out, err := e.Bytes()
	if err != nil {
		return err
	}
	return os.WriteFile(filepath, out, 0644)
}

// NewFile creates a new Editor for a new Go file with the given package name.
func NewFile(pkgName string) (*Editor, error) {
	src := []byte(fmt.Sprintf("package %s\n\n", pkgName))
	return ParseSource(src)
}
