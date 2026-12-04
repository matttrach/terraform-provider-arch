// Copyright matttrach 2026

package ir

import (
	"strings"
	"testing"
)

func TestParseFieldType(t *testing.T) {
	cases := []struct {
		in   string
		kind FieldKind
		str  string
	}{
		{"string", KindString, "string"},
		{"int", KindInt, "int"},
		{"double", KindDouble, "double"},
		{"bool", KindBool, "bool"},
		{"time", KindTime, "time"},
		{"Photo", KindRef, "Photo"},
		{" list( Photo ) ", KindList, "list(Photo)"},
		{"map(int)", KindMap, "map(int)"},
		{"list(map(time))", KindList, "list(map(time))"},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			got, err := ParseFieldType(c.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.String() != c.str {
				t.Errorf("String() = %q, want %q", got.String(), c.str)
			}
			if got.Kind != c.kind {
				t.Errorf("Kind = %q, want %q", got.Kind, c.kind)
			}
		})
	}
}

func TestParseFieldTypeErrors(t *testing.T) {
	for _, in := range []string{"", "float", "list", "list()", "list(string", "list(string))", "map(string,int)", "photo", "Photo_x", "list(float)", "set(string)", "string int"} {
		t.Run(in, func(t *testing.T) {
			if _, err := ParseFieldType(in); err == nil {
				t.Errorf("expected an error for %q", in)
			}
		})
	}
}

func TestFieldTypeRefs(t *testing.T) {
	ft, err := ParseFieldType("map(list(Photo))")
	if err != nil {
		t.Fatal(err)
	}
	if got := ft.Refs(); len(got) != 1 || got[0] != "Photo" {
		t.Errorf("Refs() = %v, want [Photo]", got)
	}
	if !ft.Collection() {
		t.Error("expected a collection")
	}
	scalar := FieldType{Kind: KindString}
	if len(scalar.Refs()) != 0 || scalar.Collection() {
		t.Error("a scalar has no refs and is not a collection")
	}
	if !ft.Uses(KindRef) || ft.Uses(KindTime) {
		t.Error("Uses reports the kinds anywhere in the type")
	}
}

func field(name, typ string, optional bool) Field {
	ft, err := ParseFieldType(typ)
	if err != nil {
		panic(err)
	}
	return Field{Name: name, Type: ft, Optional: optional}
}

func TestValidateFields(t *testing.T) {
	ok := []Field{
		field("title", "string", false),
		field("parent", "Album", true),
		field("children", "list(Album)", false),
	}
	if err := ValidateFields("Album", ok); err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	cases := map[string]struct {
		fields []Field
		want   string
	}{
		"camel case":         {[]Field{field("createdAt", "time", false)}, "snake_case"},
		"id":                 {[]Field{field("id", "string", false)}, "reserved"},
		"duplicate":          {[]Field{field("title", "string", false), field("title", "int", true)}, "clash"},
		"required self":      {[]Field{field("parent", "Album", false)}, "itself"},
		"go name collision":  {[]Field{field("url_a", "string", false), field("url_a", "string", false)}, "clash"},
		"leading underscore": {[]Field{field("_x", "string", false)}, "snake_case"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := ValidateFields("Album", c.fields)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}

func TestParamName(t *testing.T) {
	for in, want := range map[string]string{"created_at": "createdAt", "type": "type_", "default": "default_", "title": "title", "json": "json_"} {
		if got := ParamName(in); got != want {
			t.Errorf("ParamName(%q) = %q, want %q", in, got, want)
		}
	}
}
