// Copyright matttrach 2026

package cross_repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// paymentsGoMod makes the payments repository depend on the billing repository (the go_target
// fixture, module example.com/archtarget) through a relative replace. Staging verifies a copy of
// the payments repository in a temporary directory, where ../billing does not exist, so this
// checks that verification still resolves the replacement against the original checkout.
const paymentsGoMod = `module example.com/payments

go 1.26.0

require example.com/archtarget v0.0.0

replace example.com/archtarget => ../billing
`

// TestMultiRepoCrossRepo applies the cross_repo use-case: the port is generated into the billing
// repository through the default provider configuration, and an adapter and a use case that
// import it are generated into the payments repository through the "payments" alias.
func TestMultiRepoCrossRepo(t *testing.T) {
	t.Parallel()

	id := util.GetID()
	useCase := "cross_repo"
	repoRoot, err := util.GetRepoRoot(t)
	if err != nil {
		t.Fatalf("Error getting git root directory: %v", err)
	}
	testDir := filepath.Join(repoRoot, "test", "data", id)
	billingDir := filepath.Join(testDir, "billing")
	paymentsDir := filepath.Join(testDir, "payments")

	err = util.Setup(t, id, "test/data")
	if err != nil {
		t.Log("Test failed, tearing down...")
		util.TearDown(t, testDir, &terraform.Options{})
		t.Fatalf("Error creating test data directories: %s", err)
	}
	// Both repositories start from the go_target fixture; payments then gets its own go.mod.
	for _, dest := range []string{billingDir, paymentsDir} {
		if err := util.CopyFixture(repoRoot, "go_target", dest); err != nil {
			t.Log("Test failed, tearing down...")
			util.TearDown(t, testDir, &terraform.Options{})
			t.Fatalf("Error copying fixture go_target: %s", err)
		}
	}
	if err := os.WriteFile(filepath.Join(paymentsDir, "go.mod"), []byte(paymentsGoMod), 0600); err != nil {
		t.Log("Test failed, tearing down...")
		util.TearDown(t, testDir, &terraform.Options{})
		t.Fatalf("Error writing the payments go.mod: %s", err)
	}
	terraformOptions := util.GetTerraformOptions(t, repoRoot, useCase, testDir, map[string]interface{}{
		"target_path":    billingDir,
		"language":       "go",
		"payments_path":  paymentsDir,
		"billing_module": "example.com/archtarget",
	})
	defer func() {
		t.Log("Test complete, tearing down...")
		util.TearDown(t, testDir, terraformOptions)
	}()

	_, err = terraform.InitAndApplyE(t, terraformOptions)
	if err != nil {
		t.Fatalf("Error applying %s: %s", useCase, err)
	}

	port := filepath.Join(billingDir, "domain", "billing", "PaymentReader.go")
	adapter := filepath.Join(paymentsDir, "adapters", "PaymentReaderHTTP.go")
	useCaseFile := filepath.Join(paymentsDir, "application", "IssueRefund.go")
	generated := []string{
		port,
		adapter,
		useCaseFile,
		filepath.Join(paymentsDir, "application", "IssueRefund_test.go"),
	}

	// 1. The port is in the billing repository only; the adapter and use case import it from there.
	for _, path := range generated {
		exists, err := util.CheckFileExists(path)
		if err != nil {
			t.Fatalf("Error checking file %s: %s", path, err)
		}
		if !exists {
			t.Errorf("Expected generated file %s to exist", path)
		}
	}
	if exists, _ := util.CheckFileExists(filepath.Join(paymentsDir, "domain")); exists {
		t.Errorf("Expected no domain directory in the payments repository: the port is owned by billing")
	}
	for path, wants := range map[string][]string{
		adapter:     {`"example.com/archtarget/domain/billing"`, "var _ billing.PaymentReader = (*PaymentReaderHTTP)(nil)"},
		useCaseFile: {`"example.com/archtarget/domain/billing"`, "billing.PaymentReader"},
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
		if strings.Contains(string(src), "example.com/payments/domain") {
			t.Errorf("Expected %s not to import a domain from its own module, got:\n%s", path, src)
		}
	}
	goMod, err := os.ReadFile(filepath.Join(paymentsDir, "go.mod"))
	if err != nil {
		t.Fatalf("Error reading the payments go.mod: %s", err)
	}
	if string(goMod) != paymentsGoMod {
		t.Errorf("Expected the payments go.mod to be left as it was, got:\n%s", goMod)
	}

	// 2. Both repositories pass their own suites.
	for _, dir := range []string{billingDir, paymentsDir} {
		out, err := util.RunTargetSuite(dir, "go")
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
		"port_id":     "domain/billing/PaymentReader.go#PaymentReader",
		"adapter_id":  "adapters/PaymentReaderHTTP.go#PaymentReaderHTTP",
		"use_case_id": "application/IssueRefund.go#IssueRefund",
	} {
		got, err := terraform.OutputE(t, terraformOptions, output)
		if err != nil {
			t.Fatalf("Error reading %s: %s", output, err)
		}
		if got != want {
			t.Errorf("Expected %s %q, got %q", output, want, got)
		}
	}

	// 4. Destroy removes the payments repository's fragments before the port they import, and
	// files left empty.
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
