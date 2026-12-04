// Copyright matttrach 2026

package go_ast

import (
	"fmt"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// GeneratePort synthesizes a port: a <Name> interface with one method per port method, in order.
// Each method takes a context.Context first and returns an error last, after its result when it
// has one. The context and time packages are imported when used. Callers remove the symbol first.
func (e *Editor) GeneratePort(port ir.Port) error {
	var b strings.Builder
	fmt.Fprintf(&b, "// %s is a port of the %s domain.\n", port.Name, port.Domain)
	if len(port.Methods) == 0 {
		fmt.Fprintf(&b, "type %s interface{}\n", port.Name)
		return e.appendSource(b.String(), nil)
	}
	fmt.Fprintf(&b, "type %s interface {\n", port.Name)
	for _, m := range port.Methods {
		params, results := goSignature(m, "")
		fmt.Fprintf(&b, "\t%s(%s) %s\n", m.Name, params, results)
	}
	b.WriteString("}\n")
	return e.appendSource(b.String(), methodImports(port.Methods, false))
}

// GeneratePortUnimplemented synthesizes Unimplemented<Port>, an implementation of the port whose
// methods all return a "<Port>.<Method> is not implemented" error, and a compile-time assertion
// that it implements the port. Adapters embed it. Callers remove the symbol first.
func (e *Editor) GeneratePortUnimplemented(port ir.Port) error {
	name := ir.UnimplementedName(port.Name)
	var b strings.Builder
	fmt.Fprintf(&b, "// %s implements %s with methods that fail as not implemented. Adapters embed it,\n", name, port.Name)
	b.WriteString("// so they only define the methods they implement.\n")
	fmt.Fprintf(&b, "type %s struct{}\n\nvar _ %s = %s{}\n", name, port.Name, name)
	for _, m := range port.Methods {
		params, results := goSignature(m, "")
		msg := fmt.Sprintf("%s.%s is not implemented", port.Name, m.Name)
		fmt.Fprintf(&b, "\n// %s is not implemented.\nfunc (%s) %s(%s) %s {\n", m.Name, name, m.Name, params, results)
		if m.HasResult() {
			fmt.Fprintf(&b, "\treturn %s, errors.New(%q)\n}\n", goZero(m, ""), msg)
		} else {
			fmt.Fprintf(&b, "\treturn errors.New(%q)\n}\n", msg)
		}
	}
	return e.appendSource(b.String(), methodImports(port.Methods, true))
}

// GeneratePortFake synthesizes Fake<Port>, an in-memory test double for a port, in the
// <domain>test package beside the domain; the port is imported from <modulePath>/domain/<domain>.
// Each method appends its arguments to <Method>Calls, then calls <Method>Func when it is set.
// Otherwise it returns a nil error, a missing optional result, or an error saying a required
// result is not stubbed. A compile-time assertion checks the fake implements the port. Callers
// remove the symbol first.
func (e *Editor) GeneratePortFake(port ir.Port, modulePath string) error {
	name := ir.FakeName(port.Name)
	qual := port.Domain
	var b strings.Builder
	fmt.Fprintf(&b, "// %s is an in-memory %s.%s for tests. Each method records its arguments in\n", name, qual, port.Name)
	b.WriteString("// <Method>Calls and calls <Method>Func when it is set. Otherwise it returns no error, no\n")
	b.WriteString("// optional result, or an error for a required result that is not stubbed.\n")
	fmt.Fprintf(&b, "type %s struct {\n\tmu sync.Mutex\n", name)
	for _, m := range port.Methods {
		params, results := goSignature(m, qual)
		fmt.Fprintf(&b, "\n\t// %sFunc, when set, handles calls to %s.\n\t%sFunc func(%s) %s\n", m.Name, m.Name, m.Name, params, results)
		fmt.Fprintf(&b, "\t// %sCalls holds the arguments of each call to %s.\n\t%sCalls []%s\n", m.Name, m.Name, m.Name, callStruct(m, qual))
	}
	b.WriteString("}\n")
	fmt.Fprintf(&b, "\nvar _ %s.%s = (*%s)(nil)\n", qual, port.Name, name)

	for _, m := range port.Methods {
		params, results := goSignature(m, qual)
		args := []string{"ctx"}
		var values []string
		for _, p := range m.Params {
			args = append(args, goParamName(p.Name, qual))
			values = append(values, goParamName(p.Name, qual))
		}
		fmt.Fprintf(&b, "\n// %s records the call, then runs %sFunc.\nfunc (fake *%s) %s(%s) %s {\n", m.Name, m.Name, name, m.Name, params, results)
		fmt.Fprintf(&b, "\tfake.mu.Lock()\n\tfake.%sCalls = append(fake.%sCalls, %s{%s})\n\tfn := fake.%sFunc\n\tfake.mu.Unlock()\n",
			m.Name, m.Name, callStruct(m, qual), strings.Join(values, ", "), m.Name)
		fmt.Fprintf(&b, "\tif fn != nil {\n\t\treturn fn(%s)\n\t}\n", strings.Join(args, ", "))
		switch {
		case !m.HasResult():
			b.WriteString("\treturn nil\n")
		case m.ReturnsOptional:
			b.WriteString("\treturn nil, nil\n")
		default:
			fmt.Fprintf(&b, "\treturn %s, errors.New(%q)\n", goZero(m, qual), fmt.Sprintf("%s.%s is not stubbed: set %sFunc", name, m.Name, m.Name))
		}
		b.WriteString("}\n")
	}

	imports := methodImports(port.Methods, fakeNeedsErrors(port.Methods))
	imports["sync"] = true
	imports[modulePath+"/domain/"+port.Domain] = true
	return e.appendSource(b.String(), imports)
}

// goSignature renders the parameter list and results of a method. Entities are qualified with
// qual, the domain package name, unless it is "".
func goSignature(m ir.Method, qual string) (string, string) {
	params := []string{"ctx context.Context"}
	for _, p := range m.Params {
		params = append(params, goParamName(p.Name, qual)+" "+goQualifiedType(p.Type, qual))
	}
	if !m.HasResult() {
		return strings.Join(params, ", "), "error"
	}
	return strings.Join(params, ", "), "(" + goResultType(m, qual) + ", error)"
}

// goParamName is a parameter's Go name. Outside the domain package, a parameter named after it,
// such as photo in a photo domain, gets a trailing underscore so it doesn't shadow the package.
func goParamName(name, qual string) string {
	param := ir.MethodParamName(name)
	if qual != "" && param == qual {
		return param + "_"
	}
	return param
}

// goResultType is the Go type of a method's result: a pointer when it is an optional scalar or
// entity, since a nil collection already stands for a missing one.
func goResultType(m ir.Method, qual string) string {
	t := goQualifiedType(*m.Returns, qual)
	if m.ReturnsOptional && !m.Returns.Collection() {
		return "*" + t
	}
	return t
}

// goZero is the zero value of a method's result, returned beside an error.
func goZero(m ir.Method, qual string) string {
	if m.ReturnsOptional || m.Returns.Collection() {
		return "nil"
	}
	switch m.Returns.Kind {
	case ir.KindInt, ir.KindDouble:
		return "0"
	case ir.KindBool:
		return "false"
	case ir.KindTime:
		return "time.Time{}"
	case ir.KindRef:
		return goQualifiedType(*m.Returns, qual) + "{}"
	default:
		return `""`
	}
}

// callStruct is the anonymous struct type recording one call's arguments: one exported field per
// parameter.
func callStruct(m ir.Method, qual string) string {
	if len(m.Params) == 0 {
		return "struct{}"
	}
	fields := make([]string, 0, len(m.Params))
	for _, p := range m.Params {
		fields = append(fields, ir.GoName(p.Name)+" "+goQualifiedType(p.Type, qual))
	}
	return "struct{ " + strings.Join(fields, "; ") + " }"
}

// goQualifiedType is goFieldType with entities qualified by the package name qual, unless it is "".
func goQualifiedType(t ir.FieldType, qual string) string {
	switch t.Kind {
	case ir.KindList:
		return "[]" + goQualifiedType(*t.Elem, qual)
	case ir.KindMap:
		return "map[string]" + goQualifiedType(*t.Elem, qual)
	case ir.KindRef:
		if qual != "" {
			return qual + "." + t.Ref
		}
		return t.Ref
	default:
		return goFieldType(t)
	}
}

// methodImports are the packages method signatures need: context always, and time when a type
// uses it. With bodies, errors is added when a generated body builds one: every stub does, while
// a fake only does for a required result.
func methodImports(methods []ir.Method, bodies bool) map[string]bool {
	imports := map[string]bool{}
	if len(methods) == 0 {
		return imports
	}
	imports["context"] = true
	if ir.MethodsUse(methods, ir.KindTime) {
		imports["time"] = true
	}
	if bodies {
		imports["errors"] = true
	}
	return imports
}

// fakeNeedsErrors reports whether a fake builds an error: only for a required result.
func fakeNeedsErrors(methods []ir.Method) bool {
	for _, m := range methods {
		if m.HasResult() && !m.ReturnsOptional {
			return true
		}
	}
	return false
}
