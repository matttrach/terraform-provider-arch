// Copyright matttrach 2026

package test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/gruntwork-io/terratest/modules/git"
	"github.com/gruntwork-io/terratest/modules/random"
	"github.com/gruntwork-io/terratest/modules/terraform"
)

func Setup(t *testing.T, id string, testDirectory string) error {
	return createTestDirectories(t, testDirectory, id)
}

func TearDown(t *testing.T, testDirectory string, options *terraform.Options) {
	directoryExists := true
	_, err := os.Stat(testDirectory)
	if err != nil {
		if os.IsNotExist(err) {
			directoryExists = false
		}
	}
	if directoryExists {
		if options.TerraformDir != "" {
			_, err := terraform.DestroyE(t, options)
			if err != nil {
				t.Logf("Failed to destroy: %v", err)
			}
		}
		err = os.RemoveAll(testDirectory)
		if err != nil {
			t.Logf("Failed to delete test data directory: %v", err)
		}
	}
	exampleDir := options.TerraformDir
	if exampleDir != "" {
		_ = os.Remove(filepath.Join(exampleDir, ".terraform.lock.hcl"))
	}
}

func GetRetryableTerraformErrors() map[string]string {
	retryableTerraformErrors := map[string]string{
		// The reason is unknown, but eventually these succeed after a few retries.
		".*unable to verify signature.*":             "Failed due to transient network error.",
		".*unable to verify checksum.*":              "Failed due to transient network error.",
		".*no provider exists with the given name.*": "Failed due to transient network error.",
		".*registry service is unreachable.*":        "Failed due to transient network error.",
		".*connection reset by peer.*":               "Failed due to transient network error.",
		".*TLS handshake timeout.*":                  "Failed due to transient network error.",
		".*http2: client connection lost.*":          "Failed due to transient network error.",
	}
	return retryableTerraformErrors
}

// GetTerraformOptions builds the options every acceptance test uses: the use-case in
// examples/use-cases/<useCase> is applied with isolated state and data under testDir,
// and the provider is loaded from ./bin through test/.terraformrc dev overrides.
// `terraform init` skips dev-overridden providers, so the unpublished matttrach/arch
// never has to be resolved from the registry.
func GetTerraformOptions(t *testing.T, repoRoot string, useCase string, testDir string, vars map[string]interface{}) *terraform.Options {
	return terraform.WithDefaultRetryableErrors(t, &terraform.Options{
		TerraformDir: filepath.Join(repoRoot, "examples", "use-cases", useCase),
		Vars:         vars,
		BackendConfig: map[string]interface{}{
			"path": filepath.Join(testDir, "tfstate"),
		},
		EnvVars: map[string]string{
			"TF_DATA_DIR":         testDir,
			"TF_CLI_CONFIG_FILE":  filepath.Join(repoRoot, "test", ".terraformrc"),
			"TF_IN_AUTOMATION":    "1",
			"TF_CLI_ARGS_init":    "-no-color",
			"TF_CLI_ARGS_plan":    "-no-color",
			"TF_CLI_ARGS_apply":   "-no-color",
			"TF_CLI_ARGS_destroy": "-no-color",
			"TF_CLI_ARGS_output":  "-no-color",
		},
		RetryableTerraformErrors: GetRetryableTerraformErrors(),
		NoColor:                  true,
	})
}

func createTestDirectories(t *testing.T, testDirectory string, id string) error {
	gwd, err := GetRepoRoot(t)
	if err != nil {
		return err
	}
	fwd, err := filepath.Abs(gwd)
	if err != nil {
		return err
	}
	paths := []string{
		filepath.Join(fwd, testDirectory),
		filepath.Join(fwd, testDirectory, id),
	}
	for _, path := range paths {
		err = os.Mkdir(path, 0755)
		if err != nil && !os.IsExist(err) {
			return err
		}
	}
	return nil
}

// CopyFixture copies the seed target repository test/fixtures/<fixture> to dest.
// dest must not exist yet.
func CopyFixture(repoRoot string, fixture string, dest string) error {
	src := filepath.Join(repoRoot, "test", "fixtures", fixture)
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("fixture %s: %w", fixture, err)
	}
	return os.CopyFS(dest, os.DirFS(src))
}

// RunTargetSuite runs the target repository's own test suite, the same way the
// provider's staging verification does: `npm test` for typescript, `go test ./...` otherwise.
func RunTargetSuite(targetDir string, language string) (string, error) {
	var cmd *exec.Cmd
	if language == "typescript" {
		cmd = exec.Command("npm", "test")
	} else {
		cmd = exec.Command("go", "test", "./...")
	}
	cmd.Dir = targetDir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func GetID() string {
	id := os.Getenv("IDENTIFIER")
	if id == "" {
		id = random.UniqueId()
	}
	id += "-" + random.UniqueId()
	return id
}

// GetOwner is unused by the local tests; it is kept for tagging cloud resources in the relay tier.
func GetOwner() string {
	owner := os.Getenv("OWNER")
	if owner == "" {
		owner = "terraform-ci"
	}
	return owner
}

func GetRepoRoot(t *testing.T) (string, error) {
	if root := os.Getenv("REPO_ROOT"); root != "" {
		return filepath.Abs(root)
	}
	return filepath.Abs(git.GetRepoRoot(t))
}

func CheckFileExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return true, err
	}
	return true, nil
}
