// Copyright matttrach 2026

package basic

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// imported is a resource the test forgets and imports back.
type imported struct {
	address string
	id      func(ext string) string // the resource's id, for the target's file extension
	updated bool                    // whether attributes the id can't carry make the import plan an update
}

// TestImport applies a configuration, forgets its resources and imports them back by their
// ids, for every resource type. An entity or a port is identified entirely by its id, so its
// import plans no changes. The other resources take their remaining attributes from the
// configuration, so each import plans one in-place update, which regenerates the same code.
// After that apply, the plan is empty.
func TestImport(t *testing.T) {
	t.Parallel()

	configs := []struct {
		useCase   string
		resources []imported
	}{
		{"entity_basic", []imported{
			{"arch_entity.user", func(ext string) string { return "domain/billing/User." + ext + "#User" }, false},
		}},
		{"composition_root_basic", []imported{
			{"arch_port.payment_reader", func(ext string) string { return "domain/refunds/PaymentReader." + ext + "#PaymentReader" }, false},
			{"arch_adapter.payment_reader_sql", func(ext string) string { return "adapters/PaymentReaderSQL." + ext + "#PaymentReaderSQL" }, true},
			{"arch_use_case.issue_refund", func(ext string) string { return "application/IssueRefund." + ext + "#IssueRefund" }, true},
			{"arch_composition_root.refunds_api", func(ext string) string {
				if ext == "ts" {
					return "app/RefundsAPI.ts#RefundsAPI"
				}
				return "cmd/refundsapi/main.go#RefundsAPI"
			}, true},
		}},
	}
	languages := []struct {
		language string
		fixture  string
		ext      string
	}{
		{"go", "go_target", "go"},
		{"typescript", "ts_target", "ts"},
	}
	for _, cfg := range configs {
		for _, lang := range languages {
			t.Run(cfg.useCase+"/"+lang.language, func(t *testing.T) {
				t.Parallel()

				id := util.GetID()
				repoRoot, err := util.GetRepoRoot(t)
				if err != nil {
					t.Fatalf("Error getting git root directory: %v", err)
				}
				testDir := filepath.Join(repoRoot, "test", "data", id)
				targetDir := filepath.Join(testDir, "target")

				if err := util.Setup(t, id, "test/data"); err != nil {
					util.TearDown(t, testDir, &terraform.Options{})
					t.Fatalf("Error creating test data directories: %s", err)
				}
				if err := util.CopyFixture(repoRoot, lang.fixture, targetDir); err != nil {
					util.TearDown(t, testDir, &terraform.Options{})
					t.Fatalf("Error copying fixture: %s", err)
				}
				terraformOptions := util.GetTerraformOptions(t, repoRoot, cfg.useCase, testDir, map[string]interface{}{
					"target_path": targetDir,
					"language":    lang.language,
				})
				defer func() {
					t.Log("Test complete, tearing down...")
					util.TearDown(t, testDir, terraformOptions)
				}()

				if _, err := terraform.InitAndApplyE(t, terraformOptions); err != nil {
					t.Fatalf("Error applying %s: %s", cfg.useCase, err)
				}

				// 1. Forget the resources; their code stays in the target.
				var addresses []string
				for _, r := range cfg.resources {
					addresses = append(addresses, r.address)
				}
				if out, err := util.StateRemove(t, terraformOptions, addresses...); err != nil {
					t.Fatalf("Error removing the resources from state: %s\n%s", err, out)
				}

				// 2. An id that doesn't name the primary fragment is rejected with the expected format.
				first := cfg.resources[0]
				bad := strings.Replace(first.id(lang.ext), "."+lang.ext+"#", ".txt#", 1)
				out, err := util.Import(t, terraformOptions, first.address, bad)
				if err == nil || !strings.Contains(out, "Unexpected Import Identifier") {
					t.Errorf("Expected the id %q to be rejected, got err=%v:\n%s", bad, err, out)
				}

				// 3. Import them back by their ids.
				updates := 0
				for _, r := range cfg.resources {
					if out, err := util.Import(t, terraformOptions, r.address, r.id(lang.ext)); err != nil {
						t.Fatalf("Error importing %s: %s\n%s", r.address, err, out)
					}
					if r.updated {
						updates++
					}
				}

				// 4. The plan updates in place only the resources whose ids don't carry every attribute.
				out, err = terraform.PlanE(t, terraformOptions)
				if err != nil {
					t.Fatalf("Error planning after the import: %s", err)
				}
				if updates == 0 {
					if !strings.Contains(out, "No changes.") {
						t.Errorf("Expected no changes after the import, got:\n%s", out)
					}
				} else if want := fmt.Sprintf("0 to add, %d to change, 0 to destroy", updates); !strings.Contains(out, want) {
					t.Errorf("Expected the plan after the import to contain %q, got:\n%s", want, out)
				}
				for _, r := range cfg.resources {
					if !r.updated && strings.Contains(out, r.address+" will be") {
						t.Errorf("Expected %s to be unchanged after the import, got:\n%s", r.address, out)
					}
				}

				// 5. Apply, then the code still passes its suite and the plan is empty.
				if _, err := terraform.ApplyE(t, terraformOptions); err != nil {
					t.Fatalf("Error applying after the import: %s", err)
				}
				if out, err := util.RunTargetSuite(targetDir, lang.language); err != nil {
					t.Errorf("Target suite failed: %s\n%s", err, out)
				}
				util.AssertEmptyPlan(t, terraformOptions)
			})
		}
	}
}
