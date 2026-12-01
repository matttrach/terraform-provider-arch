// Copyright (c) HashiCorp, Inc.

package go_ast_test

import (
	"bytes"
	"testing"

	"github.com/dave/dst"
	"github.com/matttrach/terraform-provider-arch/internal/ast/go_ast"
)

func TestEditor_AddTestFunction(t *testing.T) {
	src := []byte(`package main

func main() {}
`)
	editor, err := go_ast.ParseSource(src)
	if err != nil {
		t.Fatalf("failed to parse: %v", err)
	}

	body := &dst.BlockStmt{
		List: []dst.Stmt{
			&dst.ExprStmt{
				X: &dst.CallExpr{
					Fun: &dst.SelectorExpr{
						X:   &dst.Ident{Name: "t"},
						Sel: &dst.Ident{Name: "Log"},
					},
					Args: []dst.Expr{
						&dst.BasicLit{Kind: 9, Value: `"testing"`},
					},
				},
			},
		},
	}

	editor.AddTestFunction("TestMyFunction", body)

	out, err := editor.Bytes()
	if err != nil {
		t.Fatalf("failed to restore: %v", err)
	}

	expectedFunc := `func TestMyFunction(t *testing.T) { t.Log("testing") }`

	if !bytes.Contains(out, []byte(expectedFunc)) {
		t.Errorf("expected output to contain test func, got: \n%s", string(out))
	}
}
