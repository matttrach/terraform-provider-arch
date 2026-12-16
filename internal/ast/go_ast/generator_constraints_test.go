// Copyright matttrach 2026

package go_ast_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/go_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

func constraintField(t *testing.T, name, typ string, optional bool) ir.Field {
	t.Helper()
	ft, err := ir.ParseFieldType(typ)
	if err != nil {
		t.Fatal(err)
	}
	return ir.Field{Name: name, Type: ft, Optional: optional}
}

// withConstraints compiles each name/rule/message triple and adds it to the entity.
func withConstraints(t *testing.T, entity ir.Entity, specs ...[3]string) ir.Entity {
	t.Helper()
	env, err := validator.NewConstraintEnv(entity)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range specs {
		expr, err := env.Compile(s[1])
		if err != nil {
			t.Fatalf("compile %q: %v", s[1], err)
		}
		entity.Constraints = append(entity.Constraints, ir.Constraint{Name: s[0], CEL: s[1], Message: s[2], Expr: expr})
	}
	return entity
}

func generateDomain(t *testing.T, entities ...ir.Entity) []byte {
	t.Helper()
	editor, err := go_ast.ParseSource([]byte("package catalog\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entity := range entities {
		if err := editor.GenerateEntity(entity); err != nil {
			t.Fatalf("GenerateEntity() error = %v", err)
		}
	}
	out, err := editor.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	typeCheck(t, "catalog", map[string]string{"catalog.go": string(out)})
	return out
}

func photoWithConstraints(t *testing.T) ir.Entity {
	return withConstraints(t, ir.Entity{Name: "Photo", Domain: "catalog", Fields: []ir.Field{
		constraintField(t, "species", "string", false),
		constraintField(t, "width", "int", false),
		constraintField(t, "caption", "string", true),
	}},
		[3]string{"species_set", "size(species) > 0", ""},
		[3]string{"width_positive", "width > 0 && id != \"\"", "a photo needs a width"},
	)
}

func dimensions(t *testing.T) ir.Entity {
	return withConstraints(t, ir.Entity{Name: "Dimensions", Domain: "catalog", ValueObject: true, Fields: []ir.Field{
		constraintField(t, "width", "int", false),
		constraintField(t, "height", "int", false),
		constraintField(t, "unit", "string", true),
	}},
		[3]string{"positive", "width > 0 && height > 0", ""},
	)
}

func TestGenerateEntityConstraints(t *testing.T) {
	t.Run("an entity gets Validate and a validation error type", func(t *testing.T) {
		got := normalize(generateDomain(t, photoWithConstraints(t)))
		for _, want := range []string{
			"// Photo is an entity of the catalog domain. type Photo struct {",
			"// Validate returns a *PhotoValidationError for the first constraint that does not hold. " +
				"func (e Photo) Validate() error { " +
				"// species_set: size(species) > 0 " +
				"if !(int64(utf8.RuneCountInString(e.Species)) > 0) { return &PhotoValidationError{Constraint: \"species_set\", Message: \"Photo constraint species_set does not hold\"} } " +
				"// width_positive: width > 0 && id != \"\" " +
				"if !(e.Width > 0 && e.ID != \"\") { return &PhotoValidationError{Constraint: \"width_positive\", Message: \"a photo needs a width\"} } " +
				"return nil }",
			"func NewPhoto(id string, species string, width int64) *Photo {",
			"// PhotoValidationError reports a constraint of Photo that does not hold. " +
				"type PhotoValidationError struct { Constraint string Message string } " +
				"// Error returns the message of the constraint. " +
				"func (e *PhotoValidationError) Error() string { return e.Message }",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("expected output to contain\n%s\ngot\n%s", want, got)
			}
		}
	})

	t.Run("a value object has no id, a validating constructor and Equal", func(t *testing.T) {
		got := normalize(generateDomain(t, dimensions(t)))
		for _, want := range []string{
			"\"reflect\"",
			"// Dimensions is a value object of the catalog domain. " +
				"type Dimensions struct { Width int64 `json:\"width\"` Height int64 `json:\"height\"` Unit *string `json:\"unit,omitempty\"` }",
			"func (v Dimensions) Validate() error { // positive: width > 0 && height > 0 if !(v.Width > 0 && v.Height > 0) {",
			"// Equal reports whether two Dimensions values hold the same fields. " +
				"func (v Dimensions) Equal(other Dimensions) bool { return reflect.DeepEqual(v, other) }",
			"// NewDimensions builds a Dimensions value from its required fields, then its optional ones. " +
				"func NewDimensions(width int64, height int64, unit *string) (Dimensions, error) { " +
				"vo := Dimensions{ Width: width, Height: height, Unit: unit, } " +
				"if err := vo.Validate(); err != nil { return Dimensions{}, err } " +
				"return vo, nil }",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("expected output to contain\n%s\ngot\n%s", want, got)
			}
		}
	})

	t.Run("a value object without constraints or fields", func(t *testing.T) {
		got := normalize(generateDomain(t, ir.Entity{Name: "Marker", Domain: "catalog", ValueObject: true}))
		want := "func NewMarker() (Marker, error) { vo := Marker{} return vo, nil }"
		if !strings.Contains(got, want) || strings.Contains(got, "Validate") {
			t.Errorf("expected output to contain\n%s\nand no Validate, got\n%s", want, got)
		}
	})

	t.Run("each type and its methods are one symbol", func(t *testing.T) {
		editor, err := go_ast.ParseSource(generateDomain(t, photoWithConstraints(t), dimensions(t)))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"Photo", "NewPhoto", "PhotoFromRecord", "PhotoValidationError", "PhotoRecordError",
			"Dimensions", "NewDimensions", "DimensionsFromRecord", "DimensionsValidationError", "DimensionsRecordError"} {
			if !editor.RemoveSymbol(name) {
				t.Errorf("expected %s to be removed", name)
			}
		}
		if !editor.IsEmpty() {
			out, _ := editor.Bytes()
			t.Errorf("expected an empty file, got\n%s", out)
		}
	})

	t.Run("the generated code behaves", func(t *testing.T) {
		if _, err := exec.LookPath("go"); err != nil {
			t.Skip("go is not on the PATH")
		}
		dir := t.TempDir()
		files := map[string]string{
			"go.mod":     "module example.com/catalog\n\ngo 1.22\n",
			"catalog.go": string(generateDomain(t, photoWithConstraints(t), dimensions(t))),
			"catalog_test.go": `package catalog

import (
	"errors"
	"testing"
)

func TestBehavior(t *testing.T) {
	if err := NewPhoto("p1", "heron", 10).Validate(); err != nil {
		t.Errorf("valid photo: %v", err)
	}
	var verr *PhotoValidationError
	err := NewPhoto("p1", "", 10).Validate()
	if !errors.As(err, &verr) || verr.Constraint != "species_set" || err.Error() != "Photo constraint species_set does not hold" {
		t.Errorf("empty species: %v", err)
	}
	err = NewPhoto("p1", "heron", 0).Validate()
	if !errors.As(err, &verr) || verr.Constraint != "width_positive" || err.Error() != "a photo needs a width" {
		t.Errorf("zero width: %v", err)
	}
	a, err := NewDimensions(3, 4, nil)
	if err != nil {
		t.Fatalf("valid dimensions: %v", err)
	}
	b, _ := NewDimensions(3, 4, nil)
	if !a.Equal(b) {
		t.Errorf("expected equal dimensions")
	}
	c, _ := NewDimensions(3, 5, nil)
	if a.Equal(c) {
		t.Errorf("expected different dimensions")
	}
	var derr *DimensionsValidationError
	if _, err := NewDimensions(0, 4, nil); !errors.As(err, &derr) || derr.Constraint != "positive" {
		t.Errorf("zero width: %v", err)
	}
}
`,
		}
		for name, src := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("go", "test", "./...")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go test failed: %v\n%s\n%s", err, out, files["catalog.go"])
		}
	})
}
