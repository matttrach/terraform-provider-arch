// Copyright matttrach 2026

package validator_test

import (
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

func TestParseValue(t *testing.T) {
	for _, tc := range []struct {
		typ  ir.ValueType
		in   string
		want any
	}{
		{ir.TypeString, "", ""},
		{ir.TypeString, "heron", "heron"},
		{ir.TypeInt, "-1", int64(-1)},
		{ir.TypeDouble, "0.5", 0.5},
		{ir.TypeBool, "true", true},
		{ir.TypeBool, "false", false},
	} {
		got, err := validator.ParseValue(tc.typ, tc.in)
		if err != nil || got != tc.want {
			t.Errorf("ParseValue(%s, %q) = %#v, %v; want %#v", tc.typ, tc.in, got, err, tc.want)
		}
	}
	for _, tc := range []struct {
		typ ir.ValueType
		in  string
	}{
		{ir.TypeInt, ""},
		{ir.TypeInt, "1.5"},
		{ir.TypeDouble, "NaN"},
		{ir.TypeBool, "yes"},
	} {
		if got, err := validator.ParseValue(tc.typ, tc.in); err == nil {
			t.Errorf("ParseValue(%s, %q) = %#v; want an error", tc.typ, tc.in, got)
		}
	}
}
