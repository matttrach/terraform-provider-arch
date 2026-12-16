// Copyright matttrach 2026

package ir

import (
	"maps"
	"strings"
	"testing"
)

func TestConstraintErrorMessage(t *testing.T) {
	if got := (Constraint{Name: "width_positive"}).ErrorMessage("Photo"); got != "Photo constraint width_positive does not hold" {
		t.Errorf("default message = %q", got)
	}
	if got := (Constraint{Name: "width_positive", Message: "needs a width"}).ErrorMessage("Photo"); got != "needs a width" {
		t.Errorf("custom message = %q", got)
	}
	if got := ValidationErrorName("Photo"); got != "PhotoValidationError" {
		t.Errorf("ValidationErrorName = %q", got)
	}
}

func TestRecordNames(t *testing.T) {
	if got := RecordErrorName("Photo"); got != "PhotoRecordError" {
		t.Errorf("RecordErrorName = %q", got)
	}
	if got := FromRecordName("Photo"); got != "PhotoFromRecord" {
		t.Errorf("FromRecordName = %q", got)
	}
	if got := CheckMessage("metadata", "Photo", "missing title"); got != "metadata is not a valid Photo: missing title" {
		t.Errorf("CheckMessage = %q", got)
	}
}

func TestValidateConstraintNames(t *testing.T) {
	if err := ValidateConstraintNames([]string{"width_positive", "species_set"}); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	for names, want := range map[string]string{
		"WidthPositive":     "lower snake_case",
		"a,a":               "declared twice",
		"ok,width-positive": "lower snake_case",
	} {
		err := ValidateConstraintNames(strings.Split(names, ","))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: expected an error containing %q, got %v", names, want, err)
		}
	}
}

func TestConstraintInputs(t *testing.T) {
	field := func(name, typ string, optional bool) Field {
		ft, err := ParseFieldType(typ)
		if err != nil {
			t.Fatal(err)
		}
		return Field{Name: name, Type: ft, Optional: optional}
	}
	fields := []Field{
		field("species", "string", false),
		field("width", "int", false),
		field("rating", "double", false),
		field("public", "bool", false),
		field("caption", "string", true),
		field("taken_at", "time", false),
		field("tags", "list(string)", false),
		field("album", "Album", false),
	}
	want := map[string]ValueType{"species": TypeString, "width": TypeInt, "rating": TypeDouble, "public": TypeBool}

	got := ConstraintInputs(Entity{Name: "Photo", ValueObject: true, Fields: fields})
	if !maps.Equal(got, want) {
		t.Errorf("value object inputs = %v, want %v", got, want)
	}
	want["id"] = TypeString
	got = ConstraintInputs(Entity{Name: "Photo", Fields: fields})
	if !maps.Equal(got, want) {
		t.Errorf("entity inputs = %v, want %v", got, want)
	}
}

func TestValidateFieldsReservedMembers(t *testing.T) {
	for _, name := range []string{"validate", "equal", "equals", "constructor"} {
		err := ValidateFields("Photo", []Field{{Name: name, Type: FieldType{Kind: KindString}}})
		if err == nil || !strings.Contains(err.Error(), "generated method") {
			t.Errorf("%s: expected a reserved error, got %v", name, err)
		}
	}
}
