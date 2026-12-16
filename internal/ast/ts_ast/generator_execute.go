// Copyright matttrach 2026

package ts_ast

import (
	"fmt"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// GenerateUseCaseResults adds the types a use case's execute method returns: the exported
// <Name>Output interface, one readonly property per output in uc.Outputs order, when there are
// outputs, and the exported <Name>Error class, an Error with a kind. Entities the outputs use are
// imported, type-only, from the domain, and the entities the check steps decode records into are
// imported as values. They are added without checking for existing ones, so callers remove the
// symbols first.
func GenerateUseCaseResults(filepath string, uc *ir.UseCase) error {
	src, imports := renderUseCaseResults(uc)
	return appendWithImports(filepath, src, checkImports(uc), imports)
}

// checkImports are the value imports of the entities the check steps of a use case decode
// records into: ../domain/<domain>/<Entity>.ts, or the same layout inside the npm package uc.Module.
func checkImports(uc *ir.UseCase) []valueImport {
	var imports []valueImport
	for _, name := range ir.CheckedEntities(uc) {
		specifier := "../domain/" + uc.Domain + "/" + name + ".ts"
		if uc.Module != "" {
			specifier = uc.Module + "/domain/" + uc.Domain + "/" + name + ".ts"
		}
		imports = append(imports, valueImport{Name: name, ModuleSpecifier: specifier})
	}
	return imports
}

func renderUseCaseResults(uc *ir.UseCase) (string, []valueImport) {
	var b strings.Builder
	var imports []valueImport
	seen := map[string]bool{}
	// A checked entity is imported as a value, which serves as its type too.
	for _, name := range ir.CheckedEntities(uc) {
		seen[name] = true
	}
	if len(uc.Outputs) > 0 {
		name := ir.OutputName(uc.Name)
		fmt.Fprintf(&b, "/** %s holds the outputs of %s. */\nexport interface %s {\n", name, uc.Name, name)
		for _, out := range uc.Outputs {
			fmt.Fprintf(&b, "    readonly %s: %s;\n", ir.TSName(out.Name), tsFieldType(out.Type))
			for _, ref := range out.Type.Refs() {
				if !seen[ref] {
					seen[ref] = true
					imports = append(imports, valueImport{Name: ref, ModuleSpecifier: domainSpecifier(uc, ref)})
				}
			}
		}
		b.WriteString("}\n\n")
	}
	name := ir.ErrorName(uc.Name)
	fmt.Fprintf(&b, "/** %s is the error execute throws when %s fails on purpose. Its kind is %s. */\n", name, uc.Name, kindList())
	fmt.Fprintf(&b, "export class %s extends Error {\n    readonly kind: string;\n\n", name)
	fmt.Fprintf(&b, "    constructor(kind: string, message: string) {\n        super(message);\n        this.name = %s;\n        this.kind = kind;\n    }\n}\n", tsString(name))
	return b.String(), imports
}

// domainSpecifier is the module a use case imports an entity of its domain from, type-only, so
// without a file extension: the target's own domain/<domain>/<Entity>, or the same layout inside
// the npm package uc.Module.
func domainSpecifier(uc *ir.UseCase, entity string) string {
	if uc.Module != "" {
		return uc.Module + "/domain/" + uc.Domain + "/" + entity
	}
	return "../domain/" + uc.Domain + "/" + entity
}

// kindList renders the failure kinds as prose: a, b or c.
func kindList() string {
	kinds := ir.FailureKinds
	return strings.Join(kinds[:len(kinds)-1], ", ") + " or " + kinds[len(kinds)-1]
}

// usesInput reports whether an expression of the use case reads an input.
func usesInput(uc *ir.UseCase) bool {
	found := false
	var walk func(e ir.Expr)
	walk = func(e ir.Expr) {
		if e.Op == ir.OpInput {
			found = true
		}
		for _, arg := range e.Args {
			walk(arg)
		}
	}
	for _, s := range uc.Steps {
		for _, arg := range s.Args {
			walk(arg)
		}
		if s.When != nil {
			walk(*s.When)
		}
		if s.Check != nil {
			walk(s.Check.Value)
		}
	}
	for _, r := range uc.Results {
		walk(r)
	}
	return found
}

// referencedSteps returns the steps whose results the use case uses later.
func referencedSteps(uc *ir.UseCase) map[string]bool {
	refs := map[string]bool{}
	var walk func(e ir.Expr)
	walk = func(e ir.Expr) {
		if e.Op == ir.OpVar {
			name, _ := e.Value.(string)
			refs[name] = true
		}
		for _, arg := range e.Args {
			walk(arg)
		}
	}
	for _, s := range uc.Steps {
		for _, arg := range s.Args {
			walk(arg)
		}
		if s.When != nil {
			walk(*s.When)
		}
		if s.Check != nil {
			walk(s.Check.Value)
		}
	}
	for _, r := range uc.Results {
		walk(r)
	}
	return refs
}

// renderExecute renders the execute method of a use case's class, unindented. It validates the
// input when there are invariants, runs the steps in order and returns the outputs. A fail step,
// an absent optional result with if_missing, an invalid input and a record that does not decode
// into the entity of a check step throw a <Name>Error; the errors of dependencies are thrown as
// they are.
func renderExecute(uc *ir.UseCase) (string, error) {
	r := &tsRenderer{recv: "input", vars: map[string]string{}}
	errName := ir.ErrorName(uc.Name)
	result := "void"
	if len(uc.Outputs) > 0 {
		result = ir.OutputName(uc.Name)
	}
	params := ""
	if len(uc.Inputs) > 0 || len(uc.Invariants) > 0 {
		param := "input"
		if len(uc.Invariants) == 0 && !usesInput(uc) {
			// The underscore keeps noUnusedParameters quiet.
			param = "_input"
		}
		params = param + ": " + uc.Name + "Input"
	}
	fail := func(f ir.Failure) string {
		return fmt.Sprintf("throw new %s(%s, %s);", errName, tsString(f.Kind), tsString(f.Message))
	}

	var b strings.Builder
	fmt.Fprintf(&b, "/**\n * execute runs %s: it validates the input, then runs the steps in order. It throws a\n", uc.Name)
	fmt.Fprintf(&b, " * %s when %s fails on purpose, and the errors of its dependencies as they are.\n */\n", errName, uc.Name)
	fmt.Fprintf(&b, "async execute(%s): Promise<%s> {\n", params, result)
	if len(uc.Invariants) > 0 {
		fmt.Fprintf(&b, "    try {\n        input.validate();\n    } catch (err) {\n        throw new %s(%s, (err as Error).message);\n    }\n",
			errName, tsString(ir.FailInvalidInput))
	}
	refs := referencedSteps(uc)
	for _, s := range uc.Steps {
		if s.Fail != nil {
			cond, _ := r.expr(*s.When)
			fmt.Fprintf(&b, "    if (%s) {\n        %s\n    }\n", cond, fail(*s.Fail))
			continue
		}
		if c := s.Check; c != nil {
			record, _ := r.expr(c.Value)
			args := record
			if c.IDKey != "" {
				args += ", " + tsString(c.IDKey)
			}
			fmt.Fprintf(&b, "    try {\n        %s.fromRecord(%s);\n    } catch (err) {\n", c.Entity.Name, args)
			fmt.Fprintf(&b, "        throw new %s(%s, %s + (err as Error).message);\n    }\n",
				errName, tsString(ir.FailInvalidInput), tsString(ir.CheckMessage(c.Label, c.Entity.Name, "")))
			continue
		}
		args := make([]string, 0, len(s.Args))
		for _, arg := range s.Args {
			a, _ := r.expr(arg)
			args = append(args, a)
		}
		call := fmt.Sprintf("await this.%s.%s(%s)", s.Call, ir.TSMethodName(s.Method.Name), strings.Join(args, ", "))
		if !s.Method.HasResult() || (!refs[s.Name] && s.IfMissing == nil) {
			fmt.Fprintf(&b, "    %s;\n", call)
			continue
		}
		v := ir.StepVarName(s.Name)
		fmt.Fprintf(&b, "    const %s = %s;\n", v, call)
		if s.IfMissing != nil {
			fmt.Fprintf(&b, "    if (%s === undefined) {\n        %s\n    }\n", v, fail(*s.IfMissing))
		}
		r.vars[s.Name] = v
	}
	if len(uc.Outputs) > 0 {
		b.WriteString("    return {\n")
		for i, out := range uc.Outputs {
			v, _ := r.expr(uc.Results[i])
			fmt.Fprintf(&b, "        %s: %s,\n", ir.TSName(out.Name), v)
		}
		b.WriteString("    };\n")
	}
	b.WriteString("}\n")
	if r.err != nil {
		return "", r.err
	}
	return b.String(), nil
}
