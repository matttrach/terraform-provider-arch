// Copyright matttrach 2026

package s3_presigned_upload

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// driverJS imports the module in its first argument and prints what its attributes function
// returns for the environment in its second argument (JSON).
const driverJS = `import { pathToFileURL } from "node:url";
const [file, env] = process.argv.slice(2);
const { attributes } = await import(pathToFileURL(file).href);
console.log(JSON.stringify(attributes(JSON.parse(env))));
`

// TestAdapterS3PresignedUpload applies the adapter_s3_presigned_upload use-case to an empty
// target, checks the upload adapter it generates and the page that sends photos with it, bundles
// the page for browsers, runs the target's suite (which includes the adapter's offline spec), then
// changes the adapter's timeout.
func TestAdapterS3PresignedUpload(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "adapter_s3_presigned_upload"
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
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	// 1. The adapter implements the port with fetch alone, without Node's modules, under the
	// default timeout; it has a spec; and the page constructs both adapters with the environment.
	adapterFile := filepath.Join(targetDir, "adapters", "OriginalsSender.ts")
	src := read(t, adapterFile)
	for _, want := range []string{
		"extends UnimplementedPhotoSender",
		"override async send(token: string, fileName: string, contentType: string, fileUrl: string): Promise<string | undefined> {",
		"AbortSignal.timeout(120000)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Expected %s to contain %q, got:\n%s", adapterFile, want, src)
		}
	}
	if strings.Contains(src, `"node:`) {
		t.Errorf("Expected %s not to import Node's modules, got:\n%s", adapterFile, src)
	}
	specFile := filepath.Join(targetDir, "adapters", "OriginalsSender.spec.ts")
	if s := read(t, specFile); !strings.Contains(s, `describe("OriginalsSender"`) {
		t.Errorf("Expected %s to test OriginalsSender, got:\n%s", specFile, s)
	}
	rootFile := filepath.Join(targetDir, "app", "UploadPage.ts")
	root := read(t, rootFile)
	for _, want := range []string{"new OriginalsSender(env)", "new UploaderSrp(env)"} {
		if !strings.Contains(root, want) {
			t.Errorf("Expected %s to contain %q, got:\n%s", rootFile, want, root)
		}
	}

	// 2. The environment output names the variables both adapters read.
	raw, err := terraform.OutputJsonE(t, terraformOptions, "environment")
	if err != nil {
		t.Fatalf("Error reading the environment output: %s", err)
	}
	var environment map[string]string
	if err := json.Unmarshal([]byte(raw), &environment); err != nil ||
		len(environment) != 3 ||
		environment["user_pool_id"] != "UPLOADER_SRP_USER_POOL_ID" ||
		environment["client_id"] != "UPLOADER_SRP_CLIENT_ID" ||
		environment["signer_url"] != "ORIGINALS_SENDER_SIGNER_URL" {
		t.Fatalf("Expected the environment output {user_pool_id = UPLOADER_SRP_USER_POOL_ID, client_id = UPLOADER_SRP_CLIENT_ID, signer_url = ORIGINALS_SENDER_SIGNER_URL}, got %s (%v)", raw, err)
	}

	// 3. The page bundles for browsers without Node's modules, and its attributes carry the
	// variables both adapters read and nothing else.
	bundle := outputBundle(t, terraformOptions)
	shell, flag := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, flag = "cmd", "/c"
	}
	cmd := exec.Command(shell, flag, bundle["command"])
	cmd.Dir = targetDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Error running the bundle command %q: %s\n%s", bundle["command"], err, out)
	}
	outFile := filepath.Join(targetDir, filepath.FromSlash(bundle["out_file"]))
	if s := read(t, outFile); strings.Contains(s, `"node:`) {
		t.Errorf("Expected %s not to import Node's modules", outFile)
	}
	driver := filepath.Join(testDir, "drive.mjs")
	if err := os.WriteFile(driver, []byte(driverJS), 0o600); err != nil {
		t.Fatalf("Error writing %s: %s", driver, err)
	}
	env, err := json.Marshal(map[string]string{
		"UPLOADER_SRP_USER_POOL_ID":   "us-west-2_TestPool1",
		"UPLOADER_SRP_CLIENT_ID":      "client-1",
		"ORIGINALS_SENDER_SIGNER_URL": "https://signer.example.com/",
		"SECRET":                      "not for browsers",
	})
	if err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("node", driver, outFile, string(env))
	cmd.Dir = targetDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("Error driving %s: %s\n%s", outFile, err, stderr.String())
	}
	var attrs map[string]string
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &attrs); err != nil {
		t.Fatalf("Error decoding the attributes %q: %s", stdout.String(), err)
	}
	wantAttrs := map[string]string{
		"data-arch-root":                       "UploadPage",
		"data-env-uploader_srp_user_pool_id":   "us-west-2_TestPool1",
		"data-env-uploader_srp_client_id":      "client-1",
		"data-env-originals_sender_signer_url": "https://signer.example.com/",
	}
	if len(attrs) != len(wantAttrs) {
		t.Errorf("Expected the attributes %v, got %v", wantAttrs, attrs)
	}
	for k, v := range wantAttrs {
		if attrs[k] != v {
			t.Errorf("Expected the attribute %s=%q, got %v", k, v, attrs)
		}
	}
	// dist/ isn't managed by Terraform.
	if err := os.RemoveAll(filepath.Join(targetDir, "dist")); err != nil {
		t.Fatalf("Error removing dist: %s", err)
	}

	// 4. The generated target passes its own suite, including the adapter's spec.
	out, err := util.RunTargetSuite(targetDir, "typescript")
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}

	// 5. Idempotency: a second plan has no changes.
	util.AssertEmptyPlan(t, terraformOptions)

	// 6. A different timeout_ms changes the adapter's deadline, and the suite still passes.
	terraformOptions.Vars["timeout_ms"] = 5000
	_, err = terraform.ApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s with timeout_ms = 5000: %s", useCase, err)
	}
	if s := read(t, adapterFile); !strings.Contains(s, "AbortSignal.timeout(5000)") || strings.Contains(s, "AbortSignal.timeout(120000)") {
		t.Errorf("Expected %s to time out after 5000 ms, got:\n%s", adapterFile, s)
	}
	out, err = util.RunTargetSuite(targetDir, "typescript")
	if err != nil {
		t.Errorf("Target suite failed with timeout_ms = 5000: %s\n%s", err, out)
	}
	util.AssertEmptyPlan(t, terraformOptions)

	// 7. Destroy leaves the target empty.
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

// outputBundle reads the bundle output. A null handler reads as "".
func outputBundle(t *testing.T, options *terraform.Options) map[string]string {
	t.Helper()
	raw, err := terraform.OutputJsonE(t, options, "bundle")
	if err != nil {
		t.Fatalf("Error reading the bundle output: %s", err)
	}
	var bundle map[string]*string
	if err := json.Unmarshal([]byte(raw), &bundle); err != nil {
		t.Fatalf("Error decoding the bundle output %q: %s", raw, err)
	}
	out := map[string]string{}
	for k, v := range bundle {
		if v != nil {
			out[k] = *v
		}
	}
	return out
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Error reading %s: %s", path, err)
	}
	return string(b)
}
