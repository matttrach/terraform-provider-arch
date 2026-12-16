// Copyright matttrach 2026

package go_ast

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// GenerateEntity synthesizes a domain entity: a <Name> struct with an ID and one field per entity
// field, in order, tagged with its snake_case JSON name, and a New<Name> constructor (a separate
// symbol) that takes the id and the required fields. Optional scalars and references are pointers;
// optional fields are omitted from JSON when empty. The time package is imported when a field uses
// it. Callers remove both symbols first.
//
// An entity with constraints also gets a Validate method, which returns a *<Name>ValidationError
// (a third symbol) for the first constraint, in configuration order, that does not hold.
//
// A value object has no ID. Its New<Name> takes the required fields, then the optional ones as
// pointers, returns the value and an error, and validates the value when it has constraints. An
// Equal method compares two values field by field.
//
// Every entity also gets a <Name>FromRecord function, which decodes a record of strings (such as a
// table row) into the entity with the rules of validator.CheckRecord and returns a
// *<Name>RecordError (a type with an Error method) listing the fields that are missing or don't
// parse. Both are separate symbols.
func (e *Editor) GenerateEntity(entity ir.Entity) error {
	src, imports, err := renderEntity(entity)
	if err != nil {
		return err
	}
	return e.appendSource(src, imports)
}

func renderEntity(entity ir.Entity) (string, map[string]bool, error) {
	imports := map[string]bool{}
	recv := "e"
	kind := "an entity"
	if entity.ValueObject {
		recv, kind = "v", "a value object"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "// %s is %s of the %s domain.\ntype %s struct {\n", entity.Name, kind, entity.Domain, entity.Name)
	if !entity.ValueObject {
		b.WriteString("\tID string `json:\"id\"`\n")
	}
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

	// Methods directly follow their type, so the type's symbol spans them and nothing else.
	errName := ir.ValidationErrorName(entity.Name)
	if len(entity.Constraints) > 0 {
		r := &goRenderer{recv: recv, imports: imports}
		fmt.Fprintf(&b, "\n// Validate returns a *%s for the first constraint that does not hold.\nfunc (%s %s) Validate() error {\n",
			errName, recv, entity.Name)
		for _, c := range entity.Constraints {
			cond, prec := r.expr(c.Expr)
			if prec < goPrecUnary {
				cond = "(" + cond + ")"
			}
			fmt.Fprintf(&b, "\t// %s: %s\n\tif !%s {\n\t\treturn &%s{Constraint: %s, Message: %s}\n\t}\n",
				c.Name, strings.Join(strings.Fields(c.CEL), " "), cond, errName,
				strconv.Quote(c.Name), strconv.Quote(c.ErrorMessage(entity.Name)))
		}
		b.WriteString("\treturn nil\n}\n")
		if r.err != nil {
			return "", nil, r.err
		}
	}
	if entity.ValueObject {
		imports["reflect"] = true
		fmt.Fprintf(&b, "\n// Equal reports whether two %s values hold the same fields.\nfunc (v %s) Equal(other %s) bool {\n\treturn reflect.DeepEqual(v, other)\n}\n",
			entity.Name, entity.Name, entity.Name)
		renderValueObjectConstructor(&b, entity)
	} else {
		renderEntityConstructor(&b, entity)
	}
	renderFromRecord(&b, entity, imports)

	if len(entity.Constraints) > 0 {
		fmt.Fprintf(&b, "\n// %s reports a constraint of %s that does not hold.\ntype %s struct {\n\tConstraint string\n\tMessage    string\n}\n",
			errName, entity.Name, errName)
		fmt.Fprintf(&b, "\n// Error returns the message of the constraint.\nfunc (e *%s) Error() string {\n\treturn e.Message\n}\n", errName)
	}
	renderRecordError(&b, entity.Name)
	return b.String(), imports, nil
}

func renderEntityConstructor(b *strings.Builder, entity ir.Entity) {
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
	fmt.Fprintf(b, "\n// New%s builds the %s entity from its id and required fields.\nfunc New%s(%s) *%s {\n\treturn &%s{\n%s\t}\n}\n",
		entity.Name, entity.Name, entity.Name, strings.Join(params, ", "), entity.Name, entity.Name, strings.Join(elts, ""))
}

func renderValueObjectConstructor(b *strings.Builder, entity ir.Entity) {
	var params, optional, elts []string
	for _, f := range entity.Fields {
		p := ir.ParamName(f.Name)
		typ := goFieldType(f.Type)
		if f.Optional {
			if !f.Type.Collection() {
				typ = "*" + typ
			}
			optional = append(optional, p+" "+typ)
		} else {
			params = append(params, p+" "+typ)
		}
		elts = append(elts, fmt.Sprintf("\t\t%s: %s,\n", ir.GoName(f.Name), p))
	}
	params = append(params, optional...)
	lit := entity.Name + "{}"
	if len(elts) > 0 {
		lit = entity.Name + "{\n" + strings.Join(elts, "") + "\t}"
	}
	fmt.Fprintf(b, "\n// New%s builds a %s value from its required fields, then its optional ones.\nfunc New%s(%s) (%s, error) {\n\tvo := %s\n",
		entity.Name, entity.Name, entity.Name, strings.Join(params, ", "), entity.Name, lit)
	if len(entity.Constraints) > 0 {
		fmt.Fprintf(b, "\tif err := vo.Validate(); err != nil {\n\t\treturn %s{}, err\n\t}\n", entity.Name)
	}
	b.WriteString("\treturn vo, nil\n}\n")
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
