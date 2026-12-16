// Copyright matttrach 2026

package ts_ast

import (
	"fmt"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// tsTimePattern is the RFC 3339 form fromRecord accepts for a time, as validator.CheckRecord.
const tsTimePattern = `/^(\d{4})-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])T([01]\d|2[0-3]):[0-5]\d:[0-5]\d(\.\d{1,9})?(Z|[+-]([01]\d|2[0-3]):[0-5]\d)$/`

// renderRecordError renders the exported <Name>RecordError class fromRecord throws.
func renderRecordError(b *strings.Builder, name string) {
	errName := ir.RecordErrorName(name)
	fmt.Fprintf(b, `/**
 * %s reports the fields of a record that is not a valid %s: the required ones that are
 * missing or empty, and the ones whose value doesn't parse. Its message is "missing a, b; invalid c".
 */
export class %s extends Error {
    readonly missing: string[];
    readonly invalid: string[];

    constructor(missing: string[], invalid: string[]) {
        super(
            [
                ...(missing.length > 0 ? ["missing " + missing.join(", ")] : []),
                ...(invalid.length > 0 ? ["invalid " + invalid.join(", ")] : []),
            ].join("; "),
        );
        this.name = %q;
        this.missing = missing;
        this.invalid = invalid;
    }
}

`, errName, name, errName, errName)
}

// recordUses reports which parsers fromRecord needs for the entity's fields.
type recordUses struct {
	int, double, bool, time, isTime, json bool
}

func entityRecordUses(entity ir.Entity) recordUses {
	var u recordUses
	for _, f := range entity.Fields {
		switch f.Type.Kind {
		case ir.KindInt:
			u.int = true
		case ir.KindDouble:
			u.double = true
		case ir.KindBool:
			u.bool = true
		case ir.KindTime:
			u.time, u.isTime = true, true
		case ir.KindList, ir.KindMap, ir.KindRef:
			u.json = true
			if f.Type.Uses(ir.KindTime) {
				u.isTime = true
			}
		}
	}
	return u
}

// renderFromRecord renders the static fromRecord method, which decodes a record of strings into
// the entity with the same rules as validator.CheckRecord, then builds it with fromJSON.
func renderFromRecord(b *strings.Builder, entity ir.Entity) {
	name := entity.Name
	vo := entity.ValueObject
	errName := ir.RecordErrorName(name)
	constrained := len(entity.Constraints) > 0
	then := ""
	if constrained {
		then = fmt.Sprintf(", then a %s for the first constraint that does not hold", ir.ValidationErrorName(name))
	}
	reads := !vo || len(entity.Fields) > 0
	idDoc, params := "", "record: Readonly<Record<string, string | undefined>>"
	if !reads {
		// An empty value object reads nothing.
		params = "_" + params
	}
	if !vo {
		idDoc = " The id is read from idKey."
		params += `, idKey = "id"`
	}
	fmt.Fprintf(b, `
    /**
     * fromRecord decodes a record of strings, such as a table row, into the %s.%s
     * Ints are decimal integers within ±(2^53-1), doubles finite decimal numbers, bools "true" or
     * "false", times RFC 3339, and lists, maps and references JSON. It throws a %s
     * naming every required field that is missing or empty and every value that doesn't parse%s.
     */
    static fromRecord(%s): %s {
        const missing: string[] = [];
        const invalid: string[] = [];
`, name, idDoc, errName, then, params, name)
	if reads {
		b.WriteString(`        const read = (key: string, required: boolean, parse: (raw: string) => unknown): unknown => {
            const raw: unknown = record[key];
            if (raw === undefined || raw === null || raw === "") {
                if (required) {
                    missing.push(key);
                }
                return undefined;
            }
            const value = typeof raw === "string" ? parse(raw) : undefined;
            if (value === undefined) {
                invalid.push(key);
            }
            return value;
        };
`)
	}
	u := entityRecordUses(entity)
	if u.int {
		b.WriteString(`        const asInt = (raw: string): unknown =>
            /^[+-]?\d+$/.test(raw) && Number.isSafeInteger(Number(raw)) ? Number(raw) : undefined;
`)
	}
	if u.double {
		b.WriteString(`        const asDouble = (raw: string): unknown =>
            /^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$/.test(raw) && Number.isFinite(Number(raw)) ? Number(raw) : undefined;
`)
	}
	if u.bool {
		b.WriteString(`        const asBool = (raw: string): unknown => (raw === "true" ? true : raw === "false" ? false : undefined);
`)
	}
	if u.isTime {
		fmt.Fprintf(b, `        const isTime = (raw: string): boolean => {
            const m = %s.exec(raw);
            if (m === null) {
                return false;
            }
            const year = Number(m[1]);
            const leap = year %% 4 === 0 && (year %% 100 !== 0 || year %% 400 === 0);
            const days = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][Number(m[2]) - 1] ?? 0;
            return Number(m[3]) <= days && !Number.isNaN(Date.parse(raw));
        };
`, tsTimePattern)
	}
	if u.time {
		b.WriteString(`        const asTime = (raw: string): unknown => (isTime(raw) ? raw : undefined);
`)
	}
	if u.json {
		b.WriteString(`        const asJSON = (raw: string, matches: (value: unknown) => boolean): unknown => {
            try {
                const value: unknown = JSON.parse(raw);
                return matches(value) ? value : undefined;
            } catch {
                return undefined;
            }
        };
`)
	}
	b.WriteString("        const json: Record<string, unknown> = {\n")
	if !vo {
		b.WriteString("            id: read(idKey, true, (raw) => raw),\n")
	}
	for _, f := range entity.Fields {
		fmt.Fprintf(b, "            %s: read(%s, %t, %s),\n", f.Name, tsString(f.Name), !f.Optional, recordParser(f.Type))
	}
	fmt.Fprintf(b, `        };
        if (missing.length > 0 || invalid.length > 0) {
            throw new %s(missing, invalid);
        }
`, errName)
	if constrained && !vo {
		fmt.Fprintf(b, "        const entity = %s.fromJSON(json);\n        entity.validate();\n        return entity;\n    }\n", name)
	} else {
		fmt.Fprintf(b, "        return %s.fromJSON(json);\n    }\n", name)
	}
}

// recordParser renders the parser fromRecord's read calls for a field of type t.
func recordParser(t ir.FieldType) string {
	switch t.Kind {
	case ir.KindInt:
		return "asInt"
	case ir.KindDouble:
		return "asDouble"
	case ir.KindBool:
		return "asBool"
	case ir.KindTime:
		return "asTime"
	case ir.KindList, ir.KindMap, ir.KindRef:
		return fmt.Sprintf("(raw) => asJSON(raw, (v) => %s)", jsonMatches("v", t, 0))
	default:
		return "(raw) => raw"
	}
}

// jsonMatches renders the condition that value, a parsed JSON value, is a value of type t, as
// validator.CheckRecord checks it. depth numbers the callback parameters of nested collections.
func jsonMatches(value string, t ir.FieldType, depth int) string {
	switch t.Kind {
	case ir.KindInt:
		return fmt.Sprintf("Number.isSafeInteger(%s)", value)
	case ir.KindDouble:
		return fmt.Sprintf("Number.isFinite(%s)", value)
	case ir.KindBool:
		return fmt.Sprintf("typeof %s === \"boolean\"", value)
	case ir.KindTime:
		return fmt.Sprintf("typeof %s === \"string\" && isTime(%s)", value, value)
	case ir.KindList:
		v := fmt.Sprintf("v%d", depth)
		return fmt.Sprintf("Array.isArray(%s) && %s.every((%s) => %s)", value, value, v, jsonMatches(v, *t.Elem, depth+1))
	case ir.KindMap:
		v := fmt.Sprintf("v%d", depth)
		return fmt.Sprintf("typeof %s === \"object\" && %s !== null && !Array.isArray(%s) && Object.values(%s).every((%s) => %s)",
			value, value, value, value, v, jsonMatches(v, *t.Elem, depth+1))
	case ir.KindRef:
		return fmt.Sprintf("typeof %s === \"object\" && %s !== null && !Array.isArray(%s)", value, value, value)
	default:
		return fmt.Sprintf("typeof %s === \"string\"", value)
	}
}
