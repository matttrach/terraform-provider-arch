// Copyright matttrach 2026

package go_ast

import (
	"fmt"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// goTimePattern is the RFC 3339 form <Name>FromRecord accepts for a time, as validator.CheckRecord.
const goTimePattern = "`^(\\d{4})-(0[1-9]|1[0-2])-(0[1-9]|[12]\\d|3[01])T([01]\\d|2[0-3]):[0-5]\\d:[0-5]\\d(\\.\\d{1,9})?(Z|[+-]([01]\\d|2[0-3]):[0-5]\\d)$`"

// renderRecordError renders the <Name>RecordError type <Name>FromRecord returns, and its Error
// method.
func renderRecordError(b *strings.Builder, name string) {
	errName := ir.RecordErrorName(name)
	fmt.Fprintf(b, `
// %s reports the fields of a record that is not a valid %s: the required ones that are
// missing or empty, and the ones whose value doesn't parse.
type %s struct {
	Missing []string
	Invalid []string
}

// Error returns "missing a, b; invalid c", leaving out an empty part.
func (e *%s) Error() string {
	var parts []string
	if len(e.Missing) > 0 {
		parts = append(parts, "missing "+strings.Join(e.Missing, ", "))
	}
	if len(e.Invalid) > 0 {
		parts = append(parts, "invalid "+strings.Join(e.Invalid, ", "))
	}
	return strings.Join(parts, "; ")
}
`, errName, name, errName, errName)
}

// renderFromRecord renders <Name>FromRecord, which decodes a record of strings into the entity
// with the same rules as validator.CheckRecord. The parsers it needs are local closures, so
// entities of one package don't share or clash on helpers.
func renderFromRecord(b *strings.Builder, entity ir.Entity, imports map[string]bool) {
	imports["strings"] = true
	name := entity.Name
	vo := entity.ValueObject
	fn := ir.FromRecordName(name)
	errName := ir.RecordErrorName(name)
	recv, params, result, fail := "e", "record map[string]string, idKey string", "*"+name, "nil"
	idDoc := " It reads the id from idKey."
	if vo {
		recv, params, result, fail, idDoc = "vo", "record map[string]string", name, name+"{}", ""
		if len(entity.Fields) == 0 {
			params = "_ map[string]string" // an empty value object reads nothing
		}
	}
	then := ""
	if len(entity.Constraints) > 0 {
		then = fmt.Sprintf(", then the *%s of the first constraint that does not hold", ir.ValidationErrorName(name))
	}
	fmt.Fprintf(b, `
// %s decodes a record of strings, such as a table row, into the %s.%s
// Ints are decimal integers within ±(2^53-1), doubles finite decimal numbers, bools "true" or
// "false", times RFC 3339, and lists, maps and references JSON. It returns a *%s naming
// every required field that is missing or empty and every value that doesn't parse%s.
func %s(%s) (%s, error) {
	var missing, invalid []string
`, fn, name, idDoc, errName, then, fn, params, result)
	if !vo || len(entity.Fields) > 0 {
		b.WriteString(`	read := func(key string, required bool) (string, bool) {
		raw := record[key]
		if raw == "" && required {
			missing = append(missing, key)
		}
		return raw, raw != ""
	}
`)
	}
	var usesInt, usesDouble, usesBool, usesTime, usesJSON bool
	for _, f := range entity.Fields {
		switch f.Type.Kind {
		case ir.KindInt:
			usesInt = true
		case ir.KindDouble:
			usesDouble = true
		case ir.KindBool:
			usesBool = true
		case ir.KindTime:
			usesTime = true
		case ir.KindList, ir.KindMap, ir.KindRef:
			usesJSON = true
			usesTime = usesTime || f.Type.Uses(ir.KindTime)
		}
	}
	if usesInt {
		imports["strconv"] = true
		b.WriteString(`	asInt := func(raw string) (int64, bool) {
		n, err := strconv.ParseInt(raw, 10, 64)
		return n, err == nil && n >= -(1<<53-1) && n <= 1<<53-1
	}
`)
	}
	if usesDouble {
		imports["strconv"] = true
		b.WriteString(`	asDouble := func(raw string) (float64, bool) {
		if strings.Trim(raw, "0123456789.eE+-") != "" {
			return 0, false
		}
		n, err := strconv.ParseFloat(raw, 64)
		return n, err == nil
	}
`)
	}
	if usesBool {
		b.WriteString(`	asBool := func(raw string) (bool, bool) {
		return raw == "true", raw == "true" || raw == "false"
	}
`)
	}
	if usesTime {
		imports["regexp"] = true
		imports["time"] = true
		fmt.Fprintf(b, `	timePattern := regexp.MustCompile(%s)
	asTime := func(raw string) (time.Time, bool) {
		if !timePattern.MatchString(raw) {
			return time.Time{}, false
		}
		t, err := time.Parse(time.RFC3339, raw)
		return t, err == nil
	}
`, goTimePattern)
	}
	if usesJSON {
		imports["encoding/json"] = true
		b.WriteString(`	asJSON := func(raw string) any {
		var v any
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			return nil
		}
		return v
	}
`)
	}
	fmt.Fprintf(b, "\t%s := %s{}\n", recv, strings.TrimPrefix(result, "*"))
	if !vo {
		fmt.Fprintf(b, "\tif raw, ok := read(idKey, true); ok {\n\t\t%s.ID = raw\n\t}\n", recv)
	}
	for _, f := range entity.Fields {
		target := recv + "." + ir.GoName(f.Name)
		ptr := f.Optional && !f.Type.Collection()
		fmt.Fprintf(b, "\tif raw, ok := read(%q, %t); ok {\n", f.Name, !f.Optional)
		if f.Type.Kind == ir.KindString {
			if ptr {
				fmt.Fprintf(b, "\t\t%s = &raw\n\t}\n", target)
			} else {
				fmt.Fprintf(b, "\t\t%s = raw\n\t}\n", target)
			}
			continue
		}
		value := "value"
		if ptr {
			value = "&value"
		}
		fmt.Fprintf(b, "\t\tif value, ok := %s; ok {\n\t\t\t%s = %s\n\t\t} else {\n\t\t\tinvalid = append(invalid, %q)\n\t\t}\n\t}\n",
			recordParser(f.Type, imports), target, value, f.Name)
	}
	fmt.Fprintf(b, "\tif len(missing) > 0 || len(invalid) > 0 {\n\t\treturn %s, &%s{Missing: missing, Invalid: invalid}\n\t}\n", fail, errName)
	if len(entity.Constraints) > 0 {
		fmt.Fprintf(b, "\tif err := %s.Validate(); err != nil {\n\t\treturn %s, err\n\t}\n", recv, fail)
	}
	if vo {
		fmt.Fprintf(b, "\treturn %s, nil\n}\n", recv)
	} else {
		fmt.Fprintf(b, "\treturn &%s, nil\n}\n", recv)
	}
}

// recordParser renders the call that parses raw, a record's string, as a field of type t,
// returning the value and whether it parsed.
func recordParser(t ir.FieldType, imports map[string]bool) string {
	switch t.Kind {
	case ir.KindInt:
		return "asInt(raw)"
	case ir.KindDouble:
		return "asDouble(raw)"
	case ir.KindBool:
		return "asBool(raw)"
	case ir.KindTime:
		return "asTime(raw)"
	default: // ir.KindList, ir.KindMap, ir.KindRef
		return jsonConverter(t, 0, imports) + "(asJSON(raw))"
	}
}

// jsonConverter renders a function literal that converts a parsed JSON value into a value of
// type t, reporting whether it is one, as validator.CheckRecord checks it. depth numbers the
// parameters of nested converters.
func jsonConverter(t ir.FieldType, depth int, imports map[string]bool) string {
	v := fmt.Sprintf("v%d", depth)
	typ := goFieldType(t)
	switch t.Kind {
	case ir.KindString:
		return fmt.Sprintf("func(%s any) (string, bool) {\ns, ok := %s.(string)\nreturn s, ok\n}", v, v)
	case ir.KindInt:
		imports["math"] = true
		return fmt.Sprintf("func(%s any) (int64, bool) {\nn, ok := %s.(float64)\nif !ok || n != math.Trunc(n) || math.Abs(n) > 1<<53-1 {\nreturn 0, false\n}\nreturn int64(n), true\n}", v, v)
	case ir.KindDouble:
		return fmt.Sprintf("func(%s any) (float64, bool) {\nn, ok := %s.(float64)\nreturn n, ok\n}", v, v)
	case ir.KindBool:
		return fmt.Sprintf("func(%s any) (bool, bool) {\nb, ok := %s.(bool)\nreturn b, ok\n}", v, v)
	case ir.KindTime:
		return fmt.Sprintf("func(%s any) (time.Time, bool) {\ns, ok := %s.(string)\nif !ok {\nreturn time.Time{}, false\n}\nreturn asTime(s)\n}", v, v)
	case ir.KindList:
		return fmt.Sprintf("func(%s any) (%s, bool) {\nitems, ok := %s.([]any)\nif !ok {\nreturn nil, false\n}\nout := make(%s, 0, len(items))\nfor _, item := range items {\nx, ok := %s(item)\nif !ok {\nreturn nil, false\n}\nout = append(out, x)\n}\nreturn out, true\n}",
			v, typ, v, typ, jsonConverter(*t.Elem, depth+1, imports))
	case ir.KindMap:
		return fmt.Sprintf("func(%s any) (%s, bool) {\nitems, ok := %s.(map[string]any)\nif !ok {\nreturn nil, false\n}\nout := make(%s, len(items))\nfor k, item := range items {\nx, ok := %s(item)\nif !ok {\nreturn nil, false\n}\nout[k] = x\n}\nreturn out, true\n}",
			v, typ, v, typ, jsonConverter(*t.Elem, depth+1, imports))
	default: // ir.KindRef: decoded by encoding/json, so its contents follow the struct's tags
		return fmt.Sprintf("func(%s any) (%s, bool) {\nvar r %s\nm, ok := %s.(map[string]any)\nif !ok {\nreturn r, false\n}\ndata, err := json.Marshal(m)\nif err != nil {\nreturn r, false\n}\nreturn r, json.Unmarshal(data, &r) == nil\n}",
			v, typ, typ, v)
	}
}
