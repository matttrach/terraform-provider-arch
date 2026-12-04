// Copyright matttrach 2026

package validator_test

import (
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

func TestNewConstraintEnv(t *testing.T) {
	str := ir.FieldType{Kind: ir.KindString}
	entity := ir.Entity{Name: "Photo", Fields: []ir.Field{
		{Name: "species", Type: str},
		{Name: "width", Type: ir.FieldType{Kind: ir.KindInt}},
		{Name: "caption", Type: str, Optional: true},
		{Name: "taken_at", Type: ir.FieldType{Kind: ir.KindTime}},
	}}
	env, err := validator.NewConstraintEnv(entity)
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{`size(species) > 0`, `width > 0 && id != ""`} {
		expr, err := env.Compile(rule)
		if err != nil {
			t.Errorf("%s: unexpected error: %v", rule, err)
		} else if expr.Type != ir.TypeBool {
			t.Errorf("%s: type = %v, want bool", rule, expr.Type)
		}
	}
	for _, rule := range []string{`size(caption) > 0`, `taken_at != ""`, `width`, `unknown > 0`} {
		if _, err := env.Compile(rule); err == nil {
			t.Errorf("%s: expected an error", rule)
		}
	}

	entity.ValueObject = true
	env, err = validator.NewConstraintEnv(entity)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.Compile(`id != ""`); err == nil {
		t.Errorf("a value object has no id, expected an error")
	}
}
