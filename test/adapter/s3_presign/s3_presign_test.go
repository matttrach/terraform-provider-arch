// Copyright matttrach 2026

package s3_presign

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestAdapterS3Presign applies the adapter_s3_presign use-case to an empty target, checks the
// generated aws_s3_presign adapter and its spec, then removes the kind and checks the adapter goes back
// to an unimplemented stub without a spec.
func TestAdapterS3Presign(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "adapter_s3_presign"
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

	adapterFile := filepath.Join(targetDir, "adapters", "OriginalsUpload.ts")
	specFile := filepath.Join(targetDir, "adapters", "OriginalsUpload.spec.ts")

	// 1. The adapter implements the kind's methods with node:crypto and the configured policy.
	src := read(t, adapterFile)
	for _, want := range []string{
		"extends UnimplementedUploadSigner",
		`import { createHmac } from "node:crypto";`,
		"override async postUrl(",
		"override async presignPost(",
		`["image/jpeg"].includes(contentType)`,
		`["content-length-range", 1, 26214400]`,
		"now.getTime() + 300 * 1000",
		`fields["key"] = "uploads/" +`,
		"ORIGINALS_UPLOAD_BUCKET",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Expected %s to contain %q, got:\n%s", adapterFile, want, src)
		}
	}
	if spec := read(t, specFile); !strings.Contains(spec, `describe("OriginalsUpload"`) {
		t.Errorf("Expected %s to describe OriginalsUpload, got:\n%s", specFile, spec)
	}

	// 2. The environment output names the variables the adapter reads.
	raw, err := terraform.OutputJsonE(t, terraformOptions, "environment")
	if err != nil {
		t.Fatalf("Error reading the environment output: %s", err)
	}
	var env map[string]string
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatalf("Error decoding the environment output %q: %s", raw, err)
	}
	if len(env) != 1 || env["bucket"] != "ORIGINALS_UPLOAD_BUCKET" {
		t.Errorf(`Expected environment {"bucket":"ORIGINALS_UPLOAD_BUCKET"}, got %v`, env)
	}

	// 3. The generated target passes its own suite, which includes the adapter's spec.
	out, err := util.RunTargetSuite(targetDir, "typescript")
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}

	// 4. Idempotency: a second plan has no changes.
	util.AssertEmptyPlan(t, terraformOptions)

	// 5. Removing the kind turns the adapter back into a stub, removes its spec and nulls the
	// environment.
	terraformOptions.Vars["with_kind"] = false
	_, err = terraform.ApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s without a kind: %s", useCase, err)
	}
	src = read(t, adapterFile)
	if strings.Contains(src, "createHmac") || !strings.Contains(src, "extends UnimplementedUploadSigner") {
		t.Errorf("Expected %s to be an unimplemented stub, got:\n%s", adapterFile, src)
	}
	if _, err := os.Stat(specFile); !os.IsNotExist(err) {
		t.Errorf("Expected %s to be removed, got %v", specFile, err)
	}
	// Terraform drops an output whose value is null.
	if e, err := terraform.OutputJsonE(t, terraformOptions, "environment"); err == nil || !strings.Contains(err.Error(), `Output "environment" not found`) {
		t.Errorf("Expected a null environment without a kind, got %q (%v)", e, err)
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
