// Copyright matttrach 2026

package monorepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestMultiRepoMonorepo applies the multi_repo use-case with both provider configurations
// pointed at sibling directories of one Go module: services/billing and services/orders in a
// copy of the go_target fixture. Neither directory has a go.mod of its own, so the provider has
// to stage the module around them and import their packages through their paths inside it.
func TestMultiRepoMonorepo(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "multi_repo"
	repoRoot, err := util.GetRepoRoot(t)
	if err != nil {
		t.Fatalf("Error getting git root directory: %v", err)
	}
	testDir := filepath.Join(repoRoot, "test", "data", id)
	moduleDir := filepath.Join(testDir, "mono")
	billingDir := filepath.Join(moduleDir, "services", "billing")
	ordersDir := filepath.Join(moduleDir, "services", "orders")

	err = util.Setup(t, id, "test/data")
	if err != nil {
		t.Log("Test failed, tearing down...")
		util.TearDown(t, testDir, &terraform.Options{})
		t.Fatalf("Error creating test data directories: %s", err)
	}
	err = util.CopyFixture(repoRoot, "go_target", moduleDir)
	if err == nil {
		for _, dir := range []string{billingDir, ordersDir} {
			if err = os.MkdirAll(dir, 0755); err != nil {
				break
			}
		}
	}
	if err != nil {
		t.Log("Test failed, tearing down...")
		util.TearDown(t, testDir, &terraform.Options{})
		t.Fatalf("Error creating the module: %s", err)
	}
	terraformOptions := util.GetTerraformOptions(t, repoRoot, useCase, testDir, map[string]interface{}{
		"target_path":     billingDir,
		"language":        "go",
		"orders_path":     ordersDir,
		"orders_language": "go",
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	billingAdapter := filepath.Join(billingDir, "adapters", "PaymentReaderSQL.go")
	ordersAdapter := filepath.Join(ordersDir, "adapters", "OrderStoreSQL.go")
	generated := []string{
		filepath.Join(billingDir, "domain", "billing", "PaymentReader.go"),
		billingAdapter,
		filepath.Join(ordersDir, "domain", "orders", "OrderStore.go"),
		ordersAdapter,
	}

	// 1. Each directory has its own generated files, importing its ports through its path in the module.
	for _, path := range generated {
		exists, err := util.CheckFileExists(path)
		if err != nil {
			t.Fatalf("Error checking file %s: %s", path, err)
		}
		if !exists {
			t.Errorf("Expected generated file %s to exist", path)
		}
	}
	for path, want := range map[string]string{
		billingAdapter: `"example.com/archtarget/services/billing/domain/billing"`,
		ordersAdapter:  `"example.com/archtarget/services/orders/domain/orders"`,
	} {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("Error reading %s: %s", path, err)
		}
		if !strings.Contains(string(src), want) {
			t.Errorf("Expected %s to import %s, got:\n%s", path, want, src)
		}
	}
	// Nothing outside the two directories is written: no go.mod appears beside them, and the
	// module's own files are unchanged.
	for _, dir := range []string{billingDir, ordersDir} {
		if exists, _ := util.CheckFileExists(filepath.Join(dir, "go.mod")); exists {
			t.Errorf("Expected no go.mod in %s", dir)
		}
	}
	if src, err := os.ReadFile(filepath.Join(moduleDir, "go.mod")); err != nil || !strings.HasPrefix(string(src), "module example.com/archtarget\n") {
		t.Errorf("Expected the module's go.mod to be unchanged, got %q (err=%v)", src, err)
	}

	// 2. The whole module passes its own suite.
	out, err := util.RunTargetSuite(moduleDir, "go")
	if err != nil {
		t.Errorf("Module suite failed: %s\n%s", err, out)
	}

	// 3. Idempotency: a second plan has no changes.
	exitCode, err := terraform.PlanExitCodeE(t, terraformOptions)
	if err != nil {
		t.Errorf("Error running second plan: %s", err)
	}
	if exitCode != 0 {
		t.Errorf("Expected an empty second plan (exit code 0), got exit code %d", exitCode)
	}

	// 4. Destroy removes the generated fragments from both directories, and files left empty.
	_, err = terraform.DestroyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error destroying %s: %s", useCase, err)
	}
	for _, path := range generated {
		exists, err := util.CheckFileExists(path)
		if err != nil {
			t.Fatalf("Error checking file %s: %s", path, err)
		}
		if exists {
			t.Errorf("Expected destroy to remove generated file %s", path)
		}
	}
}
