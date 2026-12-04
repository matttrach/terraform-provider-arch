// Copyright matttrach 2026

package dependency_rule

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/terraform"
	util "github.com/matttrach/terraform-provider-arch/test"
)

// TestUseCaseDependencyRule applies the use_case_basic use-case against targets with a
// hand-written domain file that imports the adapters layer. The shadow staging gate must fail
// the apply and leave the target untouched, for both languages.
func TestUseCaseDependencyRule(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		language  string
		fixture   string
		violation map[string]string
		want      string
		generated []string
	}{
		{
			language: "go",
			fixture:  "go_target",
			violation: map[string]string{
				"adapters/legacy.go":     "package adapters\n\nconst Legacy = \"legacy\"\n",
				"domain/refunds/leak.go": "package refunds\n\nimport \"example.com/archtarget/adapters\"\n\nvar _ = adapters.Legacy\n",
			},
			want:      "domain/refunds/leak.go imports adapters: domain must not depend on adapters",
			generated: []string{"domain/refunds/PaymentReader.go", "application/IssueRefund.go", "application/IssueRefund_test.go"},
		},
		{
			language: "typescript",
			fixture:  "ts_target",
			violation: map[string]string{
				"adapters/Legacy.ts":     "export const legacy = \"legacy\";\n",
				"domain/refunds/Leak.ts": "import { legacy } from \"../../adapters/Legacy.ts\";\n\nexport const leak = legacy;\n",
			},
			want:      "domain/refunds/Leak.ts imports adapters/Legacy.ts: domain must not depend on adapters",
			generated: []string{"domain/refunds/PaymentReader.ts", "application/IssueRefund.ts", "application/IssueRefund.spec.ts"},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.language, func(t *testing.T) {
			t.Parallel()

			id := util.GetID()
			useCase := "use_case_basic"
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
			err = util.CopyFixture(repoRoot, tc.fixture, targetDir)
			if err != nil {
				t.Log("Test failed, tearing down...")
				util.TearDown(t, testDir, &terraform.Options{})
				t.Fatalf("Error copying fixture: %s", err)
			}
			for rel, content := range tc.violation {
				p := filepath.Join(targetDir, rel)
				if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(content), 0644); err != nil {
					t.Fatal(err)
				}
			}
			terraformOptions := util.GetTerraformOptions(t, repoRoot, useCase, testDir, map[string]interface{}{
				"target_path": targetDir,
				"language":    tc.language,
			})
			defer func() {
				t.Log("Test complete, tearing down...")
				util.TearDown(t, testDir, terraformOptions)
			}()

			// 1. The apply fails on the hand-written import, naming the file and the layers.
			out, err := terraform.InitAndApplyE(t, terraformOptions)
			if err == nil {
				t.Fatalf("Expected applying %s to fail on the dependency rule", useCase)
			}
			if got := flatten(out + err.Error()); !strings.Contains(got, tc.want) {
				t.Errorf("Expected the apply error to contain %q, got:\n%s", tc.want, got)
			}

			// 2. The gate is fail-closed: nothing is generated into the target.
			for _, rel := range tc.generated {
				exists, err := util.CheckFileExists(filepath.Join(targetDir, rel))
				if err != nil {
					t.Fatalf("Error checking file %s: %s", rel, err)
				}
				if exists {
					t.Errorf("Expected the failed apply to leave %s ungenerated", rel)
				}
			}

			// 3. The hand-written files are left as they were.
			for rel, content := range tc.violation {
				got, err := os.ReadFile(filepath.Join(targetDir, rel))
				if err != nil || string(got) != content {
					t.Errorf("Expected %s to be untouched, got %q (err=%v)", rel, got, err)
				}
			}
		})
	}
}

// flatten undoes Terraform's diagnostic layout, the box-drawing prefixes and line wrapping, so
// messages can be matched whole.
func flatten(s string) string {
	s = strings.NewReplacer("│", " ", "╷", " ", "╵", " ").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}
