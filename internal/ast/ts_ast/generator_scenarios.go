// Copyright matttrach 2026

package ts_ast

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// GenerateUseCaseScenarios adds a describe("<Name>") block that runs execute once per scenario
// case, in a test named after the scenario. Each dependency a step calls is a Fake<Port> from
// ../domain/<domain>/<domain>test/, whose method returns what the scenario gives each step that
// calls it; the other dependencies are undefined. The test checks the failure kind, the error of
// a dependency, or success and the expected outputs; the message of a failed check step too. The block is added without checking for an
// existing one, so callers remove the symbol first.
func GenerateUseCaseScenarios(filepath string, uc *ir.UseCase) error {
	src, imports := renderUseCaseScenarios(uc)
	return appendStatements(filepath, src, imports)
}

func renderUseCaseScenarios(uc *ir.UseCase) (string, []valueImport) {
	calls := map[string][]ir.Step{}
	for _, s := range uc.Steps {
		if s.Call != "" {
			calls[s.Call] = append(calls[s.Call], s)
		}
	}
	depNames := slices.Sorted(maps.Keys(uc.Dependencies))
	withInput := len(uc.Inputs) > 0 || len(uc.Invariants) > 0
	app := "./" + uc.Name + ".ts"
	imports := []valueImport{{Name: uc.Name, ModuleSpecifier: app}}
	if withInput {
		imports = append(imports, valueImport{Name: uc.Name + "Input", ModuleSpecifier: app})
	}
	fakes := map[string]bool{}
	withError := false

	var b strings.Builder
	fmt.Fprintf(&b, "describe(%s, () => {\n", tsString(uc.Name))
	for _, c := range uc.ScenarioCases {
		fmt.Fprintf(&b, "    it(%s, async () => {\n", tsString(c.Scenario))
		for _, s := range uc.Steps {
			if c.Stubs[s.Name].Error {
				fmt.Fprintf(&b, "        const %s = new Error(%s);\n", tsStepErr(s.Name), tsString(s.Name+" failed"))
			}
		}
		args := make([]string, 0, len(depNames))
		for _, dep := range depNames {
			steps := calls[dep]
			if len(steps) == 0 {
				args = append(args, "undefined as never")
				continue
			}
			port := uc.Dependencies[dep].Port
			fakes[port] = true
			m := steps[0].Method
			v := "fake" + ir.GoName(dep)
			method := ir.TSMethodName(m.Name)
			fmt.Fprintf(&b, "        const %s = new %s();\n", v, ir.FakeName(port))
			if len(steps) == 1 {
				fmt.Fprintf(&b, "        %s.%sFunc = async () => %s;\n", v, method, tsStubExpr(steps[0], c.Stubs[steps[0].Name]))
			} else {
				counter := "calls" + ir.GoName(dep)
				fmt.Fprintf(&b, "        let %s = 0;\n", counter)
				fmt.Fprintf(&b, "        %s.%sFunc = async () => {\n            %s++;\n            switch (%s) {\n", v, method, counter, counter)
				for i, s := range steps {
					if i < len(steps)-1 {
						fmt.Fprintf(&b, "                case %d:\n", i+1)
					} else {
						b.WriteString("                default:\n")
					}
					fmt.Fprintf(&b, "                    %s\n", tsStubStmt(s, c.Stubs[s.Name]))
				}
				b.WriteString("            }\n        };\n")
			}
			args = append(args, v)
		}
		fmt.Fprintf(&b, "        const uc = new %s(%s);\n", uc.Name, strings.Join(args, ", "))

		input := ""
		if withInput {
			if len(uc.Inputs) == 0 {
				input = fmt.Sprintf("new %sInput()", uc.Name)
			} else {
				fields := make([]string, 0, len(uc.Inputs))
				for _, in := range uc.Inputs {
					v, ok := c.Values[in.Name]
					if !ok {
						v = zeroValue(in.Type)
					}
					fields = append(fields, ir.TSName(in.Name)+": "+tsLiteral(v))
				}
				input = fmt.Sprintf("new %sInput({ %s })", uc.Name, strings.Join(fields, ", "))
			}
		}
		call := fmt.Sprintf("await uc.execute(%s);", input)

		switch {
		case c.ExpectKind != "" || c.ExpectStep != "":
			fmt.Fprintf(&b, "        let caught: unknown;\n        try {\n            %s\n        } catch (err) {\n            caught = err;\n        }\n", call)
			if c.ExpectKind != "" {
				withError = true
				message := ""
				if c.ExpectMessage != "" {
					message = " || caught.message !== " + tsString(c.ExpectMessage)
				}
				fmt.Fprintf(&b, "        if (!(caught instanceof %s) || caught.kind !== %s%s) {\n", ir.ErrorName(uc.Name), tsString(c.ExpectKind), message)
				fmt.Fprintf(&b, "            throw new Error(%s + String(caught));\n        }\n", tsString("expected a "+c.ExpectKind+" failure, got "))
			} else {
				fmt.Fprintf(&b, "        if (caught !== %s) {\n", tsStepErr(c.ExpectStep))
				fmt.Fprintf(&b, "            throw new Error(%s + String(caught));\n        }\n", tsString("expected the error of step "+c.ExpectStep+", got "))
			}
		case len(c.Outputs) > 0:
			fmt.Fprintf(&b, "        const out = %s\n", call)
			for _, out := range uc.Outputs {
				want, ok := c.Outputs[out.Name]
				if !ok {
					continue
				}
				field := ir.TSName(out.Name)
				fmt.Fprintf(&b, "        if (out.%s !== %s) {\n", field, tsLiteral(want))
				fmt.Fprintf(&b, "            throw new Error(%s + String(out.%s));\n        }\n", tsString(field+" should be "+tsLiteral(want)+", got "), field)
			}
		default:
			fmt.Fprintf(&b, "        %s\n", call)
		}
		b.WriteString("    });\n")
	}
	b.WriteString("});\n")

	if withError {
		imports = append(imports, valueImport{Name: ir.ErrorName(uc.Name), ModuleSpecifier: app})
	}
	for _, port := range slices.Sorted(maps.Keys(fakes)) {
		imports = append(imports, valueImport{
			Name:            ir.FakeName(port),
			ModuleSpecifier: "../domain/" + uc.Domain + "/" + uc.Domain + "test/" + ir.FakeName(port) + ".ts",
		})
	}
	return b.String(), imports
}

// tsStepErr is the constant holding the error a scenario gives a step.
func tsStepErr(step string) string {
	return "err" + ir.GoName(step)
}

// tsStubExpr renders the body of a fake's async method handler, as an expression, returning stub.
func tsStubExpr(step ir.Step, stub ir.Stub) string {
	m := step.Method
	switch {
	case stub.Error:
		return "{\n            throw " + tsStepErr(step.Name) + ";\n        }"
	case !m.HasResult():
		return "{}"
	case stub.Absent:
		return "undefined"
	case stub.Value != nil:
		return tsLiteral(stub.Value)
	}
	return tsPresent(*m.Returns)
}

// tsStubStmt renders the statement of a fake's method handler returning stub for step.
func tsStubStmt(step ir.Step, stub ir.Stub) string {
	m := step.Method
	switch {
	case stub.Error:
		return "throw " + tsStepErr(step.Name) + ";"
	case !m.HasResult():
		return "return;"
	case stub.Absent:
		return "return undefined;"
	case stub.Value != nil:
		return "return " + tsLiteral(stub.Value) + ";"
	}
	return "return " + tsPresent(*m.Returns) + ";"
}

// tsPresent is a present value of type t: an empty collection, an empty object standing for an
// entity, the epoch, or the zero value of a scalar.
func tsPresent(t ir.FieldType) string {
	switch t.Kind {
	case ir.KindList:
		return "[]"
	case ir.KindMap:
		return "({})"
	case ir.KindRef:
		// Execute passes entities along whole, so an empty object stands for one.
		return "({}) as never"
	case ir.KindTime:
		return "new Date(0)"
	case ir.KindInt, ir.KindDouble:
		return "0"
	case ir.KindBool:
		return "false"
	default:
		return `""`
	}
}
