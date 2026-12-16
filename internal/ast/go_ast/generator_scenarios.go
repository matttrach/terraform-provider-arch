// Copyright matttrach 2026

package go_ast

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// GenerateUseCaseScenarios synthesizes Test<Name>, which runs Execute once per scenario case, in a
// subtest named after the scenario. Each dependency a step calls is a Fake<Port> from the
// <domain>test package beside the ports, whose method returns what the scenario gives each step
// that calls it; the other dependencies are nil. The subtest checks the failure kind, the error
// of a dependency, or success and the expected outputs; the message of a failed check step too. The test lives outside the application
// package, which is imported from <appModule>/application; the ports and their fakes are imported
// from <portModule>/domain/<domain>.
func (e *Editor) GenerateUseCaseScenarios(uc *ir.UseCase, appModule, portModule string) error {
	domainPkg := portModule + "/domain/" + uc.Domain
	imports := map[string]bool{"context": true, "testing": true, appModule + "/application": true}
	calls := stepsByDependency(uc)
	depNames := slices.Sorted(maps.Keys(uc.Dependencies))

	var b strings.Builder
	fmt.Fprintf(&b, "// Test%s runs Execute for each scenario, with fakes of the dependencies the steps call.\n", uc.Name)
	fmt.Fprintf(&b, "func Test%s(t *testing.T) {\n", uc.Name)
	for _, c := range uc.ScenarioCases {
		fmt.Fprintf(&b, "\tt.Run(%s, func(t *testing.T) {\n", strconv.Quote(c.Scenario))
		for _, s := range uc.Steps {
			if c.Stubs[s.Name].Error {
				imports["errors"] = true
				fmt.Fprintf(&b, "\t\t%s := errors.New(%s)\n", goStepErr(s.Name), strconv.Quote(s.Name+" failed"))
			}
		}
		args := make([]string, 0, len(depNames))
		for _, dep := range depNames {
			steps := calls[dep]
			if len(steps) == 0 {
				args = append(args, "nil")
				continue
			}
			imports[domainPkg+"/"+uc.Domain+"test"] = true
			m := steps[0].Method
			if len(ir.MethodRefs([]ir.Method{m})) > 0 {
				imports[domainPkg] = true
			}
			if ir.MethodsUse([]ir.Method{m}, ir.KindTime) {
				imports["time"] = true
			}
			v := "fake" + ir.GoName(dep)
			fmt.Fprintf(&b, "\t\t%s := &%stest.%s{}\n", v, uc.Domain, ir.FakeName(uc.Dependencies[dep].Port))
			if len(steps) > 1 {
				fmt.Fprintf(&b, "\t\tcalls%s := 0\n", ir.GoName(dep))
			}
			fmt.Fprintf(&b, "\t\t%s.%sFunc = func(%s) %s {\n", v, m.Name, goStubParams(m, uc.Domain), goStubResults(m, uc.Domain))
			if len(steps) == 1 {
				b.WriteString(goStubBody(steps[0], c.Stubs[steps[0].Name], uc.Domain))
			} else {
				fmt.Fprintf(&b, "\t\t\tcalls%s++\n\t\t\tswitch calls%s {\n", ir.GoName(dep), ir.GoName(dep))
				for i, s := range steps {
					if i < len(steps)-1 {
						fmt.Fprintf(&b, "\t\t\tcase %d:\n", i+1)
					} else {
						b.WriteString("\t\t\tdefault:\n")
					}
					b.WriteString(goStubBody(s, c.Stubs[s.Name], uc.Domain))
				}
				b.WriteString("\t\t\t}\n")
			}
			b.WriteString("\t\t}\n")
			args = append(args, v)
		}
		fmt.Fprintf(&b, "\t\tuc := application.New%s(%s)\n", uc.Name, strings.Join(args, ", "))

		input := ""
		if len(uc.Inputs) > 0 || len(uc.Invariants) > 0 {
			fields := make([]string, 0, len(uc.Inputs))
			for _, in := range uc.Inputs {
				v, ok := c.Values[in.Name]
				if !ok {
					v = zeroValue(in.Type)
				}
				fields = append(fields, ir.GoName(in.Name)+": "+goLiteral(v))
			}
			input = fmt.Sprintf(", application.%sInput{%s}", uc.Name, strings.Join(fields, ", "))
		}
		success := c.ExpectKind == "" && c.ExpectStep == ""
		lhs := "err"
		if len(uc.Outputs) > 0 {
			lhs = "_, err"
			if success && len(c.Outputs) > 0 {
				lhs = "out, err"
			}
		}
		fmt.Fprintf(&b, "\t\t%s := uc.Execute(context.Background()%s)\n", lhs, input)

		switch {
		case c.ExpectKind != "":
			imports["errors"] = true
			fmt.Fprintf(&b, "\t\tvar ucErr *application.%s\n", ir.ErrorName(uc.Name))
			message := ""
			if c.ExpectMessage != "" {
				message = " || ucErr.Message != " + strconv.Quote(c.ExpectMessage)
			}
			fmt.Fprintf(&b, "\t\tif !errors.As(err, &ucErr) || ucErr.Kind != %s%s {\n\t\t\tt.Fatalf(%s, err)\n\t\t}\n",
				strconv.Quote(c.ExpectKind), message, strconv.Quote("expected a "+c.ExpectKind+" failure, got %v"))
		case c.ExpectStep != "":
			imports["errors"] = true
			fmt.Fprintf(&b, "\t\tif !errors.Is(err, %s) {\n\t\t\tt.Fatalf(%s, err)\n\t\t}\n",
				goStepErr(c.ExpectStep), strconv.Quote("expected the error of step "+c.ExpectStep+", got %v"))
		default:
			b.WriteString("\t\tif err != nil {\n\t\t\tt.Fatalf(\"expected success, got %v\", err)\n\t\t}\n")
			for _, out := range uc.Outputs {
				want, ok := c.Outputs[out.Name]
				if !ok {
					continue
				}
				field := ir.GoName(out.Name)
				fmt.Fprintf(&b, "\t\tif out.%s != %s {\n\t\t\tt.Errorf(%s, out.%s)\n\t\t}\n",
					field, goLiteral(want), strconv.Quote(field+" = %v, want "+strings.ReplaceAll(goLiteral(want), "%", "%%")), field)
			}
		}
		b.WriteString("\t})\n")
	}
	b.WriteString("}\n")
	return e.appendSource(b.String(), imports)
}

// stepsByDependency returns the call steps of a use case by the dependency they call, in order.
func stepsByDependency(uc *ir.UseCase) map[string][]ir.Step {
	calls := map[string][]ir.Step{}
	for _, s := range uc.Steps {
		if s.Call != "" {
			calls[s.Call] = append(calls[s.Call], s)
		}
	}
	return calls
}

// goStepErr is the variable holding the error a scenario gives a step.
func goStepErr(step string) string {
	return "err" + ir.GoName(step)
}

// goStubParams renders the parameters of a fake's method handler, all unnamed.
func goStubParams(m ir.Method, qual string) string {
	params := []string{"_ context.Context"}
	for _, p := range m.Params {
		params = append(params, "_ "+goQualifiedType(p.Type, qual))
	}
	return strings.Join(params, ", ")
}

// goStubResults renders the results of a fake's method handler.
func goStubResults(m ir.Method, qual string) string {
	if !m.HasResult() {
		return "error"
	}
	return "(" + goResultType(m, qual) + ", error)"
}

// goStubBody renders the statements of a fake's method handler returning stub for step.
func goStubBody(step ir.Step, stub ir.Stub, qual string) string {
	m := step.Method
	ret := func(v string) string {
		if !m.HasResult() {
			return "\t\t\treturn " + v + "\n"
		}
		return "\t\t\treturn " + v + ", nil\n"
	}
	switch {
	case stub.Error && !m.HasResult():
		return "\t\t\treturn " + goStepErr(step.Name) + "\n"
	case stub.Error:
		return "\t\t\treturn " + goZero(m, qual) + ", " + goStepErr(step.Name) + "\n"
	case !m.HasResult():
		return "\t\t\treturn nil\n"
	case stub.Absent:
		return ret("nil")
	}
	t := goQualifiedType(*m.Returns, qual)
	pointer := m.ReturnsOptional && !m.Returns.Collection()
	if stub.Value != nil {
		if pointer {
			return fmt.Sprintf("\t\t\tvar v %s = %s\n", t, goLiteral(stub.Value)) + ret("&v")
		}
		return ret(goLiteral(stub.Value))
	}
	switch {
	case m.Returns.Collection() || m.Returns.Kind == ir.KindRef:
		if pointer {
			return ret("&" + t + "{}")
		}
		return ret(t + "{}")
	case pointer:
		return ret("new(" + t + ")")
	}
	return ret(goZero(m, qual))
}
