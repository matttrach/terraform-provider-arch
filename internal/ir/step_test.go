// Copyright matttrach 2026

package ir_test

import (
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

func TestStepVarName(t *testing.T) {
	for step, want := range map[string]string{
		"photo":    "photo",
		"photo_id": "photoId",
		"in":       "in_",
		"input":    "input_",
		"uc":       "uc_",
		"err":      "err_",
		"out":      "out_",
		"ctx":      "ctx_",
		"type":     "type_",
	} {
		if got := ir.StepVarName(step); got != want {
			t.Errorf("StepVarName(%q): expected %q, got %q", step, want, got)
		}
	}
}

func TestTypeOf(t *testing.T) {
	for s, want := range map[string]struct {
		typ    ir.ValueType
		scalar bool
	}{
		"string":      {ir.TypeString, true},
		"int":         {ir.TypeInt, true},
		"double":      {ir.TypeDouble, true},
		"bool":        {ir.TypeBool, true},
		"time":        {"time", false},
		"Photo":       {"Photo", false},
		"list(Photo)": {"list(Photo)", false},
	} {
		ft, err := ir.ParseFieldType(s)
		if err != nil {
			t.Fatal(err)
		}
		got := ir.TypeOf(ft)
		if got != want.typ || got.Scalar() != want.scalar {
			t.Errorf("TypeOf(%q): expected %q (scalar %v), got %q (scalar %v)", s, want.typ, want.scalar, got, got.Scalar())
		}
	}
}

func TestResultNames(t *testing.T) {
	if got := ir.OutputName("GetPhoto"); got != "GetPhotoOutput" {
		t.Errorf("unexpected output name %q", got)
	}
	if got := ir.ErrorName("GetPhoto"); got != "GetPhotoError" {
		t.Errorf("unexpected error name %q", got)
	}
}
