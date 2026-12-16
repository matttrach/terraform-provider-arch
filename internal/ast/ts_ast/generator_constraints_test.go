// Copyright matttrach 2026

package ts_ast_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

// constrained compiles each name/rule/message triple and adds it to the entity.
func constrained(t *testing.T, entity ir.Entity, specs ...[3]string) ir.Entity {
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

// constraintsSpec checks that validate and the value object constructor throw the validation
// error of the first constraint that fails, and that value objects are frozen and compare by value.
const constraintsSpec = `import { test } from "node:test";
import assert from "node:assert/strict";
import { Dimensions, DimensionsValidationError } from "./Dimensions.ts";
import { Photo, PhotoValidationError } from "./Photo.ts";

test("constraints", () => {
  new Photo("p1", "heron", 10).validate();
  assert.throws(() => new Photo("p1", "", 10).validate(), (err: unknown) =>
    err instanceof PhotoValidationError && err instanceof Error &&
    err.constraint === "species_set" && err.message === "Photo constraint species_set does not hold" &&
    err.name === "PhotoValidationError");
  assert.throws(() => new Photo("p1", "heron", 0).validate(), (err: unknown) =>
    err instanceof PhotoValidationError && err.constraint === "width_positive" && err.message === "a photo needs a width");

  const a = new Dimensions(3, 4);
  assert.ok(Object.isFrozen(a));
  assert.ok(a.equals(new Dimensions(3, 4)));
  assert.ok(!a.equals(new Dimensions(3, 4, "px")));
  assert.deepEqual(JSON.parse(JSON.stringify(new Dimensions(3, 4, "px"))), { width: 3, height: 4, unit: "px" });
  assert.ok(Dimensions.fromJSON({ width: 3, height: 4 }).equals(a));
  assert.throws(() => new Dimensions(0, 4), (err: unknown) =>
    err instanceof DimensionsValidationError && err.constraint === "positive");
});
`

func TestGenerateEntityConstraints(t *testing.T) {
	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":         `{"type": "module"}`,
		"tsconfig.json":        strictTSConfig,
		"domain/catalog/.keep": "",
	})
	domain := filepath.Join(root, "domain", "catalog")
	photo := constrained(t, ir.Entity{Name: "Photo", Domain: "catalog", Fields: []ir.Field{
		entityField(t, "species", "string", false),
		entityField(t, "width", "int", false),
		entityField(t, "caption", "string", true),
	}},
		[3]string{"species_set", "size(species) > 0", ""},
		[3]string{"width_positive", "width > 0 && id != \"\"", "a photo needs a width"},
	)
	dims := constrained(t, ir.Entity{Name: "Dimensions", Domain: "catalog", ValueObject: true, Fields: []ir.Field{
		entityField(t, "width", "int", false),
		entityField(t, "height", "int", false),
		entityField(t, "unit", "string", true),
	}},
		[3]string{"positive", "width > 0 && height > 0", ""},
	)
	if err := ts_ast.GenerateEntity(filepath.Join(domain, "Photo.ts"), photo); err != nil {
		t.Fatal(err)
	}
	if err := ts_ast.GenerateEntity(filepath.Join(domain, "Dimensions.ts"), dims); err != nil {
		t.Fatal(err)
	}
	if err := ts_ast.GenerateEntity(filepath.Join(domain, "Marker.ts"), ir.Entity{Name: "Marker", Domain: "catalog", ValueObject: true}); err != nil {
		t.Fatal(err)
	}

	src := readFile(t, filepath.Join(domain, "Photo.ts"))
	for _, want := range []string{
		"export class PhotoValidationError extends Error {",
		"    validate(): void {",
		"        // width_positive: width > 0 && id != \"\"",
		"        if (!(this.width > 0 && this.id !== \"\")) {",
		"            throw new PhotoValidationError(\"width_positive\", \"a photo needs a width\");",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q in:\n%s", want, src)
		}
	}
	vo := readFile(t, filepath.Join(domain, "Dimensions.ts"))
	for _, want := range []string{
		"/** Dimensions is a value object of the catalog domain. */",
		"    readonly width: number;",
		"    readonly unit?: string | undefined;",
		"    constructor(width: number, height: number, unit?: string) {",
		"        this.validate();\n        Object.freeze(this);",
		"    equals(other: Dimensions): boolean {",
	} {
		if !strings.Contains(vo, want) {
			t.Errorf("missing %q in:\n%s", want, vo)
		}
	}
	if strings.Contains(vo, "this.id") || strings.Contains(vo, "    id: string;") {
		t.Errorf("a value object has no id:\n%s", vo)
	}
	if marker := readFile(t, filepath.Join(domain, "Marker.ts")); strings.Contains(marker, "validate") {
		t.Errorf("an unconstrained value object has no validate:\n%s", marker)
	}
	assertTypeChecks(t, root)

	writeTarget(t, root, map[string]string{"domain/catalog/constraints.spec.ts": constraintsSpec})
	cmd := exec.Command("node", "--experimental-strip-types", "--no-warnings", "--test-reporter=tap", "--test", "domain/catalog/constraints.spec.ts")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "# pass 1") {
		t.Errorf("expected the constraints spec to pass, got err=%v:\n%s\n%s\n%s", err, out, src, vo)
	}
}
