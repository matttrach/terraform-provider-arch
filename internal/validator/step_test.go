// Copyright matttrach 2026

package validator

import (
	"reflect"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

func TestStepEnvCompile(t *testing.T) {
	env, err := NewStepEnv(
		map[string]string{"photo_id": "uuid", "limit": "int"},
		map[string]ir.ValueType{"photo": "Photo", "count": ir.TypeInt, "photos": "list(Photo)"},
	)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		expr string
		want ir.Expr
		err  string
	}{
		{expr: "photo", want: ir.Expr{Op: ir.OpVar, Type: "Photo", Value: "photo"}},
		{expr: " photos ", want: ir.Expr{Op: ir.OpVar, Type: "list(Photo)", Value: "photos"}},
		{expr: "photo_id", want: ir.Expr{Op: ir.OpInput, Type: ir.TypeString, Value: "photo_id"}},
		{expr: "count + limit", want: ir.Expr{Op: ir.OpAdd, Type: ir.TypeInt, Args: []ir.Expr{
			{Op: ir.OpVar, Type: ir.TypeInt, Value: "count"},
			{Op: ir.OpInput, Type: ir.TypeInt, Value: "limit"},
		}}},
		{expr: "'p_' + photo_id", want: ir.Expr{Op: ir.OpAdd, Type: ir.TypeString, Args: []ir.Expr{
			{Op: ir.OpLiteral, Type: ir.TypeString, Value: "p_"},
			{Op: ir.OpInput, Type: ir.TypeString, Value: "photo_id"},
		}}},
		{expr: "size(photo)", err: "Photo, which can only be passed whole"},
		{expr: "unknown", err: "undeclared reference"},
		{expr: "", err: "empty"},
		{expr: "count / 2", err: "the / operator is not supported"},
		{expr: "{'photo_id': photo_id, 'source': 'upload'}", want: ir.Expr{Op: ir.OpMap, Type: ir.TypeStringMap, Args: []ir.Expr{
			{Op: ir.OpLiteral, Type: ir.TypeString, Value: "photo_id"},
			{Op: ir.OpInput, Type: ir.TypeString, Value: "photo_id"},
			{Op: ir.OpLiteral, Type: ir.TypeString, Value: "source"},
			{Op: ir.OpLiteral, Type: ir.TypeString, Value: "upload"},
		}}},
		{expr: "{}", want: ir.Expr{Op: ir.OpMap, Type: ir.TypeStringMap, Args: []ir.Expr{}}},
		{expr: "{'count': count}", err: `map value "count" must be a string, not int`},
		{expr: "{photo_id: 'x'}", err: "map keys must be string literals"},
		{expr: "{'a': 'x', 'a': 'y'}", err: `map key "a" is repeated`},
		{expr: "{'p': photo}", err: "Photo, which can only be passed whole"},
		{expr: "size({'a': 'x'}) > 0", err: "maps are not supported"},
	}
	for _, tc := range cases {
		t.Run(tc.expr, func(t *testing.T) {
			got, err := env.Compile(tc.expr)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("expected an error containing %q, got %v", tc.err, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestStepEnvCompileBool(t *testing.T) {
	env, err := NewStepEnv(map[string]string{"limit": "int"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.CompileBool("limit > 10"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if _, err := env.CompileBool("limit"); err == nil || !strings.Contains(err.Error(), "must return a bool, not int") {
		t.Errorf("expected a bool error, got %v", err)
	}
}

func TestOutputType(t *testing.T) {
	cases := map[string]string{"uuid": "string", "number": "double", "int": "int", "list(Photo)": "list(Photo)", "Photo": "Photo"}
	for in, want := range cases {
		got, err := OutputType(in)
		if err != nil || got.String() != want {
			t.Errorf("OutputType(%q) = %s, %v; want %s", in, got, err, want)
		}
	}
	if _, err := OutputType("bogus type"); err == nil {
		t.Error("expected an error for an invalid type")
	}
}
