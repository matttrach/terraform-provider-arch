// Copyright matttrach 2026

package s3_image_transform

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestAdapterS3ImageTransform applies the adapter_s3_image_transform use-case to an empty target, checks
// the generated aws_s3_image_transform adapter and its spec, then removes the kind and checks the adapter
// goes back to an unimplemented stub without a spec.
func TestAdapterS3ImageTransform(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "adapter_s3_image_transform"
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
		"with_kind":   true,
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	adapterFile := filepath.Join(targetDir, "adapters", "PhotoImages.ts")
	specFile := filepath.Join(targetDir, "adapters", "PhotoImages.spec.ts")

	// 1. The adapter implements the kind's method with node:crypto, the configured settings and
	// sharp loaded at run time.
	src := read(t, adapterFile)
	for _, want := range []string{
		"extends UnimplementedImageResizer",
		`import { createHash, createHmac } from "node:crypto";`,
		"override async transform(bucket: string, key: string, photo: Record<string, string>): Promise<Record<string, string>> {",
		`const destination = this.#require("PHOTO_IMAGES_BUCKET");`,
		`const variants: [string, number][] = [["thumb",400],["medium",1200]];`,
		"const image = await this.#resize(original, width, 75);",
		`const variantKey = "images/" + slug + "/" + photoId + "-" + variant + ".webp";`,
		`const name = "sharp";`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Expected %s to contain %q, got:\n%s", adapterFile, want, src)
		}
	}
	if spec := read(t, specFile); !strings.Contains(spec, `describe("PhotoImages"`) {
		t.Errorf("Expected %s to describe PhotoImages, got:\n%s", specFile, spec)
	}

	// 2. The kind reads the destination bucket from a variable named after the adapter, and
	// depends on sharp at run time.
	for output, want := range map[string]map[string]string{
		"environment":  {"bucket": "PHOTO_IMAGES_BUCKET"},
		"dependencies": {"sharp": sharpVersion},
	} {
		raw, err := terraform.OutputJsonE(t, terraformOptions, output)
		if err != nil {
			t.Fatalf("Error reading the %s output: %s", output, err)
		}
		var got map[string]string
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatalf("Error decoding the %s output %q: %s", output, raw, err)
		}
		if !maps.Equal(got, want) {
			t.Errorf("Expected the %s output to be %v, got %q", output, want, raw)
		}
	}

	// 3. The generated target passes its own suite, which includes the adapter's spec. The target
	// doesn't depend on sharp: the spec resizes with a fake.
	out, err := util.RunTargetSuite(targetDir, "typescript")
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}
	if pkg := read(t, filepath.Join(targetDir, "package.json")); strings.Contains(pkg, "sharp") {
		t.Errorf("Expected the target not to depend on sharp, got:\n%s", pkg)
	}

	// 4. Idempotency: a second plan has no changes.
	util.AssertEmptyPlan(t, terraformOptions)

	// 5. Removing the kind turns the adapter back into a stub, removes its spec and nulls the
	// environment and dependencies.
	terraformOptions.Vars["with_kind"] = false
	_, err = terraform.ApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s without a kind: %s", useCase, err)
	}
	src = read(t, adapterFile)
	if strings.Contains(src, "createHmac") || strings.Contains(src, "sharpResize") || !strings.Contains(src, "extends UnimplementedImageResizer") {
		t.Errorf("Expected %s to be an unimplemented stub, got:\n%s", adapterFile, src)
	}
	if _, err := os.Stat(specFile); !os.IsNotExist(err) {
		t.Errorf("Expected %s to be removed, got %v", specFile, err)
	}
	// Terraform drops an output whose value is null.
	for _, output := range []string{"environment", "dependencies"} {
		if e, err := terraform.OutputJsonE(t, terraformOptions, output); err == nil || !strings.Contains(err.Error(), `Output "`+output+`" not found`) {
			t.Errorf("Expected a null %s without a kind, got %q (%v)", output, e, err)
		}
	}
	out, err = util.RunTargetSuite(targetDir, "typescript")
	if err != nil {
		t.Errorf("Target suite failed without a kind: %s\n%s", err, out)
	}
	util.AssertEmptyPlan(t, terraformOptions)

	// 6. Destroy leaves the target empty.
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

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Error reading %s: %s", path, err)
	}
	return string(b)
}

// sharpVersion is the version of sharp the kind depends on, internal/catalog's Sharp.
const sharpVersion = "0.35.6"
