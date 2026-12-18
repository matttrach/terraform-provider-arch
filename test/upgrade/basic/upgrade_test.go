// Copyright matttrach 2026

package basic

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// baseline is the release whose state the current build must take over. Set ARCH_UPGRADE_FROM
// to test another release.
const baseline = "0.20.0"

const releases = "https://github.com/matttrach/terraform-provider-arch"

// TestUpgrade applies use-cases with the baseline release, using that release's own examples,
// then switches to the current build. The current build must upgrade the state, plan no changes
// (upgrading doesn't rewrite code by itself) and destroy what the old release created. Together
// the use-cases cover every resource that generates code, plus arch_project.
func TestUpgrade(t *testing.T) {
	t.Parallel()

	version := os.Getenv("ARCH_UPGRADE_FROM")
	if version == "" {
		version = baseline
	}
	repoRoot, err := util.GetRepoRoot(t)
	if err != nil {
		t.Fatalf("Error getting git root directory: %v", err)
	}
	// The baseline's source and binary are shared by the use-cases, and removed after them.
	shared := filepath.Join(repoRoot, "test", "data", "upgrade-"+util.GetID())
	t.Cleanup(func() { _ = os.RemoveAll(shared) })
	oldSrc := filepath.Join(shared, "src")
	oldBin := filepath.Join(shared, "bin")
	if err := downloadSource(version, oldSrc); err != nil {
		t.Fatalf("Error downloading the v%s source: %s", version, err)
	}
	if err := downloadProvider(version, oldBin); err != nil {
		t.Fatalf("Error downloading the v%s provider: %s", version, err)
	}

	testCases := []struct {
		useCase string
		fixture string // copied to the target first; empty when the use-case scaffolds it
		vars    map[string]interface{}
	}{
		// arch_port, arch_adapter, arch_use_case and arch_composition_root, in Go.
		{"composition_root_basic", "go_target", map[string]interface{}{"language": "go"}},
		// arch_project and arch_entity, and a use case with steps.
		{"use_case_steps", "", map[string]interface{}{"language": "go", "with_steps": true}},
		// An adapter kind.
		{"adapter_http_json", "", map[string]interface{}{"with_kind": true}},
		// An entry kind.
		{"composition_root_lambda_http", "", map[string]interface{}{"entry_kind": "lambda_http"}},
		// arch_presenter.
		{"presenter_site", "", map[string]interface{}{"with_source": true}},
	}
	t.Run("from v"+version, func(t *testing.T) {
		for _, tc := range testCases {
			t.Run(tc.useCase, func(t *testing.T) {
				t.Parallel()
				runUpgrade(t, repoRoot, oldSrc, oldBin, version, tc.useCase, tc.fixture, tc.vars)
			})
		}
	})
}

func runUpgrade(t *testing.T, repoRoot, oldSrc, oldBin, version, useCase, fixture string, vars map[string]interface{}) {
	id := util.GetID()
	testDir := filepath.Join(repoRoot, "test", "data", id)
	targetDir := filepath.Join(testDir, "target")

	if err := util.Setup(t, id, "test/data"); err != nil {
		util.TearDown(t, testDir, &terraform.Options{})
		t.Fatalf("Error creating test data directories: %s", err)
	}
	if fixture != "" {
		if err := util.CopyFixture(oldSrc, fixture, targetDir); err != nil {
			util.TearDown(t, testDir, &terraform.Options{})
			t.Fatalf("Error copying fixture: %s", err)
		}
	}
	oldConfig := filepath.Join(testDir, "old.terraformrc")
	newConfig := filepath.Join(testDir, "new.terraformrc")
	if err := writeCLIConfig(oldConfig, oldBin); err != nil {
		t.Fatalf("Error writing %s: %s", oldConfig, err)
	}
	if err := writeCLIConfig(newConfig, filepath.Join(repoRoot, "bin")); err != nil {
		t.Fatalf("Error writing %s: %s", newConfig, err)
	}

	all := map[string]interface{}{"target_path": targetDir}
	for k, v := range vars {
		all[k] = v
	}
	// The baseline's own examples: the current ones may use attributes it doesn't have.
	options := util.GetTerraformOptions(t, oldSrc, useCase, testDir, all)
	options.EnvVars["TF_CLI_CONFIG_FILE"] = oldConfig
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, options)
	}()

	// 1. The baseline release applies its own example.
	if _, err := terraform.InitAndApplyE(t, options); err != nil {
		t.Fatalf("Error applying %s with v%s: %s", useCase, version, err)
	}

	// 2. The current build takes over the state and plans no changes. When a breaking change since
	// the baseline needs the configuration changed, the example is changed the way a user
	// upgrading would, and the current build applies that change first.
	options.EnvVars["TF_CLI_CONFIG_FILE"] = newConfig
	changed, err := migrate(options.TerraformDir)
	if err != nil {
		t.Fatalf("Error migrating %s: %s", useCase, err)
	}
	if changed {
		if _, err := terraform.ApplyE(t, options); err != nil {
			t.Fatalf("Error applying the migrated %s with the current build: %s", useCase, err)
		}
	}
	util.AssertEmptyPlan(t, options)

	// 3. The current build destroys what the baseline created.
	if _, err := terraform.DestroyE(t, options); err != nil {
		t.Errorf("Error destroying %s with the current build: %s", useCase, err)
	}
}

// migrate makes the configuration changes that breaking releases need in the .tf files of dir,
// and reports whether it changed any. Since 0.22.0, arch_use_case requires security_policy,
// which turns on its spec_lock_id check, so a use case passes the behavior spec's
// security_policy, contract and invariants as they are (see addSpec).
func migrate(dir string) (bool, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.tf"))
	if err != nil {
		return false, err
	}
	changed := false
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			return false, err
		}
		migrated := addSpec(string(content))
		if migrated == string(content) {
			continue
		}
		if err := os.WriteFile(file, []byte(migrated), 0o600); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}

// specLockRef matches a use case's spec_lock_id taken from an arch_behavior_spec data source.
var specLockRef = regexp.MustCompile(`^\s*spec_lock_id\s*=\s*data\.arch_behavior_spec\.(\w+)\.spec_lock_id\s*$`)

// specAttributes are the attributes of the behavior spec that a use case passes as they are.
var specAttributes = []string{"security_policy", "contract", "invariants"}

// addSpec adds the spec attributes that an arch_use_case block doesn't set, from the data source
// its spec_lock_id comes from, after its spec_lock_id.
func addSpec(config string) string {
	lines := strings.Split(config, "\n")
	out := make([]string, 0, len(lines))
	inUseCase, insertAt, spec := false, -1, ""
	set := map[string]bool{}
	for _, line := range lines {
		out = append(out, line)
		if strings.HasPrefix(line, `resource "arch_use_case"`) {
			inUseCase, insertAt, spec, set = true, -1, "", map[string]bool{}
			continue
		}
		if !inUseCase {
			continue
		}
		if m := specLockRef.FindStringSubmatch(line); m != nil {
			insertAt, spec = len(out), m[1]
		}
		if name, _, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			set[strings.TrimSpace(name)] = true
		}
		if line != "}" {
			continue
		}
		inUseCase = false
		if insertAt < 0 {
			continue
		}
		var added []string
		for _, attr := range specAttributes {
			if !set[attr] {
				added = append(added, "  "+attr+" = data.arch_behavior_spec."+spec+"."+attr)
			}
		}
		out = append(out[:insertAt], append(added, out[insertAt:]...)...)
	}
	return strings.Join(out, "\n")
}

// writeCLIConfig writes a Terraform CLI configuration that loads matttrach/arch from dir.
func writeCLIConfig(path, dir string) error {
	config := fmt.Sprintf(`provider_installation {
  dev_overrides {
    "matttrach/arch" = %q
  }
  direct {}
}
`, filepath.ToSlash(dir))
	return os.WriteFile(path, []byte(config), 0o600)
}

// downloadProvider downloads the release's provider binary for this platform into dir as
// terraform-provider-arch, after checking the zip against the release's SHA256SUMS.
func downloadProvider(version, dir string) error {
	name := fmt.Sprintf("terraform-provider-arch_%s_%s_%s.zip", version, runtime.GOOS, runtime.GOARCH)
	sums, err := fetch(fmt.Sprintf("%s/releases/download/v%s/terraform-provider-arch_%s_SHA256SUMS", releases, version, version))
	if err != nil {
		return err
	}
	want, err := checksum(sums, name)
	if err != nil {
		return err
	}
	archive, err := fetch(fmt.Sprintf("%s/releases/download/v%s/%s", releases, version, name))
	if err != nil {
		return err
	}
	if got := sha256.Sum256(archive); hex.EncodeToString(got[:]) != want {
		return fmt.Errorf("%s doesn't match its SHA256SUMS entry", name)
	}
	r, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return err
	}
	binary := "terraform-provider-arch_v" + version
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	for _, f := range r.File {
		if f.Name != binary {
			continue
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		return writeFile(filepath.Join(dir, strings.Replace(binary, "_v"+version, "", 1)), in, 0o755)
	}
	return fmt.Errorf("%s has no %s", name, binary)
}

// checksum finds name's hash in a SHA256SUMS file.
func checksum(sums []byte, name string) (string, error) {
	s := bufio.NewScanner(bytes.NewReader(sums))
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) == 2 && fields[1] == name {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS has no entry for %s", name)
}

// downloadSource extracts the release's examples and test fixtures into dir.
func downloadSource(version, dir string) error {
	archive, err := fetch(fmt.Sprintf("%s/archive/refs/tags/v%s.tar.gz", releases, version))
	if err != nil {
		return err
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		// Drop the archive's top directory, terraform-provider-arch-<version>/.
		_, rel, ok := strings.Cut(h.Name, "/")
		if !ok || (!strings.HasPrefix(rel, "examples/") && !strings.HasPrefix(rel, "test/fixtures/")) {
			continue
		}
		path := filepath.Join(dir, filepath.FromSlash(rel))
		switch h.Typeflag { // cspell:ignore Typeflag
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := writeFile(path, tr, os.FileMode(h.Mode).Perm()); err != nil {
				return err
			}
		}
	}
}

func writeFile(path string, r io.Reader, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// fetch downloads url, retrying transient failures.
func fetch(url string) ([]byte, error) {
	client := &http.Client{Timeout: 5 * time.Minute}
	var lastErr error
	for attempt := range 3 {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 5 * time.Second)
		}
		resp, err := client.Get(url)
		if err != nil {
			lastErr = err
			continue
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		switch {
		case err != nil:
			lastErr = err
		case resp.StatusCode == http.StatusOK:
			return body, nil
		case resp.StatusCode == http.StatusNotFound:
			return nil, fmt.Errorf("GET %s: not found", url)
		default:
			lastErr = fmt.Errorf("GET %s: %s", url, resp.Status)
		}
	}
	return nil, lastErr
}
