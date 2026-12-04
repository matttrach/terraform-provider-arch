// Copyright matttrach 2026

package methods

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// goSpec is a hand-written test, as a project's developer would write one, that drives the
// generated fake and checks the adapter fails the methods it does not implement yet.
const goSpec = `package adapters

import (
	"context"
	"testing"

	"example.com/birds/domain/catalog"
	"example.com/birds/domain/catalog/catalogtest"
)

func TestPhotoStore(t *testing.T) {
	ctx := context.Background()
	fake := &catalogtest.FakePhotoStore{}
	var store catalog.PhotoStore = fake
	if err := store.Save(ctx, *catalog.NewPhoto("p1", "heron")); err != nil {
		t.Errorf("save: %v", err)
	}
	if len(fake.SaveCalls) != 1 || fake.SaveCalls[0].Photo.ID != "p1" {
		t.Errorf("save calls: %+v", fake.SaveCalls)
	}
	if photo, err := store.FindByID(ctx, "p1"); photo != nil || err != nil {
		t.Errorf("unstubbed find: %v %v", photo, err)
	}
	fake.FindByIDFunc = func(_ context.Context, id string) (*catalog.Photo, error) {
		return catalog.NewPhoto(id, "egret"), nil
	}
	if photo, err := store.FindByID(ctx, "p2"); err != nil || photo.Species != "egret" {
		t.Errorf("stubbed find: %v %v", photo, err)
	}
	var adapter catalog.PhotoStore = &PhotoStoreS3{}
	if _, err := adapter.List(ctx); err == nil || err.Error() != "PhotoStore.List is not implemented" {
		t.Errorf("adapter list: %v", err)
	}
}
`

const tsSpec = `import assert from "node:assert/strict";
import { FakePhotoStore } from "../domain/catalog/catalogtest/FakePhotoStore.ts";
import { Photo } from "../domain/catalog/Photo.ts";
import { PhotoStoreS3 } from "./PhotoStoreS3.ts";

describe("PhotoStore", () => {
    it("is faked in tests and not implemented by the adapter yet", async () => {
        const fake = new FakePhotoStore();
        await fake.save(new Photo("p1", "heron"));
        assert.equal(fake.calls.save.length, 1);
        assert.equal(fake.calls.save[0][0].id, "p1");
        assert.equal(await fake.findByID("p1"), undefined);
        fake.findByIDFunc = async (id) => new Photo(id, "egret");
        assert.equal((await fake.findByID("p2"))?.species, "egret");
        await assert.rejects(new PhotoStoreS3().list(), /PhotoStore.list is not implemented/);
    });
});
`

// TestPortMethods generates a port with typed methods, its fake and an adapter into a new project,
// drives the fake from a hand-written test, then drops the methods and checks the fake goes away.
func TestPortMethods(t *testing.T) {
	cases := []struct {
		language string
		ext      string
		// port, fake and adapter are snippets each file holds while the port has methods.
		port, fake, adapter []string
		// spec is the hand-written test and the path it is written to, relative to the target.
		spec, specPath string
	}{
		{
			"go", "go",
			[]string{
				"Save(ctx context.Context, photo Photo) error",
				"FindByID(ctx context.Context, id string) (*Photo, error)",
				"List(ctx context.Context) ([]Photo, error)",
				"type UnimplementedPhotoStore struct{}",
				`return nil, errors.New("PhotoStore.List is not implemented")`,
			},
			[]string{"package catalogtest", `"example.com/birds/domain/catalog"`, "var _ catalog.PhotoStore = (*FakePhotoStore)(nil)"},
			[]string{"catalog.UnimplementedPhotoStore", "var _ catalog.PhotoStore = (*PhotoStoreS3)(nil)"},
			goSpec, "adapters/photo_store_test.go",
		},
		{
			"typescript", "ts",
			[]string{
				"save(photo: Photo): Promise<void>;",
				"findByID(id: string): Promise<Photo | undefined>;",
				"list(): Promise<Photo[]>;",
				"export class UnimplementedPhotoStore implements PhotoStore",
			},
			[]string{"export class FakePhotoStore implements PhotoStore", "findByIDFunc"},
			[]string{"export class PhotoStoreS3 extends UnimplementedPhotoStore"},
			tsSpec, "adapters/PhotoStoreS3.spec.ts",
		},
	}
	for _, tc := range cases {
		t.Run(tc.language, func(t *testing.T) {
			portMethods(t, tc.language, tc.ext, tc.port, tc.fake, tc.adapter, tc.spec, tc.specPath)
		})
	}
}

func portMethods(t *testing.T, language, ext string, portWant, fakeWant, adapterWant []string, spec, specPath string) {
	id := util.GetID()
	useCase := "port_methods"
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
		"target_path":  targetDir,
		"language":     language,
		"with_methods": true,
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	portFile := filepath.Join(targetDir, "domain", "catalog", "PhotoStore."+ext)
	fakeFile := filepath.Join(targetDir, "domain", "catalog", "catalogtest", "FakePhotoStore."+ext)
	adapterFile := filepath.Join(targetDir, "adapters", "PhotoStoreS3."+ext)

	// 1. The port declares its methods beside its Unimplemented implementation, it has a fake, and
	// the adapter builds on the Unimplemented implementation.
	assertContains(t, portFile, portWant...)
	assertContains(t, fakeFile, fakeWant...)
	assertContains(t, adapterFile, adapterWant...)

	// 2. A hand-written test drives the fake and the adapter; the project's suite passes with it.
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

	// 4. Dropping the methods regenerates an empty port and removes its fake, and the adapter
	// still compiles.
	terraformOptions.Vars["with_methods"] = false
	_, err = terraform.ApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s without methods: %s", useCase, err)
	}
	if exists, _ := util.CheckFileExists(filepath.Dir(fakeFile)); exists {
		t.Errorf("Expected dropping the methods to remove %s", filepath.Dir(fakeFile))
	}
	assertNotContains(t, portFile, portWant[0])
	out, err = util.RunTargetSuite(targetDir, language)
	if err != nil {
		t.Errorf("Target suite failed without methods: %s\n%s", err, out)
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
