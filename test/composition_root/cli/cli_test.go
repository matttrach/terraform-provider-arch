// Copyright matttrach 2026

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestCompositionRootCLI applies the composition_root_cli use-case to an empty target, and runs the
// generated program.
func TestCompositionRootCLI(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "composition_root_cli"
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
		"with_entry":  true,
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
	mainSig := "export async function main(args: string[]): Promise<number>"

	// 1. The composition root has a main, guarded so that importing the file doesn't run it.
	src := read(t, rootFile)
	for _, want := range []string{mainSig, "if (import.meta.main)"} {
		if !strings.Contains(src, want) {
			t.Errorf("Expected %s to contain %q, got:\n%s", rootFile, want, src)
		}
	}

	// 2. The program runs Greet: the input is the first argument, or stdin, and failures print
	// the error's kind to stderr with exit code 1.
	cases := []struct {
		name     string
		args     []string
		stdin    string
		code     int
		stdout   map[string]string
		stderrOf string
	}{
		{name: "argument", args: []string{`{"name":"Ann"}`}, stdout: map[string]string{"message": "Hello, Ann"}},
		{name: "stdin", stdin: `{"name":"Bo"}`, stdout: map[string]string{"message": "Hello, Bo"}},
		{name: "invariant", args: []string{`{"name":""}`}, code: 1, stderrOf: "invalid_input"},
		{name: "step", args: []string{`{"name":"nobody"}`}, code: 1, stderrOf: "forbidden"},
		{name: "not json", args: []string{`name=Ann`}, code: 1, stderrOf: "invalid_input"},
	}
	for _, tc := range cases {
		stdout, stderr, code := runProgram(t, targetDir, tc.stdin, tc.args...)
		if code != tc.code {
			t.Errorf("%s: expected exit code %d, got %d (stdout %q, stderr %q)", tc.name, tc.code, code, stdout, stderr)
			continue
		}
		if tc.stdout != nil {
			var got map[string]string
			if err := json.Unmarshal([]byte(stdout), &got); err != nil || got["message"] != tc.stdout["message"] {
				t.Errorf("%s: expected stdout %v, got %q (%v)", tc.name, tc.stdout, stdout, err)
			}
		}
		if tc.stderrOf != "" {
			var got struct {
				Kind    string `json:"kind"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal([]byte(stderr), &got); err != nil || got.Kind != tc.stderrOf || got.Message == "" {
				t.Errorf("%s: expected an error of kind %q on stderr, got %q (%v)", tc.name, tc.stderrOf, stderr, err)
			}
		}
	}

	// 3. The bundle attribute's command bundles the program into one ES module that plain node
	// runs, without TypeScript support or the target's other files.
	raw, err := terraform.OutputJsonE(t, terraformOptions, "bundle")
	if err != nil {
		t.Fatalf("Error reading the bundle output: %s", err)
	}
	var bundle map[string]*string
	if err := json.Unmarshal([]byte(raw), &bundle); err != nil {
		t.Fatalf("Error decoding the bundle output %q: %s", raw, err)
	}
	if bundle["handler"] != nil || bundle["out_file"] == nil || *bundle["out_file"] != "dist/Hello/index.mjs" || bundle["command"] == nil {
		t.Fatalf("Expected a cli bundle of dist/Hello/index.mjs without a handler, got %s", raw)
	}
	shell, flag := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, flag = "cmd", "/c"
	}
	cmd := exec.Command(shell, flag, *bundle["command"])
	cmd.Dir = targetDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Error running the bundle command %q: %s\n%s", *bundle["command"], err, out)
	}
	alone := t.TempDir()
	bundled := filepath.Join(alone, "catalog.mjs")
	if b, err := os.ReadFile(filepath.Join(targetDir, filepath.FromSlash(*bundle["out_file"]))); err != nil {
		t.Fatalf("Error reading the bundle: %s", err)
	} else if err := os.WriteFile(bundled, b, 0o644); err != nil {
		t.Fatalf("Error copying the bundle: %s", err)
	}
	stdout, stderr, code := run(t, alone, "", append([]string{bundled}, `{"name":"Ann"}`)...)
	var got map[string]string
	if code != 0 || json.Unmarshal([]byte(stdout), &got) != nil || got["message"] != "Hello, Ann" {
		t.Errorf("Expected the bundle to print Hello, Ann, got exit code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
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
	rootID, err := terraform.OutputE(t, terraformOptions, "composition_root_id")
	if err != nil {
		t.Fatalf("Error reading composition_root_id: %s", err)
	}
	if want := "app/Hello.ts#Hello"; rootID != want {
		t.Errorf("Expected composition_root_id %q, got %q", want, rootID)
	}

	// 6. Dropping the entry removes main and its guard, and the target still passes its suite.
	terraformOptions.Vars["with_entry"] = false
	_, err = terraform.ApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s without the entry: %s", useCase, err)
	}
	src = read(t, rootFile)
	for _, gone := range []string{"function main", "import.meta.main"} {
		if strings.Contains(src, gone) {
			t.Errorf("Expected %s not to contain %q, got:\n%s", rootFile, gone, src)
		}
	}
	out, err = util.RunTargetSuite(targetDir, "typescript")
	if err != nil {
		t.Errorf("Target suite failed without the entry: %s\n%s", err, out)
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

// runProgram runs app/Hello.ts with node in dir, and returns its trimmed stdout, stderr and exit code.
func runProgram(t *testing.T, dir, stdin string, args ...string) (string, string, int) {
	t.Helper()
	return run(t, dir, stdin, append([]string{"--experimental-transform-types", "--no-warnings", filepath.Join("app", "Hello.ts")}, args...)...)
}

// run runs node with args in dir, and returns its trimmed stdout, stderr and exit code.
func run(t *testing.T, dir, stdin string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command("node", args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("Error running node: %s", err)
		}
		code = exitErr.ExitCode()
	}
	return strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()), code
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Error reading %s: %s", path, err)
	}
	return string(b)
}
