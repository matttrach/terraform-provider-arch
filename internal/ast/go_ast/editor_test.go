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
