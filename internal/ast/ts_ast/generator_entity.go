// Copyright matttrach 2026

package ts_ast

import (
	"fmt"
	"slices"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// GenerateEntity adds the exported <Name> class of a domain entity: an id and one property per
// entity field, in order; a constructor taking the id, then the required fields, then the optional
// ones; toJSON, which renames the properties to their snake_case JSON keys; and a static fromJSON
// that rebuilds the entity, turning ISO strings back into Dates and nested objects back into the
// entities they refer to. Referenced entities are imported from ./<Ref>.ts. The class is added
// without checking for an existing one, so callers remove the symbol first.
func GenerateEntity(filepath string, entity ir.Entity) error {
	var imports []valueImport
	for _, ref := range entityRefs(entity) {
		imports = append(imports, valueImport{Name: ref, ModuleSpecifier: "./" + ref + ".ts"})
	}
	return appendStatements(filepath, renderEntity(entity), imports)
}

// entityRefs returns the other entities the entity's fields refer to, sorted.
func entityRefs(entity ir.Entity) []string {
	var refs []string
	for _, f := range entity.Fields {
		for _, ref := range f.Type.Refs() {
			if ref != entity.Name && !slices.Contains(refs, ref) {
				refs = append(refs, ref)
			}
		}
	}
	slices.Sort(refs)
	return refs
}

func renderEntity(entity ir.Entity) string {
	name := entity.Name
	ordered := make([]ir.Field, 0, len(entity.Fields))
	for _, f := range entity.Fields {
		if !f.Optional {
			ordered = append(ordered, f)
		}
	}
	for _, f := range entity.Fields {
		if f.Optional {
			ordered = append(ordered, f)
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "/** %s is an entity of the %s domain. */\nexport class %s {\n", name, entity.Domain, name)
	b.WriteString("    id: string;\n")
	for _, f := range entity.Fields {
		if f.Optional {
			fmt.Fprintf(&b, "    %s?: %s | undefined;\n", ir.TSName(f.Name), tsFieldType(f.Type))
		} else {
			fmt.Fprintf(&b, "    %s: %s;\n", ir.TSName(f.Name), tsFieldType(f.Type))
		}
	}

	params := []string{"id: string"}
	for _, f := range ordered {
		sep := ": "
		if f.Optional {
			sep = "?: "
		}
		params = append(params, ir.ParamName(f.Name)+sep+tsFieldType(f.Type))
	}
	fmt.Fprintf(&b, "\n    constructor(%s) {\n        this.id = id;\n", strings.Join(params, ", "))
	for _, f := range entity.Fields {
		fmt.Fprintf(&b, "        this.%s = %s;\n", ir.TSName(f.Name), ir.ParamName(f.Name))
	}
	b.WriteString("    }\n")

	fmt.Fprintf(&b, "\n    /** toJSON returns the JSON form of the %s, keyed by snake_case field names. */\n", name)
	b.WriteString("    toJSON(): Record<string, unknown> {\n        return {\n            id: this.id,\n")
	for _, f := range entity.Fields {
		fmt.Fprintf(&b, "            %s: this.%s,\n", f.Name, ir.TSName(f.Name))
	}
	b.WriteString("        };\n    }\n")

	fmt.Fprintf(&b, "\n    /** fromJSON builds a %s from its JSON form. */\n", name)
	fmt.Fprintf(&b, "    static fromJSON(json: Record<string, unknown>): %s {\n        return new %s(\n", name, name)
	b.WriteString("            json[\"id\"] as string,\n")
	for _, f := range ordered {
		value := fmt.Sprintf("json[%q]", f.Name)
		conv := fromJSON(value, f.Type, 0)
		if f.Optional {
			conv = fmt.Sprintf("%s == null ? undefined : %s", value, conv)
		}
		fmt.Fprintf(&b, "            %s,\n", conv)
	}
	b.WriteString("        );\n    }\n}\n")
	return b.String()
}

// tsFieldType is the TypeScript type of a field of type t.
func tsFieldType(t ir.FieldType) string {
	switch t.Kind {
	case ir.KindInt, ir.KindDouble:
		return "number"
	case ir.KindBool:
		return "boolean"
	case ir.KindTime:
		return "Date"
	case ir.KindList:
		return tsFieldType(*t.Elem) + "[]"
	case ir.KindMap:
		return "Record<string, " + tsFieldType(*t.Elem) + ">"
	case ir.KindRef:
		return t.Ref
	default:
		return "string"
	}
}

// fromJSON renders the expression that turns value, a parsed JSON value, into a field of type t.
// depth numbers the callback parameters of nested collections so they don't shadow each other.
func fromJSON(value string, t ir.FieldType, depth int) string {
	if !t.Uses(ir.KindTime) && !t.Uses(ir.KindRef) {
		return fmt.Sprintf("(%s as %s)", value, tsFieldType(t))
	}
	v := fmt.Sprintf("v%d", depth)
	switch t.Kind {
	case ir.KindTime:
		return fmt.Sprintf("new Date(%s as string)", value)
	case ir.KindRef:
		return fmt.Sprintf("%s.fromJSON(%s as Record<string, unknown>)", t.Ref, value)
	case ir.KindList:
		return fmt.Sprintf("(%s as unknown[]).map((%s) => %s)", value, v, fromJSON(v, *t.Elem, depth+1))
	default: // ir.KindMap
		k := fmt.Sprintf("k%d", depth)
		return fmt.Sprintf("Object.fromEntries(Object.entries(%s as Record<string, unknown>).map(([%s, %s]) => [%s, %s]))",
			value, k, v, k, fromJSON(v, *t.Elem, depth+1))
	}
}
