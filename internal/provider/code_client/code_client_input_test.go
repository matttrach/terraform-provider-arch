// Copyright matttrach 2026

package code_client_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	c "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
)

// invariantUseCase has one input, one invariant and one scenario's invariant case.
func invariantUseCase() *ir.UseCase {
	return &ir.UseCase{
		Name:   "IssueRefund",
		Domain: "refunds",
		Inputs: []ir.Input{{Name: "amount", Type: ir.TypeInt}},
		Invariants: []ir.Invariant{{
			Name: "amount_positive",
			CEL:  "amount > 0",
			Expr: ir.Expr{Op: ir.OpGt, Type: ir.TypeBool, Args: []ir.Expr{
				{Op: ir.OpInput, Type: ir.TypeInt, Value: "amount"},
				{Op: ir.OpLiteral, Type: ir.TypeInt, Value: int64(0)},
			}},
		}},
		InvariantCases: []ir.InvariantCase{{
			Scenario: "happy",
			Values:   map[string]any{"amount": int64(5)},
			Holds:    map[string]bool{"amount_positive": true},
		}},
	}
}

func TestInputSymbols(t *testing.T) {
	if got := c.InputSymbol("IssueRefund"); got != "IssueRefundInput" {
		t.Errorf("InputSymbol = %q; want IssueRefundInput", got)
	}
	for language, want := range map[string]string{"go": "TestIssueRefundInput", "typescript": "IssueRefundInput"} {
		if got := c.InputTestSymbol(language, "IssueRefund"); got != want {
			t.Errorf("InputTestSymbol(%q) = %q; want %q", language, got, want)
		}
	}

	testCases := []struct {
		name          string
		uc            *ir.UseCase
		input, inTest bool
	}{
		{"nothing", &ir.UseCase{}, false, false},
		{"inputs only", &ir.UseCase{Inputs: []ir.Input{{Name: "a"}}}, true, false},
		{"invariants without cases", &ir.UseCase{Invariants: []ir.Invariant{{Name: "a"}}}, true, false},
		{"cases without invariants", &ir.UseCase{Inputs: []ir.Input{{Name: "a"}}, InvariantCases: []ir.InvariantCase{{Scenario: "s"}}}, true, false},
		{"invariants and cases", invariantUseCase(), true, true},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.HasInput(tc.uc); got != tc.input {
				t.Errorf("HasInput = %v; want %v", got, tc.input)
			}
			if got := c.HasInputTest(tc.uc); got != tc.inTest {
				t.Errorf("HasInputTest = %v; want %v", got, tc.inTest)
			}
		})
	}
}

func TestMemoryCodeClient_WritesAndRemovesTheInputSymbols(t *testing.T) {
	client := &c.MemoryCodeClient{}
	ucPath, testPath := "application/IssueRefund.go", "application/IssueRefund_test.go"
	uc := invariantUseCase()
	if err := client.WriteUseCase(ucPath, "go", uc); err != nil {
		t.Fatal(err)
	}
	if err := client.WriteUseCaseTest(testPath, "go", uc, nil); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"IssueRefund", "NewIssueRefund", "IssueRefundInput"}, client.Order[ucPath]); diff != "" {
		t.Errorf("use case Order mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"TestIssueRefund", "TestIssueRefundInput"}, client.Order[testPath]); diff != "" {
		t.Errorf("test Order mismatch (-want +got):\n%s", diff)
	}

	plain := &ir.UseCase{Name: "IssueRefund"}
	if err := client.WriteUseCase(ucPath, "go", plain); err != nil {
		t.Fatal(err)
	}
	if err := client.WriteUseCaseTest(testPath, "go", plain, nil); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"IssueRefund", "NewIssueRefund"}, client.Order[ucPath]); diff != "" {
		t.Errorf("use case Order mismatch after dropping the input (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"TestIssueRefund"}, client.Order[testPath]); diff != "" {
		t.Errorf("test Order mismatch after dropping the input test (-want +got):\n%s", diff)
	}
}

func writeGoMod(t *testing.T, root string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module github.com/acme/shop\n\ngo 1.26.0\n"), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestOsCodeClient_WriteUseCaseUpsertsTheInput(t *testing.T) {
	testCases := []struct {
		language string
		file     string
		decl     string
	}{
		{"go", "IssueRefund.go", "type IssueRefundInput struct"},
		{"typescript", "IssueRefund.ts", "export class IssueRefundInput {"},
	}
	for _, tc := range testCases {
		t.Run(tc.language, func(t *testing.T) {
			root := t.TempDir()
			writeGoMod(t, root)
			path := filepath.Join(root, "application", tc.file)
			client := &c.OsCodeClient{}
			for i := 0; i < 2; i++ {
				if err := client.WriteUseCase(path, tc.language, invariantUseCase()); err != nil {
					t.Fatalf("write %d: %v", i, err)
				}
			}
			src := readFile(t, path)
			if n := strings.Count(src, tc.decl); n != 1 {
				t.Errorf("expected %q exactly once after two writes, got %d:\n%s", tc.decl, n, src)
			}
			if _, _, err := client.Locate(path, "IssueRefundInput"); err != nil {
				t.Errorf("locate: %v", err)
			}

			if err := client.WriteUseCase(path, tc.language, &ir.UseCase{Name: "IssueRefund", Domain: "refunds"}); err != nil {
				t.Fatalf("write without inputs: %v", err)
			}
			if src := readFile(t, path); strings.Contains(src, "IssueRefundInput") {
				t.Errorf("expected IssueRefundInput to be removed:\n%s", src)
			}
		})
	}
}

func TestOsCodeClient_WriteUseCaseTestUpsertsTheInputTest(t *testing.T) {
	testCases := []struct {
		language string
		file     string
		decl     string
		imp      string
	}{
		{"go", "IssueRefund_test.go", "func TestIssueRefundInput(", `"github.com/acme/shop/application"`},
		{"typescript", "IssueRefund.spec.ts", `describe("IssueRefundInput"`, `import { IssueRefundInput } from "./IssueRefund.ts";`},
	}
	for _, tc := range testCases {
		t.Run(tc.language, func(t *testing.T) {
			root := t.TempDir()
			writeGoMod(t, root)
			path := filepath.Join(root, "application", tc.file)
			client := &c.OsCodeClient{}
			scenarios := []ir.Scenario{{ID: "happy", When: map[string]string{"amount": "5"}}}
			for i := 0; i < 2; i++ {
				if err := client.WriteUseCaseTest(path, tc.language, invariantUseCase(), scenarios); err != nil {
					t.Fatalf("write %d: %v", i, err)
				}
			}
			src := readFile(t, path)
			for _, want := range []string{tc.decl, tc.imp} {
				if n := strings.Count(src, want); n != 1 {
					t.Errorf("expected %q exactly once after two writes, got %d:\n%s", want, n, src)
				}
			}
			if _, _, err := client.Locate(path, c.InputTestSymbol(tc.language, "IssueRefund")); err != nil {
				t.Errorf("locate: %v", err)
			}

			uc := invariantUseCase()
			uc.Invariants = nil
			if err := client.WriteUseCaseTest(path, tc.language, uc, scenarios); err != nil {
				t.Fatalf("write without invariants: %v", err)
			}
			if src := readFile(t, path); strings.Contains(src, "IssueRefundInput") || strings.Contains(src, tc.imp) {
				t.Errorf("expected the input test and its import to be removed:\n%s", src)
			}
		})
	}
}

func TestOsCodeClient_WriteUseCaseTestWithoutGoModNeedsNoModuleUnlessInvariants(t *testing.T) {
	path := filepath.Join(t.TempDir(), "application", "IssueRefund_test.go")
	client := &c.OsCodeClient{}
	scenarios := []ir.Scenario{{ID: "happy"}}
	if err := client.WriteUseCaseTest(path, "go", &ir.UseCase{Name: "IssueRefund"}, scenarios); err != nil {
		t.Fatalf("expected no go.mod to be needed without invariants: %v", err)
	}
	if err := client.WriteUseCaseTest(path, "go", invariantUseCase(), scenarios); err == nil || !strings.Contains(err.Error(), "resolving the target Go module") {
		t.Errorf("expected a module resolution error, got %v", err)
	}
}
