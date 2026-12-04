// Copyright matttrach 2026

package go_ast

import (
	"fmt"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// GenerateEntity synthesizes a domain entity: a <Name> struct with an ID and one field per entity
// field, in order, tagged with its snake_case JSON name, and a New<Name> constructor (a separate
// symbol) that takes the id and the required fields. Optional scalars and references are pointers;
// optional fields are omitted from JSON when empty. The time package is imported when a field uses
// it. Callers remove both symbols first.
func (e *Editor) GenerateEntity(entity ir.Entity) error {
	src, imports := renderEntity(entity)
	return e.appendSource(src, imports)
}

func renderEntity(entity ir.Entity) (string, map[string]bool) {
	imports := map[string]bool{}
	var b strings.Builder
	fmt.Fprintf(&b, "// %s is an entity of the %s domain.\ntype %s struct {\n", entity.Name, entity.Domain, entity.Name)
	b.WriteString("\tID string `json:\"id\"`\n")
	for _, f := range entity.Fields {
		if f.Type.Uses(ir.KindTime) {
			imports["time"] = true
		}
		typ := goFieldType(f.Type)
		tag := f.Name
		if f.Optional {
			tag += ",omitempty"
			if !f.Type.Collection() {
				typ = "*" + typ
			}
		}
		fmt.Fprintf(&b, "\t%s %s `json:%q`\n", ir.GoName(f.Name), typ, tag)
	}
	b.WriteString("}\n")

	params := []string{"id string"}
	elts := []string{"\t\tID: id,\n"}
	for _, f := range entity.Fields {
		if f.Optional {
			continue
		}
		p := ir.ParamName(f.Name)
		params = append(params, p+" "+goFieldType(f.Type))
		elts = append(elts, fmt.Sprintf("\t\t%s: %s,\n", ir.GoName(f.Name), p))
	}
	fmt.Fprintf(&b, "\n// New%s builds the %s entity from its id and required fields.\nfunc New%s(%s) *%s {\n\treturn &%s{\n%s\t}\n}\n",
		entity.Name, entity.Name, entity.Name, strings.Join(params, ", "), entity.Name, entity.Name, strings.Join(elts, ""))
	return b.String(), imports
}

// goFieldType is the Go type of a required field of type t.
func goFieldType(t ir.FieldType) string {
	switch t.Kind {
	case ir.KindInt:
		return "int64"
	case ir.KindDouble:
		return "float64"
	case ir.KindBool:
		return "bool"
	case ir.KindTime:
		return "time.Time"
	case ir.KindList:
		return "[]" + goFieldType(*t.Elem)
	case ir.KindMap:
		return "map[string]" + goFieldType(*t.Elem)
	case ir.KindRef:
		return t.Ref
	default:
		return "string"
	}
}
