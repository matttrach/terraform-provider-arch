// Copyright matttrach 2026

package steps

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// goSpec is a hand-written test, as a project's developer would write one, that drives the
// generated Execute against the generated fake through each step.
const goSpec = `package application

import (
	"context"
	"errors"
	"testing"

	"example.com/birds/domain/catalog"
	"example.com/birds/domain/catalog/catalogtest"
)

func kind(err error) string {
	var e *GetPhotoError
	if errors.As(err, &e) {
		return e.Kind
	}
	return ""
}

func TestGetPhotoExecute(t *testing.T) {
	ctx := context.Background()
	store := &catalogtest.FakePhotoStore{}
	store.FindByIDFunc = func(_ context.Context, id string) (*catalog.Photo, error) {
		if id == "p1" {
			return catalog.NewPhoto("p1", "heron"), nil
		}
		return nil, nil
	}
	store.CountViewsFunc = func(context.Context, string) (int64, error) { return 41, nil }
	uc := NewGetPhoto(store, store)

	out, err := uc.Execute(ctx, GetPhotoInput{PhotoID: "p1", Viewer: "ann"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Photo.Species != "heron" || out.Views != 42 {
		t.Errorf("unexpected output %+v", out)
	}
	for name, tc := range map[string]struct {
		in   GetPhotoInput
		kind string
	}{
		"invalid input": {GetPhotoInput{Viewer: "ann"}, "invalid_input"},
		"banned":        {GetPhotoInput{PhotoID: "p1", Viewer: "banned"}, "forbidden"},
		"missing":       {GetPhotoInput{PhotoID: "p2", Viewer: "ann"}, "not_found"},
	} {
		if _, err := uc.Execute(ctx, tc.in); kind(err) != tc.kind {
			t.Errorf("%s: expected kind %q, got %v", name, tc.kind, err)
		}
	}
	boom := errors.New("boom")
	store.CountViewsFunc = func(context.Context, string) (int64, error) { return 0, boom }
	if _, err := uc.Execute(ctx, GetPhotoInput{PhotoID: "p1", Viewer: "ann"}); !errors.Is(err, boom) {
		t.Errorf("expected the dependency error as it is, got %v", err)
	}
}
`

const tsSpec = `import assert from "node:assert/strict";
import { FakePhotoStore } from "../domain/catalog/catalogtest/FakePhotoStore.ts";
import { Photo } from "../domain/catalog/Photo.ts";
import { GetPhoto, GetPhotoError, GetPhotoInput } from "./GetPhoto.ts";

const kind = async (p: Promise<unknown>) => {
    try {
        await p;
    } catch (err) {
        return err instanceof GetPhotoError ? err.kind : String(err);
    }
    return "";
};

describe("GetPhoto.execute", () => {
    it("runs the steps and fills the output", async () => {
        const store = new FakePhotoStore();
        store.findByIDFunc = async (id) => (id === "p1" ? new Photo("p1", "heron") : undefined);
        store.countViewsFunc = async () => 41;
        const uc = new GetPhoto(store, store);

        const out = await uc.execute(new GetPhotoInput({ photoId: "p1", viewer: "ann" }));
        assert.equal(out.photo.species, "heron");
        assert.equal(out.views, 42);
        assert.equal(await kind(uc.execute(new GetPhotoInput({ photoId: "", viewer: "ann" }))), "invalid_input");
        assert.equal(await kind(uc.execute(new GetPhotoInput({ photoId: "p1", viewer: "banned" }))), "forbidden");
        assert.equal(await kind(uc.execute(new GetPhotoInput({ photoId: "p2", viewer: "ann" }))), "not_found");
        store.countViewsFunc = async () => {
            throw new Error("boom");
        };
        assert.equal(await kind(uc.execute(new GetPhotoInput({ photoId: "p1", viewer: "ann" }))), "Error: boom");
    });
});
`

// TestUseCaseSteps generates a use case with steps and a result into a new project, drives the
// generated Execute from a hand-written test, then drops the steps and checks Execute goes away.
func TestUseCaseSteps(t *testing.T) {
	cases := []struct {
		language string
		ext      string
		// useCase holds snippets the use case file holds while it has steps.
		useCase []string
		// spec is the hand-written test and the path it is written to, relative to the target.
		spec, specPath string
	}{
		{
			"go", "go",
			[]string{
				"func (uc *GetPhoto) Execute(ctx context.Context, in GetPhotoInput) (GetPhotoOutput, error)",
				"type GetPhotoOutput struct",
				"type GetPhotoError struct",
			},
			goSpec, "application/get_photo_execute_test.go",
		},
		{
			"typescript", "ts",
			[]string{
				"async execute(input: GetPhotoInput): Promise<GetPhotoOutput>",
				"export interface GetPhotoOutput",
				"export class GetPhotoError extends Error",
			},
			tsSpec, "application/GetPhotoExecute.spec.ts",
		},
	}
	for _, tc := range cases {
		t.Run(tc.language, func(t *testing.T) {
			useCaseSteps(t, tc.language, tc.ext, tc.useCase, tc.spec, tc.specPath)
		})
	}
}

func useCaseSteps(t *testing.T, language, ext string, useCaseWant []string, spec, specPath string) {
	id := util.GetID()
	useCase := "use_case_steps"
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
		"with_steps":  true,
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	useCaseFile := filepath.Join(targetDir, "application", "GetPhoto."+ext)

	// 1. The use case has a generated Execute, an output type and an error type.
	assertContains(t, useCaseFile, useCaseWant...)

	// 2. A hand-written test drives Execute; the project's suite passes with it.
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

	// 4. Dropping the steps removes Execute and the output and error types, and the project
	// still compiles.
	terraformOptions.Vars["with_steps"] = false
	_, err = terraform.ApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s without steps: %s", useCase, err)
	}
	for _, s := range useCaseWant {
		assertNotContains(t, useCaseFile, s)
	}
	out, err = util.RunTargetSuite(targetDir, language)
	if err != nil {
		t.Errorf("Target suite failed without steps: %s\n%s", err, out)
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
		if !strings.Contains(content, strings.Join(strings.Fields(s), " ")) {
			t.Errorf("Expected %s to contain %q, got:\n%s", path, s, content)
		}
	}
}

func assertNotContains(t *testing.T, path string, snippet string) {
	t.Helper()
	if content := read(t, path); strings.Contains(content, strings.Join(strings.Fields(snippet), " ")) {
		t.Errorf("Expected %s not to contain %q, got:\n%s", path, snippet, content)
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
