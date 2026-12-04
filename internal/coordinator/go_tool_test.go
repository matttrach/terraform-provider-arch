// Copyright matttrach 2026

package coordinator_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/coordinator"
)

// billingModule is a module, example.com/billing, that owns a port. The other repositories
// reach it through a relative path, so they only build if that path leads to it.
var billingModule = map[string]string{
	"billing/go.mod": "module example.com/billing\n\ngo 1.21\n",
	"billing/domain/billing/PaymentReader.go": "package billing\n\ntype PaymentReader interface{}\n",
}

// adapterSource implements the billing port from another module.
const adapterSource = "package adapters\n\nimport billing \"example.com/billing/domain/billing\"\n\n" +
	"type PaymentReaderSQL struct{}\n\nvar _ billing.PaymentReader = (*PaymentReaderSQL)(nil)\n"

// A replace directive whose relative path leaves the build root still finds the original in
// staging, alongside one that stays inside it. The target's go.mod is not changed.
func TestStagingWorkspace_VerifyResolvesReplaceOutsideBuildRoot(t *testing.T) {
	dir := t.TempDir()
	goMod := "module example.com/payments\n\ngo 1.21\n\n" +
		"require (\n\texample.com/billing v0.0.0\n\texample.com/shared v0.0.0\n)\n\n" +
		"replace example.com/billing => ../billing\n\n" +
		"replace example.com/shared => ./shared\n"
	files := map[string]string{
		"payments/go.mod":                       goMod,
		"payments/adapters/PaymentReaderSQL.go": adapterSource,
		"payments/shared/go.mod":                "module example.com/shared\n\ngo 1.21\n",
		"payments/shared/shared.go":             "package shared\n\nconst Name = \"shared\"\n",
		"payments/main.go":                      "package main\n\nimport \"example.com/shared\"\n\nfunc main() { _ = shared.Name }\n",
	}
	for k, v := range billingModule {
		files[k] = v
	}
	writeFiles(t, dir, files)
	target := filepath.Join(dir, "payments")

	sw, err := coordinator.NewStagingWorkspace(target)
	if err != nil {
		t.Fatalf("failed to create staging workspace: %v", err)
	}
	defer func() { _ = sw.Cleanup() }()

	if err := sw.Verify("go"); err != nil {
		t.Fatalf("expected verify to pass, got: %v", err)
	}
	for _, p := range []string{filepath.Join(target, "go.mod"), filepath.Join(sw.StagingPath, "go.mod")} {
		if got, _ := os.ReadFile(p); string(got) != goMod {
			t.Errorf("expected %s to be unchanged, got:\n%s", p, got)
		}
	}
	if err := sw.Commit(); err != nil {
		t.Fatalf("failed to commit: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(target, "go.mod")); string(got) != goMod {
		t.Errorf("expected commit to leave go.mod unchanged, got:\n%s", got)
	}
}

// A go.work whose use paths leave the build root still finds the original in staging, while
// the use paths inside it point into staging: a broken file there fails verification.
func TestStagingWorkspace_VerifyResolvesGoWorkOutsideBuildRoot(t *testing.T) {
	t.Setenv("GOWORK", "")
	dir := t.TempDir()
	goWork := "go 1.21\n\nuse (\n\t./payments\n\t../billing\n)\n"
	files := map[string]string{
		"mono/.git/HEAD":       "ref: refs/heads/main\n",
		"mono/go.work":         goWork,
		"mono/payments/go.mod": "module example.com/payments\n\ngo 1.21\n",
		"mono/payments/adapters/PaymentReaderSQL.go": adapterSource,
	}
	for k, v := range billingModule {
		files[k] = v
	}
	writeFiles(t, dir, files)
	target := filepath.Join(dir, "mono", "payments")

	sw, err := coordinator.NewStagingWorkspace(target)
	if err != nil {
		t.Fatalf("failed to create staging workspace: %v", err)
	}
	defer func() { _ = sw.Cleanup() }()
	if want, _ := filepath.EvalSymlinks(filepath.Join(dir, "mono")); sw.Root != want {
		t.Fatalf("expected the go.work directory %s to be staged, got %s", want, sw.Root)
	}

	if err := sw.Verify("go"); err != nil {
		t.Fatalf("expected verify to pass, got: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(sw.StagingRoot, "go.work")); string(got) != goWork {
		t.Errorf("expected the staged go.work to be unchanged, got:\n%s", got)
	}

	// ./payments must be the staged copy, not the original.
	writeFiles(t, sw.StagingPath, map[string]string{"adapters/broken.go": "package adapters\n\nvar _ = undefined\n"})
	if err := sw.Verify("go"); err == nil {
		t.Fatal("expected verify to fail on a broken file in the staged module")
	}
}

// With no build root to point back at, relative paths are left to the go command.
func TestStagingWorkspace_VerifyWithoutRootLeavesPathsAlone(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":  "module example.com/plain\n\ngo 1.21\n",
		"main.go": "package main\n\nfunc main() {}\n",
	})
	sw := &coordinator.StagingWorkspace{StagingPath: dir}
	if err := sw.Verify("go"); err != nil {
		t.Fatalf("expected verify to pass, got: %v", err)
	}
}
