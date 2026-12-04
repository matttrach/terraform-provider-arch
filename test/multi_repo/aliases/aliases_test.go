// Copyright matttrach 2026

package aliases

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestMultiRepoAliases applies the multi_repo use-case with two provider configurations, each
// pointed at its own repository: the go_target fixture through the default configuration and
// the ts_target fixture through the "orders" alias. Terraform runs one provider process per
// configuration, so the two apply side by side.
func TestMultiRepoAliases(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "multi_repo"
	repoRoot, err := util.GetRepoRoot(t)
	if err != nil {
		t.Fatalf("Error getting git root directory: %v", err)
	}
	testDir := filepath.Join(repoRoot, "test", "data", id)
	billingDir := filepath.Join(testDir, "billing")
	ordersDir := filepath.Join(testDir, "orders")

	err = util.Setup(t, id, "test/data")
	if err != nil {
		t.Log("Test failed, tearing down...")
		util.TearDown(t, testDir, &terraform.Options{})
		t.Fatalf("Error creating test data directories: %s", err)
	}
	for fixture, dest := range map[string]string{"go_target": billingDir, "ts_target": ordersDir} {
		if err := util.CopyFixture(repoRoot, fixture, dest); err != nil {
			t.Log("Test failed, tearing down...")
			util.TearDown(t, testDir, &terraform.Options{})
			t.Fatalf("Error copying fixture %s: %s", fixture, err)
		}
	}
	terraformOptions := util.GetTerraformOptions(t, repoRoot, useCase, testDir, map[string]interface{}{
		"target_path":     billingDir,
		"language":        "go",
		"orders_path":     ordersDir,
		"orders_language": "typescript",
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
	ordersAdapter := filepath.Join(ordersDir, "adapters", "OrderStoreSQL.ts")
	generated := []string{
		filepath.Join(billingDir, "domain", "billing", "PaymentReader.go"),
		billingAdapter,
		filepath.Join(ordersDir, "domain", "orders", "OrderStore.ts"),
		ordersAdapter,
	}

	// 1. Each repository has its own generated files, and only its own.
	for _, path := range generated {
		exists, err := util.CheckFileExists(path)
		if err != nil {
			t.Fatalf("Error checking file %s: %s", path, err)
		}
		if !exists {
			t.Errorf("Expected generated file %s to exist", path)
		}
	}
	for _, path := range []string{
		filepath.Join(billingDir, "adapters", "OrderStoreSQL.go"),
		filepath.Join(billingDir, "adapters", "OrderStoreSQL.ts"),
		filepath.Join(ordersDir, "adapters", "PaymentReaderSQL.go"),
		filepath.Join(ordersDir, "adapters", "PaymentReaderSQL.ts"),
	} {
		if exists, _ := util.CheckFileExists(path); exists {
			t.Errorf("Expected %s not to exist: each alias writes only to its own target", path)
		}
	}
	for path, wants := range map[string][]string{
		billingAdapter: {`"example.com/archtarget/domain/billing"`, "var _ billing.PaymentReader = (*PaymentReaderSQL)(nil)"},
		ordersAdapter:  {"export class OrderStoreSQL implements OrderStore"},
	} {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("Error reading %s: %s", path, err)
		}
		for _, want := range wants {
			if !strings.Contains(string(src), want) {
				t.Errorf("Expected %s to contain %q, got:\n%s", path, want, src)
			}
		}
	}

	// 2. Both generated targets pass their own suites.
	for dir, language := range map[string]string{billingDir: "go", ordersDir: "typescript"} {
		out, err := util.RunTargetSuite(dir, language)
		if err != nil {
			t.Errorf("Target suite in %s failed: %s\n%s", dir, err, out)
		}
	}

	// 3. Idempotency: a second plan has no changes.
	exitCode, err := terraform.PlanExitCodeE(t, terraformOptions)
	if err != nil {
		t.Errorf("Error running second plan: %s", err)
	}
	if exitCode != 0 {
		t.Errorf("Expected an empty second plan (exit code 0), got exit code %d", exitCode)
	}
	for output, want := range map[string]string{
		"billing_adapter_id": "adapters/PaymentReaderSQL.go#PaymentReaderSQL",
		"orders_adapter_id":  "adapters/OrderStoreSQL.ts#OrderStoreSQL",
	} {
		got, err := terraform.OutputE(t, terraformOptions, output)
		if err != nil {
			t.Fatalf("Error reading %s: %s", output, err)
		}
		if got != want {
			t.Errorf("Expected %s %q, got %q", output, want, got)
		}
	}

	// 4. Destroy removes the generated fragments from both repositories, and files left empty.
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
