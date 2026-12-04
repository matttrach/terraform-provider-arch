// Copyright matttrach 2026

package http_json

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestAdapterHTTPJSON applies the adapter_http_json use-case to an empty target, checks the
// generated http_json adapter and its spec, then removes the kind and checks the adapter goes back
// to an unimplemented stub without a spec.
func TestAdapterHTTPJSON(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "adapter_http_json"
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

	adapterFile := filepath.Join(targetDir, "adapters", "WeatherApi.ts")
	specFile := filepath.Join(targetDir, "adapters", "WeatherApi.spec.ts")

	// 1. The adapter implements the kind's methods with fetch and the configured timeout, and
	// leaves the rest of the port unimplemented.
	src := read(t, adapterFile)
	for _, want := range []string{
		"extends UnimplementedWeatherClient",
		"override async get(",
		"override async post(",
		"AbortSignal.timeout(5000)",
		"WEATHER_API_BASE_URL",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("Expected %s to contain %q, got:\n%s", adapterFile, want, src)
		}
	}
	if strings.Contains(src, "forecast(") {
		t.Errorf("Expected %s to leave forecast unimplemented, got:\n%s", adapterFile, src)
	}
	if spec := read(t, specFile); !strings.Contains(spec, `describe("WeatherApi"`) {
		t.Errorf("Expected %s to describe WeatherApi, got:\n%s", specFile, spec)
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
	if len(env) != 1 || env["base_url"] != "WEATHER_API_BASE_URL" {
		t.Errorf(`Expected environment {"base_url":"WEATHER_API_BASE_URL"}, got %v`, env)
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
	if strings.Contains(src, "fetch") || !strings.Contains(src, "extends UnimplementedWeatherClient") {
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
