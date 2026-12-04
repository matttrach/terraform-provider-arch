// Copyright matttrach 2026

package ir

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Method is one method of a port. In Go it takes a context.Context first and returns an error
// last; in TypeScript it returns a Promise.
type Method struct {
	Name    string     // an exported identifier, as configured, such as FindByID
	Params  []Param    // in order
	Returns *FieldType // nil when the method returns nothing besides its error
	// ReturnsOptional marks a result that may be absent, such as a lookup that finds nothing:
	// a pointer (or a nil collection) in Go, and T | undefined in TypeScript.
	ReturnsOptional bool
}

// Param is one parameter of a port method.
type Param struct {
	Name string // snake_case, as configured
	Type FieldType
}

// HasResult reports whether the method returns a value besides its error.
func (m Method) HasResult() bool {
	return m.Returns != nil
}

// MethodRefs returns the entities the methods' parameters and results refer to, sorted and unique.
func MethodRefs(methods []Method) []string {
	seen := map[string]bool{}
	var refs []string
	add := func(t FieldType) {
		for _, ref := range t.Refs() {
			if !seen[ref] {
				seen[ref] = true
				refs = append(refs, ref)
			}
		}
	}
	for _, m := range methods {
		for _, p := range m.Params {
			add(p.Type)
		}
		if m.Returns != nil {
			add(*m.Returns)
		}
	}
	slices.Sort(refs)
	return refs
}

// MethodsUse reports whether any parameter or result of the methods uses kind.
func MethodsUse(methods []Method, kind FieldKind) bool {
	for _, m := range methods {
		for _, p := range m.Params {
			if p.Type.Uses(kind) {
				return true
			}
		}
		if m.Returns != nil && m.Returns.Uses(kind) {
			return true
		}
	}
	return false
}

// FakeName names the in-memory test double generated for a port.
func FakeName(port string) string {
	return "Fake" + port
}

// UnimplementedName names the implementation of a port, generated beside it, whose methods all
// fail as not implemented. Adapters embed (Go) or extend (TypeScript) it, so they keep compiling
// when the port gains a method, and only override the methods they implement.
func UnimplementedName(port string) string {
	return "Unimplemented" + port
}

// TSMethodName turns an exported method name into a lower camelCase TypeScript method name. A
// leading initialism is lowered as a whole: Save becomes save, FindByID findByID, URLFor urlFor
// and ID id.
func TSMethodName(name string) string {
	runes := []rune(name)
	upper := 0
	for upper < len(runes) && unicode.IsUpper(runes[upper]) {
		upper++
	}
	switch {
	case upper == 0:
		return name
	case upper == len(runes):
		return strings.ToLower(name)
	case upper > 1 && unicode.IsLower(runes[upper]):
		// The last capital starts the next word: URLFor is URL + For.
		upper--
	}
	return strings.ToLower(string(runes[:upper])) + string(runes[upper:])
}

// methodReserved are parameter names the generated port code uses itself: the context parameter,
// the fake's receiver and its handler variable, and the packages it imports.
var methodReserved = map[string]bool{
	"ctx": true, "fake": true, "fn": true,
	// Packages the generated Go code uses, which a parameter would shadow.
	"context": true, "errors": true, "sync": true, "time": true,
	// Not allowed as parameter names in TypeScript strict mode.
	"arguments": true, "eval": true,
}

// MethodParamName turns a snake_case parameter name into a lower camelCase name valid in Go and
// TypeScript: photo_id becomes photoId, and a reserved word such as type gets a trailing underscore.
func MethodParamName(snake string) string {
	name := TSName(snake)
	if methodReserved[name] || (reservedParams[name] && name != "id" && name != "json" && name != "vo") {
		return name + "_"
	}
	return name
}

// ValidateMethods checks a port's methods: each name is an exported identifier, and names stay
// unique once turned into TypeScript names and into the members the fakes generate for them
// (<Name>Func and <Name>Calls in Go, <name>Func and calls in TypeScript). Parameter names are
// snake_case and unique, also once turned into Go and TypeScript identifiers.
func ValidateMethods(methods []Method) error {
	members := map[string]string{}
	claim := func(key, method string) error {
		if other, ok := members[key]; ok {
			if other == method {
				return fmt.Errorf("method %q is declared twice", method)
			}
			return fmt.Errorf("methods %q and %q clash in the generated code", other, method)
		}
		members[key] = method
		return nil
	}
	for _, m := range methods {
		if !refName.MatchString(m.Name) {
			return fmt.Errorf("method %q must be an exported identifier, such as FindByID", m.Name)
		}
		ts := TSMethodName(m.Name)
		if ts == "constructor" || ts == "calls" {
			return fmt.Errorf("method %q is reserved: it would clash with the generated code", m.Name)
		}
		for _, key := range []string{"go:" + m.Name, "go:" + m.Name + "Func", "go:" + m.Name + "Calls", "ts:" + ts, "ts:" + ts + "Func"} {
			if err := claim(key, m.Name); err != nil {
				return err
			}
		}
		if err := validateParams(m); err != nil {
			return err
		}
	}
	return nil
}

func validateParams(m Method) error {
	seen := map[string]string{}
	for _, p := range m.Params {
		if !IsSnakeCase(p.Name) {
			return fmt.Errorf("method %s: parameter %q must be lower snake_case, starting with a letter", m.Name, p.Name)
		}
		for _, key := range []string{"name:" + p.Name, "go:" + GoName(p.Name), "param:" + MethodParamName(p.Name)} {
			if other, ok := seen[key]; ok {
				return fmt.Errorf("method %s: parameters %q and %q clash", m.Name, other, p.Name)
			}
			seen[key] = p.Name
		}
	}
	return nil
}
