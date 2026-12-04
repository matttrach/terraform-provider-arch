// Copyright matttrach 2026

package cognito_auth

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// driverJS calls the handler exported by the file in its first argument with each event in its
// second (a JSON array) and prints the responses as a JSON array.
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
	StatusCode int    `json:"statusCode"`
	Body       string `json:"body"`
}

// TestAdapterCognitoAuth applies the adapter_cognito_auth use-case to an empty target, checks the
// generated aws_cognito_auth adapter and its spec, drives the handler that requires a bearer token,
// then removes the auth and checks the handler serves anyone.
func TestAdapterCognitoAuth(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "adapter_cognito_auth"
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
		"with_auth":   true,
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}
	driver := filepath.Join(testDir, "drive.mjs")
	if err := os.WriteFile(driver, []byte(driverJS), 0o600); err != nil {
		t.Fatalf("Error writing %s: %s", driver, err)
	}

	adapterFile := filepath.Join(targetDir, "adapters", "MemberAuth.ts")
	specFile := filepath.Join(targetDir, "adapters", "MemberAuth.spec.ts")
	rootFile := filepath.Join(targetDir, "app", "Members.ts")

	// 1. The adapter verifies tokens with node:crypto, and the handler checks them.
	src := read(t, adapterFile)
	for _, want := range []string{
		"extends UnimplementedTokenVerifier",
		`import { createPublicKey, verify } from "node:crypto";`,
		"override async verify(token: string): Promise<Record<string, string> | undefined> {",
		`claims["token_use"] !== "id"`,
		"MEMBER_AUTH_USER_POOL_ID",
		"MEMBER_AUTH_CLIENT_ID",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Expected %s to contain %q, got:\n%s", adapterFile, want, src)
		}
	}
	if spec := read(t, specFile); !strings.Contains(spec, `describe("MemberAuth"`) {
		t.Errorf("Expected %s to describe MemberAuth, got:\n%s", specFile, spec)
	}
	root := read(t, rootFile)
	for _, want := range []string{`import { MemberAuth } from "../adapters/MemberAuth.ts";`, "await new MemberAuth().verify(token)"} {
		if !strings.Contains(root, want) {
			t.Errorf("Expected %s to contain %q, got:\n%s", rootFile, want, root)
		}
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
	if len(env) != 2 || env["user_pool_id"] != "MEMBER_AUTH_USER_POOL_ID" || env["client_id"] != "MEMBER_AUTH_CLIENT_ID" {
		t.Errorf("Expected the user pool and client variables, got %v", env)
	}

	// 3. The generated target passes its own suite, which includes the adapter's spec.
	out, err := util.RunTargetSuite(targetDir, "typescript")
	if err != nil {
		t.Errorf("Target suite failed: %s\n%s", err, out)
	}

	// 4. A request without a bearer token responds 401 before the use case runs.
	events := []map[string]any{
		{"body": `{"name":"Ann"}`},
		{"body": `{"name":"Ann"}`, "headers": map[string]string{"authorization": "Basic YW5uOnB3"}},
	}
	for i, got := range drive(t, targetDir, driver, rootFile, events) {
		if got.StatusCode != 401 || !strings.Contains(got.Body, `"kind":"unauthorized"`) {
			t.Errorf("Expected request %d to respond 401 unauthorized, got %+v", i, got)
		}
	}

	// 5. Idempotency: a second plan has no changes.
	util.AssertEmptyPlan(t, terraformOptions)

	// 6. Without auth, the handler serves anyone.
	terraformOptions.Vars["with_auth"] = false
	_, err = terraform.ApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s without auth: %s", useCase, err)
	}
	root = read(t, rootFile)
	if strings.Contains(root, "MemberAuth") {
		t.Errorf("Expected %s not to use MemberAuth, got:\n%s", rootFile, root)
	}
	got := drive(t, targetDir, driver, rootFile, events[:1])
	if len(got) != 1 || got[0].StatusCode != 200 || got[0].Body != `{"message":"Hello, Ann"}` {
		t.Errorf("Expected 200 with a greeting, got %+v", got)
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
func drive(t *testing.T, dir, driver, file string, events []map[string]any) []response {
	t.Helper()
	b, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", driver, file, string(b))
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("Error driving %s: %s\n%s", file, err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var responses []response
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &responses); err != nil {
		t.Fatalf("Error decoding %q: %s", out, err)
	}
	return responses
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Error reading %s: %s", path, err)
	}
	return string(b)
}
