// Copyright matttrach 2026

package checks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// goSpec is a hand-written test, as a project's developer would write one, that decodes records
// with the generated decoder and drives the generated Execute through its check step.
const goSpec = `package application

import (
	"context"
	"errors"
	"slices"
	"testing"

	"example.com/birds/domain/catalog"
	"example.com/birds/domain/catalog/catalogtest"
)

func TestImportPhotoChecks(t *testing.T) {
	photo, err := catalog.PhotoFromRecord(map[string]string{"photo_id": "p1", "species": "heron", "width": "640"}, "photo_id")
	if err != nil || photo.ID != "p1" || photo.Species != "heron" || photo.Width != 640 {
		t.Fatalf("expected the record to decode, got %+v, %v", photo, err)
	}
	_, err = catalog.PhotoFromRecord(map[string]string{"width": "wide"}, "photo_id")
	var recordErr *catalog.PhotoRecordError
	if !errors.As(err, &recordErr) || !slices.Equal(recordErr.Missing, []string{"photo_id", "species"}) || !slices.Equal(recordErr.Invalid, []string{"width"}) {
		t.Errorf("expected a PhotoRecordError, got %v", err)
	}

	ctx := context.Background()
	record := map[string]string{"photo_id": "p2", "width": "640"}
	source := &catalogtest.FakePhotoSource{}
	source.DescribeFunc = func(context.Context, string) (map[string]string, error) { return record, nil }
	uc := NewImportPhoto(source)
	_, err = uc.Execute(ctx, ImportPhotoInput{Key: "uploads/lark.jpg"})
	var ucErr *ImportPhotoError
	if !errors.As(err, &ucErr) || ucErr.Kind != "invalid_input" || ucErr.Message != "described is not a valid Photo: missing species" {
		t.Errorf("expected the check to fail, got %v", err)
	}
	record["species"] = "lark"
	out, err := uc.Execute(ctx, ImportPhotoInput{Key: "uploads/lark.jpg"})
	if err != nil || out.Photo["species"] != "lark" {
		t.Errorf("expected the record as the output, got %+v, %v", out, err)
	}
}
`

const tsSpec = `import assert from "node:assert/strict";
import { FakePhotoSource } from "../domain/catalog/catalogtest/FakePhotoSource.ts";
import { Photo, PhotoRecordError } from "../domain/catalog/Photo.ts";
import { ImportPhoto, ImportPhotoError, ImportPhotoInput } from "./ImportPhoto.ts";

describe("ImportPhoto checks", () => {
    it("decodes records and checks them in execute", async () => {
        const photo = Photo.fromRecord({ photo_id: "p1", species: "heron", width: "640" }, "photo_id");
        assert.equal(photo.id, "p1");
        assert.equal(photo.species, "heron");
        assert.equal(photo.width, 640);
        assert.throws(
            () => Photo.fromRecord({ width: "wide" }, "photo_id"),
            (err: unknown) =>
                err instanceof PhotoRecordError &&
                err.missing.join() === "photo_id,species" &&
                err.invalid.join() === "width",
        );

        const record: Record<string, string> = { photo_id: "p2", width: "640" };
        const source = new FakePhotoSource();
        source.describeFunc = async () => record;
        const uc = new ImportPhoto(source);
        await assert.rejects(
            uc.execute(new ImportPhotoInput({ key: "uploads/lark.jpg" })),
            (err: unknown) =>
                err instanceof ImportPhotoError &&
                err.kind === "invalid_input" &&
                err.message === "described is not a valid Photo: missing species",
        );
        record["species"] = "lark";
        const out = await uc.execute(new ImportPhotoInput({ key: "uploads/lark.jpg" }));
        assert.equal(out.photo["species"], "lark");
    });
});
`

// TestUseCaseChecks generates a use case with a check step into a new project, runs the
// generated scenario tests and a hand-written test, then checks the provider rejects a scenario
// whose record fails the check but expects success.
func TestUseCaseChecks(t *testing.T) {
	cases := []struct {
		language string
		ext      string
		// useCase holds snippets the use case file holds.
		useCase []string
		// spec is the hand-written test and the path it is written to, relative to the target.
		spec, specPath string
	}{
		{
			"go", "go",
			[]string{
				`if _, err := catalog.PhotoFromRecord(described, "photo_id"); err != nil {`,
				`Message: "described is not a valid Photo: " + err.Error()`,
			},
			goSpec, "application/import_photo_checks_test.go",
		},
		{
			"typescript", "ts",
			[]string{
				`Photo.fromRecord(described, "photo_id");`,
				`"described is not a valid Photo: "`,
			},
			tsSpec, "application/ImportPhotoChecks.spec.ts",
		},
	}
	for _, tc := range cases {
		t.Run(tc.language, func(t *testing.T) {
			useCaseChecks(t, tc.language, tc.ext, tc.useCase, tc.spec, tc.specPath)
		})
	}
}

func useCaseChecks(t *testing.T, language, ext string, useCaseWant []string, spec, specPath string) {
	id := util.GetID()
	useCase := "use_case_checks"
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
	terraformOptions := util.GetTerraformOptions(t, repoRoot, useCase, testDir, map[string]interface{}{
		"target_path": targetDir,
		"language":    language,
		"mismatch":    false,
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	// 1. Execute decodes the record with the entity's decoder.
	assertContains(t, filepath.Join(targetDir, "application", "ImportPhoto."+ext), useCaseWant...)

	// 2. The generated scenario tests, which assert each failure's message, and a hand-written
	// test pass.
	specFile := filepath.Join(targetDir, filepath.FromSlash(specPath))
	if err := os.WriteFile(specFile, []byte(spec), 0o600); err != nil {
		t.Fatalf("Error writing %s: %s", specFile, err)
	}
	out, err := util.RunTargetSuite(targetDir, language)
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}
	if err := os.Remove(specFile); err != nil {
		t.Fatalf("Error removing %s: %s", specFile, err)
	}

	// 3. Idempotency: a second plan has no changes.
	util.AssertEmptyPlan(t, terraformOptions)

	// 4. A scenario whose record fails the check can't expect success.
	terraformOptions.Vars["mismatch"] = true
	_, err = terraform.PlanE(t, terraformOptions)
	want := "described is not a valid Photo: missing species, so Execute fails with invalid_input"
	if err == nil || !strings.Contains(strings.Join(strings.Fields(err.Error()), " "), want) {
		t.Errorf("Expected the plan to fail with %q, got %v", want, err)
	}
	terraformOptions.Vars["mismatch"] = false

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
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Error reading %s: %s", path, err)
	}
	// Collapse whitespace, as gofmt aligns struct fields in columns, and normalize Windows line endings.
	content := strings.Join(strings.Fields(string(b)), " ")
	for _, s := range snippets {
		if !strings.Contains(content, strings.Join(strings.Fields(s), " ")) {
			t.Errorf("Expected %s to contain %q, got:\n%s", path, s, content)
		}
	}
}
