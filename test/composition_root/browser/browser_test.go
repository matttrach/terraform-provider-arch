// Copyright matttrach 2026

package browser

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

// TestCompositionRootBrowser applies the composition_root_browser use-case to an empty target,
// checks the page its browser entry generates, bundles the page for browsers, and checks that the
// bundle's attributes function runs in Node.
func TestCompositionRootBrowser(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "composition_root_browser"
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

	// 1. The page references the DOM library, mounts with the environment it reads, signs in
	// with the hand-written Uploader, and has a spec.
	rootFile := filepath.Join(targetDir, "app", "UploadPage.ts")
	src := read(t, rootFile)
	for _, want := range []string{
		`/// <reference lib="dom" />`,
		"export function attributes(",
		"export function mount(",
		"export function reduce(",
		"export async function run(",
		"new PhotoApi(env)",
		"const signIn = new Uploader();",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Expected %s to contain %q, got:\n%s", rootFile, want, src)
		}
	}
	if strings.Contains(src, "process.env") {
		t.Errorf("Expected %s not to read process.env, got:\n%s", rootFile, src)
	}
	specFile := filepath.Join(targetDir, "app", "UploadPage.spec.ts")
	if s := read(t, specFile); !strings.Contains(s, `import { reduce, run } from "./UploadPage.ts";`) || !strings.Contains(s, `describe("UploadPage"`) {
		t.Errorf("Expected %s to test the page's reduce and run, got:\n%s", specFile, s)
	}

	// 2. The environment output names the variable the adapter reads the base URL from.
	raw, err := terraform.OutputJsonE(t, terraformOptions, "environment")
	if err != nil {
		t.Fatalf("Error reading the environment output: %s", err)
	}
	var environment map[string]string
	if err := json.Unmarshal([]byte(raw), &environment); err != nil || environment["base_url"] != "PHOTO_API_BASE_URL" {
		t.Fatalf("Expected the environment output {base_url = PHOTO_API_BASE_URL}, got %s (%v)", raw, err)
	}

	// 3. The bundle attribute's command bundles the page into one browser ES module, without
	// Node's modules, and with no handler.
	bundle := outputBundle(t, terraformOptions)
	if bundle["out_file"] != "dist/UploadPage/UploadPage.mjs" || bundle["handler"] != "" {
		t.Errorf("Expected the bundle of dist/UploadPage/UploadPage.mjs with no handler, got %v", bundle)
	}
	if !strings.Contains(bundle["command"], "--platform=browser") {
		t.Errorf("Expected the bundle command to target browsers, got %q", bundle["command"])
	}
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

	// 4. attributes runs in Node, where the page is built, and carries the variables the
	// adapters read, and only those.
	driver := filepath.Join(testDir, "drive.mjs")
	if err := os.WriteFile(driver, []byte(driverJS), 0o600); err != nil {
		t.Fatalf("Error writing %s: %s", driver, err)
	}
	env, err := json.Marshal(map[string]string{
		"PHOTO_API_BASE_URL": "https://api.example.com",
		"SECRET":             "not for browsers",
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
		"data-arch-root":              "UploadPage",
		"data-env-photo_api_base_url": "https://api.example.com",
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

	// 5. The generated target passes its own suite, including the page's spec.
	out, err := util.RunTargetSuite(targetDir, "typescript")
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}

	// 6. Idempotency: a second plan has no changes.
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
