// Copyright matttrach 2026

package ir

import (
	"fmt"
	"regexp"
	"strings"
)

// FieldKind is the kind of an entity field's type.
type FieldKind string

const (
	KindString FieldKind = "string"
	KindInt    FieldKind = "int"
	KindDouble FieldKind = "double"
	KindBool   FieldKind = "bool"
	KindTime   FieldKind = "time"
	KindList   FieldKind = "list" // Elem holds the element type
	KindMap    FieldKind = "map"  // Elem holds the value type; keys are strings
	KindRef    FieldKind = "ref"  // Ref names another entity in the same domain
)

// FieldType is the parsed type of an entity field.
type FieldType struct {
	Kind FieldKind
	Elem *FieldType // for KindList and KindMap
	Ref  string     // for KindRef
}

// Field is one field of an entity, besides its id.
type Field struct {
	Name     string // snake_case, as configured
	Type     FieldType
	Optional bool
}

var refName = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)

var scalarKinds = map[string]FieldKind{
	"string": KindString,
	"int":    KindInt,
	"double": KindDouble,
	"bool":   KindBool,
	"time":   KindTime,
}

// ParseFieldType parses a field type expression: string, int, double, bool, time, list(T), map(T)
// (string keys), or the name of another entity in the same domain, such as Photo. Spaces around
// names and parentheses are ignored.
func ParseFieldType(s string) (FieldType, error) {
	t := strings.TrimSpace(s)
	if kind, ok := scalarKinds[t]; ok {
		return FieldType{Kind: kind}, nil
	}
	for _, kind := range []FieldKind{KindList, KindMap} {
		prefix := string(kind)
		rest, ok := strings.CutPrefix(t, prefix)
		if !ok {
			continue
		}
		rest = strings.TrimSpace(rest)
		if !strings.HasPrefix(rest, "(") || !strings.HasSuffix(rest, ")") {
			return FieldType{}, fmt.Errorf("%q: expected %s(<type>)", s, prefix)
		}
		elem, err := ParseFieldType(rest[1 : len(rest)-1])
		if err != nil {
			return FieldType{}, err
		}
		return FieldType{Kind: kind, Elem: &elem}, nil
	}
	if refName.MatchString(t) {
		return FieldType{Kind: KindRef, Ref: t}, nil
	}
	return FieldType{}, fmt.Errorf("%q is not a field type: use string, int, double, bool, time, list(<type>), map(<type>) or an entity name such as Photo", s)
}

// String renders the type in the syntax ParseFieldType accepts, without spaces.
func (t FieldType) String() string {
	switch t.Kind {
	case KindList, KindMap:
		return string(t.Kind) + "(" + t.Elem.String() + ")"
	case KindRef:
		return t.Ref
	default:
		return string(t.Kind)
	}
}

// Collection reports whether the type is a list or a map.
func (t FieldType) Collection() bool {
	return t.Kind == KindList || t.Kind == KindMap
}

// Refs returns the entities the type refers to, outermost first.
func (t FieldType) Refs() []string {
	switch t.Kind {
	case KindRef:
		return []string{t.Ref}
	case KindList, KindMap:
		return t.Elem.Refs()
	}
	return nil
}

// Uses reports whether kind appears anywhere in the type.
func (t FieldType) Uses(kind FieldKind) bool {
	if t.Kind == kind {
		return true
	}
	if t.Elem != nil {
		return t.Elem.Uses(kind)
	}
	return false
}

// ValidateFields checks the fields of the entity named entity: each name is snake_case, is not
// id (every entity has one), and is unique, also once turned into a Go or TypeScript identifier.
// A required field may not hold the entity itself directly, since no value of it could be built.
func ValidateFields(entity string, fields []Field) error {
	seen := make(map[string]string, len(fields)*3)
	for _, f := range fields {
		if !IsSnakeCase(f.Name) {
			return fmt.Errorf("field %q must be lower snake_case, starting with a letter", f.Name)
		}
		if f.Name == "id" {
			return fmt.Errorf("field %q is reserved: every entity has an id", f.Name)
		}
		if reservedMembers[GoName(f.Name)] || reservedMembers[TSName(f.Name)] {
			return fmt.Errorf("field %q is reserved: it would clash with a generated method", f.Name)
		}
		for _, key := range []string{"name:" + f.Name, "go:" + GoName(f.Name), "ts:" + TSName(f.Name)} {
			if other, ok := seen[key]; ok {
				return fmt.Errorf("fields %q and %q clash", other, f.Name)
			}
			seen[key] = f.Name
		}
		if !f.Optional && f.Type.Kind == KindRef && f.Type.Ref == entity {
			return fmt.Errorf("field %q: a required field cannot hold %s itself; make it optional or a list", f.Name, entity)
		}
	}
	return nil
}

// reservedMembers are the Go and TypeScript names of the methods generated on entities, which
// fields can't take.
var reservedMembers = map[string]bool{
	"Validate": true, "Equal": true, "validate": true, "equals": true, "constructor": true,
}

// reservedParams are words that cannot name a parameter in Go or TypeScript (strict mode).
var reservedParams = map[string]bool{
	// Go keywords.
	"break": true, "case": true, "chan": true, "const": true, "continue": true, "default": true,
	"defer": true, "else": true, "fallthrough": true, "for": true, "func": true, "go": true,
	"goto": true, "if": true, "import": true, "interface": true, "map": true, "package": true,
	"range": true, "return": true, "select": true, "struct": true, "switch": true, "type": true,
	"var": true,
	// TypeScript reserved and strict mode words.
	"await": true, "catch": true, "class": true, "debugger": true, "delete": true, "do": true,
	"enum": true, "export": true, "extends": true, "false": true, "finally": true,
	"function": true, "implements": true, "in": true, "instanceof": true, "let": true,
	"new": true, "null": true, "private": true, "protected": true, "public": true,
	"static": true, "super": true, "this": true, "throw": true, "true": true, "try": true,
	"typeof": true, "void": true, "while": true, "with": true, "yield": true,
	// Names generated code already uses.
	"id": true, "json": true, "vo": true,
}

// ParamName turns a snake_case field name into a lower camelCase parameter name that is valid in
// both Go and TypeScript: created_at becomes createdAt, and a reserved word such as type gets a
// trailing underscore.
func ParamName(snake string) string {
	name := TSName(snake)
	if reservedParams[name] {
		return name + "_"
	}
	return name
}
