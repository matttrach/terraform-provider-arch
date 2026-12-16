// Copyright matttrach 2026

package validator

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// maxSafeInt is the largest integer a JavaScript number holds exactly (Number.MAX_SAFE_INTEGER).
// Record decoders reject ints beyond it, so TypeScript and Go accept the same records.
const maxSafeInt = 1<<53 - 1

// timePattern is the RFC 3339 form record decoders accept for a time: a date, an uppercase T,
// a time with optional fractional seconds, and Z or a numeric offset.
var timePattern = regexp.MustCompile(`^(\d{4})-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])T([01]\d|2[0-3]):[0-5]\d:[0-5]\d(\.\d{1,9})?(Z|[+-]([01]\d|2[0-3]):[0-5]\d)$`)

// CheckRecord decodes a record of strings into the entity as the entity's generated fromRecord
// (TypeScript) and <Name>FromRecord (Go) do, and returns the error they would return, or nil.
//
// A required field whose key is unset or empty is missing; an optional one is left out. The id
// (read from idKey; an entity's only, idKey is "" for a value object) and string fields are
// taken as is; ints are decimal integers within ±(2^53-1); doubles are finite decimal numbers;
// bools are "true" or "false"; times are RFC 3339 (see timePattern) and must exist; lists, maps
// and references are JSON whose items match their types, a reference being any JSON object.
// Every missing and invalid key is reported, in field order, as "missing a, b; invalid c". A
// record that decodes is then checked against the entity's constraints, in order, and the
// message of the first that does not hold is returned.
func CheckRecord(entity ir.Entity, idKey string, record map[string]string) error {
	var missing, invalid []string
	values := map[string]any{}
	if !entity.ValueObject {
		if raw := record[idKey]; raw == "" {
			missing = append(missing, idKey)
		} else {
			values["id"] = raw
		}
	}
	for _, f := range entity.Fields {
		raw := record[f.Name]
		if raw == "" {
			if !f.Optional {
				missing = append(missing, f.Name)
			}
			continue
		}
		v, ok := decodeRecordValue(f.Type, raw)
		if !ok {
			invalid = append(invalid, f.Name)
			continue
		}
		values[f.Name] = v
	}
	if len(missing) > 0 || len(invalid) > 0 {
		return errors.New(RecordMessage(missing, invalid))
	}
	if len(entity.Constraints) == 0 {
		return nil
	}
	env, err := NewConstraintEnv(entity)
	if err != nil {
		return err
	}
	inputs := map[string]any{}
	for name := range ir.ConstraintInputs(entity) {
		inputs[name] = values[name]
	}
	for _, c := range entity.Constraints {
		ok, err := env.Eval(c.CEL, inputs)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New(c.ErrorMessage(entity.Name))
		}
	}
	return nil
}

// RecordMessage is the message of a record decoder's error: "missing a, b; invalid c", leaving
// out an empty part.
func RecordMessage(missing, invalid []string) string {
	var parts []string
	if len(missing) > 0 {
		parts = append(parts, "missing "+strings.Join(missing, ", "))
	}
	if len(invalid) > 0 {
		parts = append(parts, "invalid "+strings.Join(invalid, ", "))
	}
	return strings.Join(parts, "; ")
}

// decodeRecordValue parses a record's non-empty string as a field of type t. Scalars decode
// into a string, int64, float64 or bool, and times into a time.Time; lists, maps and references
// decode into their parsed JSON.
func decodeRecordValue(t ir.FieldType, raw string) (any, bool) {
	switch t.Kind {
	case ir.KindInt:
		return recordInt(raw)
	case ir.KindDouble:
		return recordDouble(raw)
	case ir.KindBool:
		switch raw {
		case "true":
			return true, true
		case "false":
			return false, true
		}
		return nil, false
	case ir.KindTime:
		return recordTime(raw)
	case ir.KindList, ir.KindMap, ir.KindRef:
		var v any
		if err := json.Unmarshal([]byte(raw), &v); err != nil || !jsonMatches(t, v) {
			return nil, false
		}
		return v, true
	default:
		return raw, true
	}
}

// recordInt parses a decimal integer within ±(2^53-1).
func recordInt(raw string) (int64, bool) {
	n, err := strconv.ParseInt(raw, 10, 64)
	return n, err == nil && n >= -maxSafeInt && n <= maxSafeInt
}

// recordDouble parses a finite decimal number: digits, a point, an exponent and signs only, so
// not Inf, NaN, hexadecimal or digit separators.
func recordDouble(raw string) (float64, bool) {
	if strings.Trim(raw, "0123456789.eE+-") != "" {
		return 0, false
	}
	n, err := strconv.ParseFloat(raw, 64)
	return n, err == nil
}

// recordTime parses an RFC 3339 time that exists.
func recordTime(raw string) (time.Time, bool) {
	if !timePattern.MatchString(raw) {
		return time.Time{}, false
	}
	tm, err := time.Parse(time.RFC3339, raw)
	return tm, err == nil
}

// jsonMatches reports whether a parsed JSON value is a value of type t: a string, a safe integer,
// a number, a bool, an RFC 3339 string, an array or an object of matching items, or, for a
// reference, any object. null matches nothing.
func jsonMatches(t ir.FieldType, v any) bool {
	switch t.Kind {
	case ir.KindString:
		_, ok := v.(string)
		return ok
	case ir.KindInt:
		n, ok := v.(float64)
		return ok && n == math.Trunc(n) && math.Abs(n) <= maxSafeInt
	case ir.KindDouble:
		_, ok := v.(float64)
		return ok
	case ir.KindBool:
		_, ok := v.(bool)
		return ok
	case ir.KindTime:
		s, ok := v.(string)
		if !ok {
			return false
		}
		_, ok = recordTime(s)
		return ok
	case ir.KindList:
		items, ok := v.([]any)
		if !ok {
			return false
		}
		for _, item := range items {
			if !jsonMatches(*t.Elem, item) {
				return false
			}
		}
		return true
	case ir.KindMap:
		items, ok := v.(map[string]any)
		if !ok {
			return false
		}
		for _, item := range items {
			if !jsonMatches(*t.Elem, item) {
				return false
			}
		}
		return true
	default: // ir.KindRef
		_, ok := v.(map[string]any)
		return ok
	}
}
