// Copyright matttrach 2026

package constraints

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// goBehavior is a hand-written test, added to the target, that checks the generated constraints.
const goBehavior = `package catalog

import (
	"errors"
	"testing"
)

func TestConstraints(t *testing.T) {
	if err := NewPhoto("p1", "heron", 640).Validate(); err != nil {
		t.Errorf("valid photo: %v", err)
	}
	var perr *PhotoValidationError
	if err := NewPhoto("p1", "", 640).Validate(); !errors.As(err, &perr) || perr.Constraint != "species_set" {
		t.Errorf("expected species_set to fail, got %v", err)
	}
	if err := NewPhoto("p1", "heron", 50).Validate(); err == nil || err.Error() != "a photo must be at least 100 pixels wide" {
		t.Errorf("expected wide_enough to fail, got %v", err)
	}

	d, err := NewDimensions(640, 480)
	if err != nil {
		t.Fatalf("valid dimensions: %v", err)
	}
	same, _ := NewDimensions(640, 480)
	if !d.Equal(same) {
		t.Errorf("expected equal dimensions")
	}
	var derr *DimensionsValidationError
	if _, err := NewDimensions(0, 480); !errors.As(err, &derr) || derr.Constraint != "positive" || err.Error() != "dimensions must be positive" {
		t.Errorf("expected positive to fail, got %v", err)
	}
	if _, err := NewDimensions(20000, 480); !errors.As(err, &derr) || derr.Constraint != "max_size" {
		t.Errorf("expected max_size to fail, got %v", err)
	}
}
`

// tsBehavior is goBehavior for TypeScript.
const tsBehavior = `import assert from "node:assert/strict";
import { Dimensions, DimensionsValidationError } from "./Dimensions.ts";
import { Photo, PhotoValidationError } from "./Photo.ts";

describe("constraints", () => {
  it("validates photos", () => {
    new Photo("p1", "heron", 640).validate();
    assert.throws(() => new Photo("p1", "", 640).validate(), (err: unknown) =>
      err instanceof PhotoValidationError && err.constraint === "species_set");
    assert.throws(() => new Photo("p1", "heron", 50).validate(), (err: unknown) =>
      err instanceof PhotoValidationError && err.message === "a photo must be at least 100 pixels wide");
  });

  it("builds dimensions", () => {
    const d = new Dimensions(640, 480);
    assert.ok(Object.isFrozen(d));
    assert.ok(d.equals(new Dimensions(640, 480)));
    assert.throws(() => new Dimensions(0, 480), (err: unknown) =>
      err instanceof DimensionsValidationError && err.constraint === "positive" && err.message === "dimensions must be positive");
    assert.throws(() => new Dimensions(20000, 480), (err: unknown) =>
      err instanceof DimensionsValidationError && err.constraint === "max_size");
  });
});
`

// TestEntityConstraints generates an entity and a value object with constraints into a new
// project, checks their behavior with a hand-written test, then drops the entity's constraints.
func TestEntityConstraints(t *testing.T) {
	cases := []struct {
		language string
		ext      string
		// behavior is the hand-written test and the file it is written to.
		behavior, behaviorFile string
		// want are snippets each file holds after the first apply.
		want map[string][]string
	}{
		{"go", "go", goBehavior, "constraints_behavior_test.go", map[string][]string{
			"Photo":      {"func (e Photo) Validate() error {", "type PhotoValidationError struct {", "Size *Dimensions"},
			"Dimensions": {"func NewDimensions(width int64, height int64) (Dimensions, error) {", "func (v Dimensions) Equal(other Dimensions) bool {"},
		}},
		{"typescript", "ts", tsBehavior, "constraints_behavior.spec.ts", map[string][]string{
			"Photo":      {"export class PhotoValidationError extends Error {", "validate(): void {", "size?: Dimensions | undefined;"},
			"Dimensions": {"readonly width: number;", "Object.freeze(this);", "equals(other: Dimensions): boolean {"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.language, func(t *testing.T) {
			entityConstraints(t, tc.language, tc.ext, tc.behavior, tc.behaviorFile, tc.want)
		})
	}
}

func entityConstraints(t *testing.T, language, ext, behavior, behaviorFile string, want map[string][]string) {
	id := util.GetID()
	useCase := "entity_constraints"
	repoRoot, err := util.GetRepoRoot(t)
	if err != nil {
		t.Fatalf("Error getting git root directory: %v", err)
	}
	testDir := filepath.Join(repoRoot, "test", "data", id)
	targetDir := filepath.Join(testDir, "target")

	err = util.Setup(t, id, "test/data")
	if err != nil {
		t.Log("Test failed, tearing down...")
		util.TearDown(t, testDir, &terraform.Options{})
		t.Fatalf("Error creating test data directories: %s", err)
	}
	vars := map[string]interface{}{
		"target_path":      targetDir,
		"language":         language,
		"with_constraints": true,
	}
	terraformOptions := util.GetTerraformOptions(t, repoRoot, useCase, testDir, vars)
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	// 1. Each file holds its constraints.
	domain := filepath.Join(targetDir, "domain", "catalog")
	photo := filepath.Join(domain, "Photo."+ext)
	for name, snippets := range want {
		assertContains(t, filepath.Join(domain, name+"."+ext), snippets...)
	}

	// 2. The generated code behaves: a hand-written test passes in the project's own suite.
	behaviorPath := filepath.Join(domain, behaviorFile)
	if err := os.WriteFile(behaviorPath, []byte(behavior), 0o600); err != nil {
		t.Fatalf("Error writing %s: %s", behaviorPath, err)
	}
	out, err := util.RunTargetSuite(targetDir, language)
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}
	// The test uses the constraints, so remove it before they are dropped.
	if err := os.Remove(behaviorPath); err != nil {
		t.Fatalf("Error removing %s: %s", behaviorPath, err)
	}

	// 3. Idempotency: a second plan has no changes.
	util.AssertEmptyPlan(t, terraformOptions)

	// 4. Dropping the constraints removes the validation error type.
	terraformOptions.Vars["with_constraints"] = false
	_, err = terraform.ApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s without constraints: %s", useCase, err)
	}
	if content := read(t, photo); strings.Contains(content, "PhotoValidationError") {
		t.Errorf("Expected %s to lose PhotoValidationError, got:\n%s", photo, content)
	}
	out, err = util.RunTargetSuite(targetDir, language)
	if err != nil {
		t.Errorf("Target suite failed after dropping the constraints: %s\n%s", err, out)
	}
	util.AssertEmptyPlan(t, terraformOptions)

	// 5. Destroy leaves the target empty.
	_, err = terraform.DestroyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error destroying %s: %s", useCase, err)
	}
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		t.Fatalf("Error reading %s: %s", targetDir, err)
	}
	for _, e := range entries {
		t.Errorf("Expected destroy to leave %s empty, found %s", targetDir, e.Name())
	}
}

func assertContains(t *testing.T, path string, snippets ...string) {
	t.Helper()
	content := read(t, path)
	for _, s := range snippets {
		if !strings.Contains(content, s) {
			t.Errorf("Expected %s to contain %q, got:\n%s", path, s, content)
		}
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Error reading %s: %s", path, err)
	}
	// Collapse whitespace, as gofmt aligns struct fields in columns, and normalize Windows line endings.
	return strings.Join(strings.Fields(string(b)), " ")
}
