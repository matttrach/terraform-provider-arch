// Copyright matttrach 2026

package code_client_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	c "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
)

// executeUseCase generates Execute from a result alone, with one scenario case.
func executeUseCase() *ir.UseCase {
	return &ir.UseCase{
		Name:          "Ping",
		Domain:        "refunds",
		Execute:       true,
		ScenarioCases: []ir.ScenarioCase{{Scenario: "happy"}},
	}
}

func TestRunsExecute(t *testing.T) {
	withModule := executeUseCase()
	withModule.Module = "@acme/ports"
	withoutExecute := executeUseCase()
	withoutExecute.Execute = false
	withoutCases := executeUseCase()
	withoutCases.ScenarioCases = nil
	for _, tc := range []struct {
		name     string
		language string
		uc       *ir.UseCase
		want     bool
	}{
		{"go", "go", executeUseCase(), true},
		{"typescript", "typescript", executeUseCase(), true},
		{"go with a ports module", "go", withModule, true},
		{"typescript with a ports module", "typescript", withModule, false},
		{"without Execute", "go", withoutExecute, false},
		{"without scenario cases", "go", withoutCases, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.RunsExecute(tc.language, tc.uc); got != tc.want {
				t.Errorf("RunsExecute = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestOsCodeClient_WriteUseCaseTestRunsExecute(t *testing.T) {
	testCases := []struct {
		language, file, runs string
	}{
		{"go", "Ping_test.go", "uc.Execute(context.Background())"},
		{"typescript", "Ping.spec.ts", "await uc.execute();"},
	}
	for _, tc := range testCases {
		t.Run(tc.language, func(t *testing.T) {
			root := t.TempDir()
			writeGoMod(t, root)
			path := filepath.Join(root, "application", tc.file)
			client := &c.OsCodeClient{}
			scenarios := []ir.Scenario{{ID: "happy"}}
			for i := 0; i < 2; i++ {
				if err := client.WriteUseCaseTest(path, tc.language, executeUseCase(), scenarios); err != nil {
					t.Fatalf("write %d: %v", i, err)
				}
			}
			if src := readFile(t, path); strings.Count(src, tc.runs) != 1 {
				t.Errorf("expected %q exactly once after two writes:\n%s", tc.runs, src)
			}

			uc := executeUseCase()
			uc.Execute = false
			if err := client.WriteUseCaseTest(path, tc.language, uc, scenarios); err != nil {
				t.Fatalf("write without Execute: %v", err)
			}
			if src := readFile(t, path); strings.Contains(src, tc.runs) || !strings.Contains(src, "happy") {
				t.Errorf("expected the placeholder test for the scenario without Execute:\n%s", src)
			}
		})
	}
}
