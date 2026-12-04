// Copyright matttrach 2026

package go_ast

import (
	"go/token"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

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

// GenerateAdapter synthesizes an empty adapter struct and a compile-time assertion that it
// implements its port, which is imported from the <modulePath>/domain/<adapter.Domain> package.
// modulePath is the import path of the module owning the port: the target's own, or another
// repository's when the port lives there.
func (e *Editor) GenerateAdapter(adapter ir.Adapter, modulePath string) {
	e.EnsureImport(modulePath+"/domain/"+adapter.Domain, adapter.Domain)

	structDecl := e.AddStruct(adapter.Name, nil)
	structDecl.Decs.Start.Append("// " + adapter.Name + " is the " + adapter.Type + " adapter for " +
		adapter.Domain + "." + adapter.Port + ".")

	assertion := &dst.GenDecl{
		Tok: token.VAR,
		Specs: []dst.Spec{
			&dst.ValueSpec{
				Names: []*dst.Ident{{Name: "_"}},
				Type:  &dst.SelectorExpr{X: &dst.Ident{Name: adapter.Domain}, Sel: &dst.Ident{Name: adapter.Port}},
				Values: []dst.Expr{
					&dst.CallExpr{
						Fun:  &dst.ParenExpr{X: &dst.StarExpr{X: &dst.Ident{Name: adapter.Name}}},
						Args: []dst.Expr{&dst.Ident{Name: "nil"}},
					},
				},
			},
		},
	}
	assertion.Decs.Before = dst.EmptyLine
	e.File.Decls = append(e.File.Decls, assertion)
}

// GenerateUseCase synthesizes a use case struct holding port dependencies, and its
// New<Name> constructor (a separate symbol) so code outside the application package
// can inject the unexported dependency fields.
// Ports are referenced from the <modulePath>/domain/<uc.Domain> package, which
// is imported only when the use case has dependencies; modulePath is the import
// path of the module owning the ports (the target's own or another repository's). Fields and constructor
// parameters are ordered by dependency name so regeneration is deterministic.
func (e *Editor) GenerateUseCase(uc *ir.UseCase, modulePath string) {
	depNames := make([]string, 0, len(uc.Dependencies))
	for depName := range uc.Dependencies {
		depNames = append(depNames, depName)
	}
	sort.Strings(depNames)

	if len(depNames) > 0 {
		e.EnsureImport(modulePath+"/domain/"+uc.Domain, uc.Domain)
	}

	portType := func(depName string) dst.Expr {
		return &dst.SelectorExpr{X: &dst.Ident{Name: uc.Domain}, Sel: &dst.Ident{Name: uc.Dependencies[depName].Port}}
	}

	var fields []*dst.Field
	for _, depName := range depNames {
		fields = append(fields, &dst.Field{
			Names: []*dst.Ident{{Name: depName}},
			Type:  portType(depName),
		})
	}
	e.AddStruct(uc.Name, fields)

	var params []*dst.Field
	var elts []dst.Expr
	for i, depName := range depNames {
		params = append(params, &dst.Field{
			Names: []*dst.Ident{{Name: depName}},
			Type:  portType(depName),
		})
		kv := &dst.KeyValueExpr{Key: &dst.Ident{Name: depName}, Value: &dst.Ident{Name: depName}}
		// One field per line, with a trailing comma after the last one.
		kv.Decs.Before = dst.NewLine
		if i == len(depNames)-1 {
			kv.Decs.After = dst.NewLine
		}
		elts = append(elts, kv)
	}

	ctor := &dst.FuncDecl{
		Name: &dst.Ident{Name: "New" + uc.Name},
		Type: &dst.FuncType{
			Params:  &dst.FieldList{List: params},
			Results: &dst.FieldList{List: []*dst.Field{{Type: &dst.StarExpr{X: &dst.Ident{Name: uc.Name}}}}},
		},
		Body: &dst.BlockStmt{List: []dst.Stmt{
			&dst.ReturnStmt{Results: []dst.Expr{
				&dst.UnaryExpr{Op: token.AND, X: &dst.CompositeLit{Type: &dst.Ident{Name: uc.Name}, Elts: elts}},
			}},
		}},
	}
	ctor.Decs.Before = dst.EmptyLine
	ctor.Decs.Start.Append("// New" + uc.Name + " builds " + uc.Name + " from its dependencies.")
	e.File.Decls = append(e.File.Decls, ctor)
}

// GenerateCompositionRoot synthesizes the main package that wires concrete adapters into
// use cases: a <Name> struct holding the wired use cases, a New<Name> constructor that
// calls each use case's New<UseCase> constructor with its bound adapters, and a main
// function. Each is a separate symbol. Use cases keep their configuration order;
// constructor arguments are ordered by dependency name to match the New<UseCase>
// parameters. The <modulePath>/application and <modulePath>/adapters packages are
// imported only when used.
func (e *Editor) GenerateCompositionRoot(root ir.CompositionRoot, modulePath string) {
	hasBindings := false
	for _, uc := range root.UseCases {
		if len(uc.Bindings) > 0 {
			hasBindings = true
		}
	}
	if hasBindings {
		e.EnsureImport(modulePath+"/adapters", "")
	}
	if len(root.UseCases) > 0 {
		e.EnsureImport(modulePath+"/application", "")
	}

	var fields []*dst.Field
	var elts []dst.Expr
	for i, uc := range root.UseCases {
		fields = append(fields, &dst.Field{
			Names: []*dst.Ident{{Name: uc.Name}},
			Type:  &dst.StarExpr{X: &dst.SelectorExpr{X: &dst.Ident{Name: "application"}, Sel: &dst.Ident{Name: uc.Name}}},
		})

		depNames := make([]string, 0, len(uc.Bindings))
		for depName := range uc.Bindings {
			depNames = append(depNames, depName)
		}
		sort.Strings(depNames)
		var args []dst.Expr
		for _, depName := range depNames {
			args = append(args, &dst.UnaryExpr{
				Op: token.AND,
				X: &dst.CompositeLit{
					Type: &dst.SelectorExpr{X: &dst.Ident{Name: "adapters"}, Sel: &dst.Ident{Name: uc.Bindings[depName]}},
				},
			})
		}

		kv := &dst.KeyValueExpr{
			Key: &dst.Ident{Name: uc.Name},
			Value: &dst.CallExpr{
				Fun:  &dst.SelectorExpr{X: &dst.Ident{Name: "application"}, Sel: &dst.Ident{Name: "New" + uc.Name}},
				Args: args,
			},
		}
		// One field per line, with a trailing comma after the last one.
		kv.Decs.Before = dst.NewLine
		if i == len(root.UseCases)-1 {
			kv.Decs.After = dst.NewLine
		}
		elts = append(elts, kv)
	}

	structDecl := e.AddStruct(root.Name, fields)
	structDecl.Decs.Start.Append("// " + root.Name + " holds the wired use cases.")

	ctor := &dst.FuncDecl{
		Name: &dst.Ident{Name: "New" + root.Name},
		Type: &dst.FuncType{
			Params:  &dst.FieldList{},
			Results: &dst.FieldList{List: []*dst.Field{{Type: &dst.StarExpr{X: &dst.Ident{Name: root.Name}}}}},
		},
		Body: &dst.BlockStmt{List: []dst.Stmt{
			&dst.ReturnStmt{Results: []dst.Expr{
				&dst.UnaryExpr{Op: token.AND, X: &dst.CompositeLit{Type: &dst.Ident{Name: root.Name}, Elts: elts}},
			}},
		}},
	}
	ctor.Decs.Before = dst.EmptyLine
	ctor.Decs.Start.Append("// New" + root.Name + " wires concrete adapters into the use cases.")
	e.File.Decls = append(e.File.Decls, ctor)

	e.AddFunction("main", nil, &dst.FieldList{}, nil, &dst.BlockStmt{List: []dst.Stmt{
		&dst.AssignStmt{
			Lhs: []dst.Expr{&dst.Ident{Name: "_"}},
			Tok: token.ASSIGN,
			Rhs: []dst.Expr{&dst.CallExpr{Fun: &dst.Ident{Name: "New" + root.Name}}},
		},
	}})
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

// scenarioField pairs a scenario map key with the exported Go field name it
// is rendered as.
type scenarioField struct {
	Key   string
	Field string
}

// scenarioFields returns the keys of data in sorted order, each paired with a
// unique, valid exported Go identifier. Sorting keeps the generated code
// deterministic across applies (Go map iteration order is random).
func scenarioFields(data map[string]string) []scenarioField {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	used := make(map[string]bool, len(keys))
	out := make([]scenarioField, 0, len(keys))
	for _, k := range keys {
		base := toCamelCase(sanitizeIdent(k))
		name := base
		for i := 2; used[name]; i++ {
			name = base + strconv.Itoa(i)
		}
		used[name] = true
		out = append(out, scenarioField{Key: k, Field: name})
	}
	return out
}

// sanitizeIdent maps s to something toCamelCase turns into a valid exported
// Go identifier: runs of characters that aren't letters or digits become a
// single "_", and a leading digit (or an empty result) gets an "F" prefix.
func sanitizeIdent(s string) string {
	var b strings.Builder
	lastUnderscore := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastUnderscore = false
			continue
		}
		if !lastUnderscore {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "F"
	}
	if r, _ := utf8.DecodeRuneInString(out); !unicode.IsLetter(r) {
		out = "F" + out
	}
	return out
}

func buildAnonymousStruct(name string, fieldsOf []scenarioField, data map[string]string) *dst.AssignStmt {
	var fields []*dst.Field
	var elts []dst.Expr

	for _, f := range fieldsOf {
		fields = append(fields, &dst.Field{
			Names: []*dst.Ident{{Name: f.Field}},
			Type:  &dst.Ident{Name: "string"},
		})
		elts = append(elts, &dst.KeyValueExpr{
			Key:   &dst.Ident{Name: f.Field},
			Value: &dst.BasicLit{Kind: token.STRING, Value: strconv.Quote(data[f.Key])},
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
			testBody = append(testBody, buildAnonymousStruct("given", scenarioFields(s.Given), s.Given))
			testBody = append(testBody, &dst.AssignStmt{
				Lhs: []dst.Expr{&dst.Ident{Name: "_"}},
				Tok: token.ASSIGN,
				Rhs: []dst.Expr{&dst.Ident{Name: "given"}},
			})
		}

		if len(s.When) > 0 {
			testBody = append(testBody, buildAnonymousStruct("when", scenarioFields(s.When), s.When))
			testBody = append(testBody, &dst.AssignStmt{
				Lhs: []dst.Expr{&dst.Ident{Name: "_"}},
				Tok: token.ASSIGN,
				Rhs: []dst.Expr{&dst.Ident{Name: "when"}},
			})
		}

		if len(s.Then) > 0 {
			thenFields := scenarioFields(s.Then)
			testBody = append(testBody, buildAnonymousStruct("then", thenFields, s.Then))
			testBody = append(testBody, &dst.AssignStmt{
				Lhs: []dst.Expr{&dst.Ident{Name: "_"}},
				Tok: token.ASSIGN,
				Rhs: []dst.Expr{&dst.Ident{Name: "then"}},
			})

			for _, f := range thenFields {
				camelKey := f.Field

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
				&dst.BasicLit{Kind: token.STRING, Value: strconv.Quote(s.ID)},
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
