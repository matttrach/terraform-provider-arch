// Copyright matttrach 2026

package lambda_http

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

// driverJS calls the handler exported by the file in its first argument with each event in its
// second argument (a JSON array), and prints the responses as a JSON array on its last line.
const driverJS = `import { pathToFileURL } from "node:url";
const [file, events] = process.argv.slice(2);
const { handler } = await import(pathToFileURL(file).href);
const responses = [];
for (const event of JSON.parse(events)) {
    responses.push(await handler(event));
}
console.log(JSON.stringify(responses));
`

type response struct {
	StatusCode int               `json:"statusCode"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
}

// TestCompositionRootLambdaHTTP applies the composition_root_lambda_http use-case to an empty
// target, drives the generated handler, bundles it with the bundle attribute's command and drives
// the bundle with plain node.
func TestCompositionRootLambdaHTTP(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "composition_root_lambda_http"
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
		"entry_kind":  "lambda_http",
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	rootFile := filepath.Join(targetDir, "app", "Hello.ts")
	driver := filepath.Join(testDir, "drive.mjs")
	if err := os.WriteFile(driver, []byte(driverJS), 0o600); err != nil {
		t.Fatalf("Error writing %s: %s", driver, err)
	}

	// 1. The composition root exports a handler, and no cli entry.
	src := read(t, rootFile)
	if !strings.Contains(src, "export async function handler(event: {") || strings.Contains(src, "import.meta.main") {
		t.Errorf("Expected %s to export handler and no main, got:\n%s", rootFile, src)
	}

	// 2. The handler runs Greet: the input is the body or the query string, and failures respond
	// with the status of their kind.
	events := []map[string]any{
		{"body": `{"name":"Ann"}`},
		{"queryStringParameters": map[string]string{"name": "Bo"}},
		{"body": `{"name":""}`},
		{"body": `{"name":"nobody"}`},
		{"body": `name=Ann`},
	}
	wantStatuses := []int{200, 200, 400, 403, 400}
	wantBodies := []string{`{"message":"Hello, Ann"}`, `{"message":"Hello, Bo"}`, `"kind":"invalid_input"`, `{"kind":"forbidden","message":"there is nobody to greet"}`, `the request body is not JSON`}
	check := func(label string, got []response) {
		t.Helper()
		if len(got) != len(events) {
			t.Fatalf("%s: expected %d responses, got %+v", label, len(events), got)
		}
		for i, r := range got {
			if r.StatusCode != wantStatuses[i] || !strings.Contains(r.Body, wantBodies[i]) || r.Headers["content-type"] != "application/json" {
				t.Errorf("%s: event %v: expected status %d and a JSON body containing %q, got %+v", label, events[i], wantStatuses[i], wantBodies[i], r)
			}
		}
	}
	check("handler", drive(t, targetDir, []string{"--experimental-transform-types", "--no-warnings"}, driver, rootFile, events))

	// 3. The bundle attribute's command bundles the handler into one ES module that plain node
	// runs, without TypeScript support.
	bundle := outputBundle(t, terraformOptions)
	want := map[string]string{
		"entry_point": "app/Hello.ts",
		"out_file":    "dist/Hello/index.mjs",
		"handler":     "index.handler",
	}
	for k, v := range want {
		if bundle[k] != v {
			t.Errorf("Expected bundle.%s %q, got %q", k, v, bundle[k])
		}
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
	check("bundle", drive(t, targetDir, nil, driver, outFile, events))
	// dist/ isn't managed by Terraform.
	if err := os.RemoveAll(filepath.Join(targetDir, "dist")); err != nil {
		t.Fatalf("Error removing dist: %s", err)
	}

	// 4. The generated target passes its own suite, which imports the composition root.
	out, err := util.RunTargetSuite(targetDir, "typescript")
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}

	// 5. Idempotency: a second plan has no changes.
	util.AssertEmptyPlan(t, terraformOptions)

	// 6. Changing the kind to cli replaces handler with main, and the bundle with null.
	terraformOptions.Vars["entry_kind"] = "cli"
	_, err = terraform.ApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s with a cli entry: %s", useCase, err)
	}
	src = read(t, rootFile)
	if strings.Contains(src, "function handler") || !strings.Contains(src, "export async function main(") {
		t.Errorf("Expected %s to have main instead of handler, got:\n%s", rootFile, src)
	}
	// Terraform drops an output whose value is null.
	if b, err := terraform.OutputJsonE(t, terraformOptions, "bundle"); err == nil || !strings.Contains(err.Error(), `Output "bundle" not found`) {
		t.Errorf("Expected a null bundle for a cli entry, got %q (%v)", b, err)
	}
	out, err = util.RunTargetSuite(targetDir, "typescript")
	if err != nil {
		t.Errorf("Target suite failed with a cli entry: %s\n%s", err, out)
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

// drive runs the driver with node in dir, calling the handler of file with events.
func drive(t *testing.T, dir string, nodeFlags []string, driver, file string, events []map[string]any) []response {
	t.Helper()
	b, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	args := append(append([]string{}, nodeFlags...), driver, file, string(b))
	cmd := exec.Command("node", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("Error driving %s: %s\n%s", file, err, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	var got []response
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &got); err != nil {
		t.Fatalf("Error decoding the responses %q: %s", stdout.String(), err)
	}
	return got
}

// outputBundle reads the bundle output.
func outputBundle(t *testing.T, options *terraform.Options) map[string]string {
	t.Helper()
	raw, err := terraform.OutputJsonE(t, options, "bundle")
	if err != nil {
		t.Fatalf("Error reading the bundle output: %s", err)
	}
	var bundle map[string]string
	if err := json.Unmarshal([]byte(raw), &bundle); err != nil {
		t.Fatalf("Error decoding the bundle output %q: %s", raw, err)
	}
	return bundle
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Error reading %s: %s", path, err)
	}
	return string(b)
}
