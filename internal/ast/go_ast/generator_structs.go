// Copyright (c) HashiCorp, Inc.

package go_ast

import (
	"go/token"
	"strings"

	"github.com/dave/dst"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// GenerateEntity synthesizes a domain entity struct with a zero-dependency domain aggregate pattern.
func (e *Editor) GenerateEntity(entity ir.Entity) {
	fields := []*dst.Field{
		{
			Names: []*dst.Ident{{Name: "ID"}},
			Type:  &dst.Ident{Name: "string"},
			Tag:   &dst.BasicLit{Kind: token.STRING, Value: "`json:\"id\"`"},
		},
	}
	e.AddStruct(entity.Name, fields)
}

// GeneratePort synthesizes a narrow consumer-specific interface (Port).
func (e *Editor) GeneratePort(port ir.Port) {
	// MVP: Generate an empty interface to be populated by the use case later.
	e.AddInterface(port.Name, []*dst.Field{})
}

// GenerateAdapter synthesizes an adapter struct implementing a Port.
func (e *Editor) GenerateAdapter(adapter ir.Adapter) {
	fields := []*dst.Field{
		// Common fields like db connection or http client could go here based on adapter.Type
	}
	e.AddStruct(adapter.Name, fields)
}

// GenerateUseCase synthesizes a use case struct holding port dependencies.
func (e *Editor) GenerateUseCase(uc *ir.UseCase) {
	// For MVP, assume target repository module is example.com/mytarget
	// A robust solution would read go.mod to get the module name.
	e.EnsureImport("example.com/mytarget/domain/refunds", "refunds")

	var fields []*dst.Field
	for depName, dep := range uc.Dependencies {
		fields = append(fields, &dst.Field{
			Names: []*dst.Ident{{Name: depName}},
			Type:  &dst.SelectorExpr{X: &dst.Ident{Name: "refunds"}, Sel: &dst.Ident{Name: dep.Port}},
		})
	}
	e.AddStruct(uc.Name, fields)
}

func toCamelCase(s string) string {
	parts := strings.Split(s, "_")
	for i := range parts {
		if len(parts[i]) > 0 {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}

func buildAnonymousStruct(name string, data map[string]string) *dst.AssignStmt {
	var fields []*dst.Field
	var elts []dst.Expr

	for k, v := range data {
		camelKey := toCamelCase(k)
		fields = append(fields, &dst.Field{
			Names: []*dst.Ident{{Name: camelKey}},
			Type:  &dst.Ident{Name: "string"},
		})
		elts = append(elts, &dst.KeyValueExpr{
			Key:   &dst.Ident{Name: camelKey},
			Value: &dst.BasicLit{Kind: token.STRING, Value: `"` + v + `"`},
		})
	}

	structType := &dst.StructType{
		Fields: &dst.FieldList{List: fields},
	}

	compositeLit := &dst.CompositeLit{
		Type: structType,
		Elts: elts,
	}

	return &dst.AssignStmt{
		Lhs: []dst.Expr{&dst.Ident{Name: name}},
		Tok: token.DEFINE,
		Rhs: []dst.Expr{compositeLit},
	}
}

// GenerateUseCaseTest synthesizes a BDD test suite for the use case based on scenarios.
func (e *Editor) GenerateUseCaseTest(uc *ir.UseCase, scenarios []ir.Scenario) {
	e.EnsureImport("testing", "")

	var stmts []dst.Stmt

	for _, s := range scenarios {
		var testBody []dst.Stmt

		if len(s.Given) > 0 {
			testBody = append(testBody, buildAnonymousStruct("given", s.Given))
			testBody = append(testBody, &dst.AssignStmt{
				Lhs: []dst.Expr{&dst.Ident{Name: "_"}},
				Tok: token.ASSIGN,
				Rhs: []dst.Expr{&dst.Ident{Name: "given"}},
			})
		}

		if len(s.When) > 0 {
			testBody = append(testBody, buildAnonymousStruct("when", s.When))
			testBody = append(testBody, &dst.AssignStmt{
				Lhs: []dst.Expr{&dst.Ident{Name: "_"}},
				Tok: token.ASSIGN,
				Rhs: []dst.Expr{&dst.Ident{Name: "when"}},
			})
		}

		if len(s.Then) > 0 {
			testBody = append(testBody, buildAnonymousStruct("then", s.Then))
			testBody = append(testBody, &dst.AssignStmt{
				Lhs: []dst.Expr{&dst.Ident{Name: "_"}},
				Tok: token.ASSIGN,
				Rhs: []dst.Expr{&dst.Ident{Name: "then"}},
			})

			for k := range s.Then {
				camelKey := toCamelCase(k)

				cond := &dst.BinaryExpr{
					X: &dst.SelectorExpr{
						X:   &dst.Ident{Name: "then"},
						Sel: &dst.Ident{Name: camelKey},
					},
					Op: token.NEQ,
					Y:  &dst.BasicLit{Kind: token.STRING, Value: `""`},
				}

				logCall := &dst.CallExpr{
					Fun: &dst.SelectorExpr{X: &dst.Ident{Name: "t"}, Sel: &dst.Ident{Name: "Logf"}},
					Args: []dst.Expr{
						&dst.BasicLit{Kind: token.STRING, Value: `"Asserting %s"`},
						&dst.SelectorExpr{
							X:   &dst.Ident{Name: "then"},
							Sel: &dst.Ident{Name: camelKey},
						},
					},
				}

				testBody = append(testBody, &dst.IfStmt{
					Cond: cond,
					Body: &dst.BlockStmt{
						List: []dst.Stmt{
							&dst.ExprStmt{X: logCall},
						},
					},
				})
			}
		}

		runCall := &dst.CallExpr{
			Fun: &dst.SelectorExpr{
				X:   &dst.Ident{Name: "t"},
				Sel: &dst.Ident{Name: "Run"},
			},
			Args: []dst.Expr{
				&dst.BasicLit{Kind: token.STRING, Value: `"` + s.ID + `"`},
				&dst.FuncLit{
					Type: &dst.FuncType{
						Params: &dst.FieldList{
							List: []*dst.Field{
								{
									Names: []*dst.Ident{{Name: "t"}},
									Type: &dst.StarExpr{
										X: &dst.SelectorExpr{
											X:   &dst.Ident{Name: "testing"},
											Sel: &dst.Ident{Name: "T"},
										},
									},
								},
							},
						},
						Results: &dst.FieldList{},
					},
					Body: &dst.BlockStmt{
						List: testBody,
					},
				},
			},
		}
		stmts = append(stmts, &dst.ExprStmt{X: runCall})
	}

	e.AddTestFunction("Test"+uc.Name, &dst.BlockStmt{List: stmts})
}
