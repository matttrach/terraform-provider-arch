// Copyright (c) HashiCorp, Inc.

package go_ast_test

import (
	"bytes"
	"testing"

	"github.com/dave/dst"
	"github.com/matttrach/terraform-provider-arch/internal/ast/go_ast"
)

func TestEditor_EnsureImport(t *testing.T) {
	src := []byte(`package main

func main() {
}
`)
	editor, err := go_ast.ParseSource(src)
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}

	added := editor.EnsureImport("fmt", "")
	if !added {
		t.Errorf("expected import to be added")
	}

	// Should not add again
	added = editor.EnsureImport("fmt", "")
	if added {
		t.Errorf("expected import to not be added again")
	}

	out, err := editor.Bytes()
	if err != nil {
		t.Fatalf("failed to restore: %v", err)
	}

	if !bytes.Contains(out, []byte(`"fmt"`)) {
		t.Errorf("expected output to contain \"fmt\", got: \n%s", string(out))
	}
}

func TestEditor_AddStruct(t *testing.T) {
	src := []byte(`package main

func main() {}
`)
	editor, err := go_ast.ParseSource(src)
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}

	fields := []*dst.Field{
		{
			Names: []*dst.Ident{{Name: "ID"}},
			Type:  &dst.Ident{Name: "string"},
		},
		{
			Names: []*dst.Ident{{Name: "Count"}},
			Type:  &dst.Ident{Name: "int"},
		},
	}

	editor.AddStruct("MyStruct", fields)

	out, err := editor.Bytes()
	if err != nil {
		t.Fatalf("failed to restore: %v", err)
	}

	expected := `type MyStruct struct {
	ID    string
	Count int
}`

	if !bytes.Contains(out, []byte(expected)) {
		t.Errorf("expected output to contain struct, got: \n%s", string(out))
	}
}

func TestEditor_AddInterfaceAndFunction(t *testing.T) {
	src := []byte(`package main

func main() {}
`)
	editor, err := go_ast.ParseSource(src)
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}

	methods := []*dst.Field{
		{
			Names: []*dst.Ident{{Name: "DoSomething"}},
			Type: &dst.FuncType{
				Params: &dst.FieldList{
					List: []*dst.Field{
						{Names: []*dst.Ident{{Name: "input"}}, Type: &dst.Ident{Name: "string"}},
					},
				},
				Results: &dst.FieldList{
					List: []*dst.Field{
						{Type: &dst.Ident{Name: "error"}},
					},
				},
			},
		},
	}

	editor.AddInterface("MyPort", methods)

	recv := &dst.FieldList{
		List: []*dst.Field{
			{Names: []*dst.Ident{{Name: "m"}}, Type: &dst.StarExpr{X: &dst.Ident{Name: "MyAdapter"}}},
		},
	}

	body := &dst.BlockStmt{
		List: []dst.Stmt{
			&dst.ReturnStmt{
				Results: []dst.Expr{&dst.Ident{Name: "nil"}},
			},
		},
	}

	editor.AddFunction("DoSomething", recv, &dst.FieldList{
		List: []*dst.Field{
			{Names: []*dst.Ident{{Name: "input"}}, Type: &dst.Ident{Name: "string"}},
		},
	}, &dst.FieldList{
		List: []*dst.Field{
			{Type: &dst.Ident{Name: "error"}},
		},
	}, body)

	out, err := editor.Bytes()
	if err != nil {
		t.Fatalf("failed to restore: %v", err)
	}

	expectedInterface := `type MyPort interface {
	DoSomething(input string) error
}`

	expectedFunc := `func (m *MyAdapter) DoSomething(input string) error { return nil }`

	if !bytes.Contains(out, []byte(expectedInterface)) {
		t.Errorf("expected output to contain interface, got: \n%s", string(out))
	}
	if !bytes.Contains(out, []byte(expectedFunc)) {
		t.Errorf("expected output to contain func, got: \n%s", string(out))
	}
}
