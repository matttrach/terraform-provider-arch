// Copyright matttrach 2026

package ts_ast

import (
	"fmt"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// GeneratePort adds the exported <Name> interface of a port, with one method per port method, in
// order. Methods return a Promise: of void, of their result, or of their result or undefined when
// it is optional. Entities the methods use are imported, type-only, from ./<Entity>. The interface
// is added without checking for an existing one, so callers remove the symbol first.
func GeneratePort(filepath string, port ir.Port) error {
	var b strings.Builder
	fmt.Fprintf(&b, "/** %s is a port of the %s domain. */\nexport interface %s {\n", port.Name, port.Domain, port.Name)
	for _, m := range port.Methods {
		fmt.Fprintf(&b, "    %s(%s): %s;\n", ir.TSMethodName(m.Name), tsParams(m, ""), tsPromise(m))
	}
	b.WriteString("}\n")
	return appendWithImports(filepath, b.String(), nil, entityTypeImports(port.Methods, func(ref string) string { return "./" + ref }))
}

// GeneratePortFake adds Fake<Port>, an exported in-memory test double for a port, in the
// <domain>test directory beside the domain. Each method pushes its arguments onto calls.<method>,
// then calls <method>Func when it is set. Otherwise it resolves to nothing, to undefined for an
// optional result, or rejects for a required result that is not stubbed. The port and the entities
// it uses are imported, type-only, from the domain. The class is added without checking for an
// existing one, so callers remove the symbol first.
func GeneratePortFake(filepath string, port ir.Port) error {
	name := ir.FakeName(port.Name)
	var b strings.Builder
	fmt.Fprintf(&b, "/**\n * %s is an in-memory %s for tests. Each method records its arguments in calls\n", name, port.Name)
	b.WriteString(" * and calls <method>Func when it is set. Otherwise it resolves to nothing, to undefined for an\n")
	b.WriteString(" * optional result, or rejects for a required result that is not stubbed.\n */\n")
	fmt.Fprintf(&b, "export class %s implements %s {\n", name, port.Name)
	b.WriteString("    /** The arguments of each call, by method. */\n    readonly calls: {\n")
	var empty []string
	for _, m := range port.Methods {
		ts := ir.TSMethodName(m.Name)
		var labels []string
		for _, p := range m.Params {
			labels = append(labels, ir.MethodParamName(p.Name)+": "+tsFieldType(p.Type))
		}
		fmt.Fprintf(&b, "        %s: [%s][];\n", ts, strings.Join(labels, ", "))
		empty = append(empty, ts+": []")
	}
	fmt.Fprintf(&b, "    } = { %s };\n", strings.Join(empty, ", "))
	for _, m := range port.Methods {
		ts := ir.TSMethodName(m.Name)
		fmt.Fprintf(&b, "\n    /** Handles calls to %s, when set. */\n    %sFunc: ((%s) => %s) | undefined = undefined;\n", ts, ts, tsParams(m, ""), tsPromise(m))
	}
	for _, m := range port.Methods {
		ts := ir.TSMethodName(m.Name)
		var args []string
		for _, p := range m.Params {
			args = append(args, ir.MethodParamName(p.Name))
		}
		fmt.Fprintf(&b, "\n    async %s(%s): %s {\n", ts, tsParams(m, ""), tsPromise(m))
		fmt.Fprintf(&b, "        this.calls.%s.push([%s]);\n", ts, strings.Join(args, ", "))
		fmt.Fprintf(&b, "        if (this.%sFunc) {\n            return this.%sFunc(%s);\n        }\n", ts, ts, strings.Join(args, ", "))
		switch {
		case !m.HasResult():
		case m.ReturnsOptional:
			b.WriteString("        return undefined;\n")
		default:
			fmt.Fprintf(&b, "        throw new Error(%s);\n", tsString(fmt.Sprintf("%s.%s is not stubbed: set %sFunc", name, ts, ts)))
		}
		b.WriteString("    }\n")
	}
	b.WriteString("}\n")

	imports := []valueImport{{Name: port.Name, ModuleSpecifier: "../" + port.Name}}
	imports = append(imports, entityTypeImports(port.Methods, func(ref string) string { return "../" + ref })...)
	return appendWithImports(filepath, b.String(), nil, imports)
}

// GeneratePortUnimplemented adds Unimplemented<Port>, an exported class implementing the port
// whose methods all reject with a "<Port>.<method> is not implemented" error. Adapters extend it.
// Entities the methods use are imported, type-only, from ./<Entity>. The class is added without
// checking for an existing one, so callers remove the symbol first.
func GeneratePortUnimplemented(filepath string, port ir.Port) error {
	name := ir.UnimplementedName(port.Name)
	var b strings.Builder
	fmt.Fprintf(&b, "/**\n * %s implements %s with methods that reject as not implemented.\n", name, port.Name)
	b.WriteString(" * Adapters extend it, so they only define the methods they implement.\n */\n")
	fmt.Fprintf(&b, "export class %s implements %s {\n", name, port.Name)
	for i, m := range port.Methods {
		if i > 0 {
			b.WriteString("\n")
		}
		ts := ir.TSMethodName(m.Name)
		// The parameters are unused; the underscore keeps noUnusedParameters quiet.
		fmt.Fprintf(&b, "    async %s(%s): %s {\n        throw new Error(%s);\n    }\n",
			ts, tsParams(m, "_"), tsPromise(m), tsString(fmt.Sprintf("%s.%s is not implemented", port.Name, ts)))
	}
	b.WriteString("}\n")
	return appendWithImports(filepath, b.String(), nil, entityTypeImports(port.Methods, func(ref string) string { return "./" + ref }))
}

// GenerateAdapter adds an exported class named after the adapter that extends its port's
// Unimplemented<Port>, so the methods it doesn't define reject as not implemented, and it keeps
// type checking when the port gains a method. The base class is imported from
// ../domain/<Domain>/<Port>.ts, or from <Module>/domain/<Domain>/<Port>.ts when the port is owned
// by another package. The class is added without checking for an existing one, so callers remove
// the symbol first.
func GenerateAdapter(filepath string, adapter ir.Adapter) error {
	specifier := "../domain/" + adapter.Domain + "/" + adapter.Port + ".ts"
	if adapter.Module != "" {
		specifier = adapter.Module + "/domain/" + adapter.Domain + "/" + adapter.Port + ".ts"
	}
	base := ir.UnimplementedName(adapter.Port)
	imports := []valueImport{{Name: base, ModuleSpecifier: specifier}}
	if adapter.Kind != "" {
		return generateKindAdapter(filepath, adapter, base, imports)
	}
	src := fmt.Sprintf("/** %s is the %s adapter for %s.%s. */\nexport class %s extends %s {}\n",
		adapter.Name, adapter.Type, adapter.Domain, adapter.Port, adapter.Name, base)
	return appendWithImports(filepath, src, imports, nil)
}

// tsParams renders a method's parameter list, each name prefixed with prefix.
func tsParams(m ir.Method, prefix string) string {
	params := make([]string, 0, len(m.Params))
	for _, p := range m.Params {
		params = append(params, prefix+ir.MethodParamName(p.Name)+": "+tsFieldType(p.Type))
	}
	return strings.Join(params, ", ")
}

// tsPromise is a method's return type.
func tsPromise(m ir.Method) string {
	if !m.HasResult() {
		return "Promise<void>"
	}
	t := tsFieldType(*m.Returns)
	if m.ReturnsOptional {
		t += " | undefined"
	}
	return "Promise<" + t + ">"
}

// entityTypeImports lists a type-only import for each entity the methods use, from specifier(entity).
func entityTypeImports(methods []ir.Method, specifier func(string) string) []valueImport {
	var imports []valueImport
	for _, ref := range ir.MethodRefs(methods) {
		imports = append(imports, valueImport{Name: ref, ModuleSpecifier: specifier(ref)})
	}
	return imports
}
