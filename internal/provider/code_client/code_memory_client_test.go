// Copyright matttrach 2026

package code_client_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	c "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
)

func TestMemoryCodeClient_LocateAndRemove(t *testing.T) {
	client := &c.MemoryCodeClient{}
	path := "domain/billing/User.ts"
	if err := client.WriteEntity(path, "typescript", ir.Entity{Name: "User", Domain: "billing"}); err != nil {
		t.Fatal(err)
	}
	if err := client.WriteEntity(path, "typescript", ir.Entity{Name: "Account", Domain: "billing"}); err != nil {
		t.Fatal(err)
	}

	start, end, err := client.Locate(path, "Account")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	// User and UserRecordError come first, ten lines each with a blank line between.
	if start != 25 || end != 34 {
		t.Errorf("expected Account at lines 25-34, got %d-%d", start, end)
	}

	for _, symbol := range []string{"User", "UserRecordError", "AccountRecordError"} {
		if err := client.Remove(path, symbol); err != nil {
			t.Fatalf("remove: %v", err)
		}
	}
	if _, _, err := client.Locate(path, "User"); !errors.Is(err, c.ErrSymbolNotFound) {
		t.Errorf("expected ErrSymbolNotFound after remove, got %v", err)
	}
	if got := client.Order[path]; len(got) != 1 || got[0] != "Account" {
		t.Errorf("expected Order to hold only Account, got %v", got)
	}

	if err := client.Remove(path, "Account"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, ok := client.Order[path]; ok {
		t.Errorf("expected path to be dropped from Order once empty")
	}
	if err := client.Remove(path, "Account"); err != nil {
		t.Errorf("expected removing a missing symbol to be a no-op, got %v", err)
	}
}

func TestMemoryCodeClient_WritePortRecordsTheFragment(t *testing.T) {
	client := &c.MemoryCodeClient{}
	path := "domain/refunds/PaymentReader.go"
	for i := 0; i < 2; i++ {
		if err := client.WritePort(path, "go", ir.Port{Name: "PaymentReader", Domain: "refunds"}); err != nil {
			t.Fatal(err)
		}
	}
	start, end, err := client.Locate(path, "PaymentReader")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if start != 3 || end != 12 {
		t.Errorf("expected PaymentReader at lines 3-12, got %d-%d", start, end)
	}
	if got := client.Order[path]; len(got) != 2 || got[0] != "PaymentReader" || got[1] != "UnimplementedPaymentReader" {
		t.Errorf("expected the port and its unimplemented base after two writes, got %v", got)
	}
}

func TestMemoryCodeClient_WriteAdapterRecordsTheFragment(t *testing.T) {
	client := &c.MemoryCodeClient{}
	path := "adapters/PaymentReaderSQL.go"
	adapter := ir.Adapter{Name: "PaymentReaderSQL", Port: "PaymentReader", Domain: "refunds", Type: "sql"}
	for i := 0; i < 2; i++ {
		if err := client.WriteAdapter(path, "go", adapter); err != nil {
			t.Fatal(err)
		}
	}
	start, end, err := client.Locate(path, "PaymentReaderSQL")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if start != 3 || end != 12 {
		t.Errorf("expected PaymentReaderSQL at lines 3-12, got %d-%d", start, end)
	}
	if got := client.Order[path]; len(got) != 1 {
		t.Errorf("expected a single fragment after two writes, got %v", got)
	}
}

func TestMemoryCodeClient_WriteUseCaseRecordsTheIR(t *testing.T) {
	client := &c.MemoryCodeClient{}
	path := "application/RefundPayment.go"
	uc := &ir.UseCase{Name: "RefundPayment", Domain: "refunds"}
	if err := client.WriteUseCase(path, "go", uc); err != nil {
		t.Fatal(err)
	}
	uc.Domain = "billing" // later caller mutations must not leak into the record
	if got := client.UseCases[path].Domain; got != "refunds" {
		t.Errorf("expected the recorded domain refunds, got %q", got)
	}
	if err := client.WriteUseCase(path, "go", &ir.UseCase{Name: "RefundPayment", Domain: "ledger"}); err != nil {
		t.Fatal(err)
	}
	if got := client.UseCases[path].Domain; got != "ledger" {
		t.Errorf("expected the last written domain ledger, got %q", got)
	}
}

func TestTestSymbol(t *testing.T) {
	testCases := []struct {
		language string
		want     string
	}{
		{"go", "TestRefundPayment"},
		{"typescript", "RefundPayment"},
	}
	for _, tc := range testCases {
		t.Run(tc.language, func(t *testing.T) {
			if got := c.TestSymbol(tc.language, "RefundPayment"); got != tc.want {
				t.Errorf("TestSymbol(%q) = %q; want %q", tc.language, got, tc.want)
			}
		})
	}
}

func TestConstructorSymbol(t *testing.T) {
	testCases := []struct {
		language string
		want     string
	}{
		{"go", "NewRefundPayment"},
		{"typescript", ""}, // the constructor is part of the class
	}
	for _, tc := range testCases {
		t.Run(tc.language, func(t *testing.T) {
			if got := c.ConstructorSymbol(tc.language, "RefundPayment"); got != tc.want {
				t.Errorf("ConstructorSymbol(%q) = %q; want %q", tc.language, got, tc.want)
			}
		})
	}
}

func TestCompositionRootSymbols(t *testing.T) {
	testCases := []struct {
		language string
		entry    string
		want     []string
	}{
		{"go", "", []string{"RefundsAPI", "NewRefundsAPI", "main"}},
		{"typescript", "", []string{"RefundsAPI", "createRefundsAPI"}},
		{"typescript", ir.EntryCLI, []string{"RefundsAPI", "createRefundsAPI", "main"}},
		{"typescript", ir.EntryLambdaHTTP, []string{"RefundsAPI", "createRefundsAPI", "handler"}},
		{"typescript", ir.EntryBrowser, []string{"RefundsAPI", "createRefundsAPI", "mount", "attributes", "reduce", "run", "PageState", "PageEvent"}},
	}
	for _, tc := range testCases {
		t.Run(fmt.Sprintf("%s entry=%q", tc.language, tc.entry), func(t *testing.T) {
			if diff := cmp.Diff(tc.want, c.CompositionRootSymbols(tc.language, "RefundsAPI", tc.entry)); diff != "" {
				t.Errorf("CompositionRootSymbols(%q) mismatch (-want +got):\n%s", tc.language, diff)
			}
		})
	}
}

func TestMemoryCodeClient_WriteCompositionRootRecordsItsSymbols(t *testing.T) {
	client := &c.MemoryCodeClient{}
	path := "cmd/refundsapi/main.go"
	root := ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{{Name: "IssueRefund"}}}
	for i := 0; i < 2; i++ {
		if err := client.WriteCompositionRoot(path, "go", root); err != nil {
			t.Fatal(err)
		}
	}
	if diff := cmp.Diff([]string{"RefundsAPI", "NewRefundsAPI", "main"}, client.Order[path]); diff != "" {
		t.Errorf("Order mismatch (-want +got):\n%s", diff)
	}
	root.UseCases[0].Name = "Other" // later caller mutations must not leak into the record
	if got := client.CompositionRoots[path].UseCases[0].Name; got != "IssueRefund" {
		t.Errorf("expected the recorded use case IssueRefund, got %q", got)
	}
}

func TestMemoryCodeClient_WriteCompositionRootBrowserEntry(t *testing.T) {
	client := &c.MemoryCodeClient{}
	path := "app/UploadPage.ts"
	specPath := c.CompositionRootTestPath(path)
	if specPath != "app/UploadPage.spec.ts" {
		t.Fatalf("unexpected spec path %s", specPath)
	}
	root := ir.CompositionRoot{Name: "UploadPage", UseCases: []ir.UseCaseWiring{{Name: "UploadPhoto"}},
		Entry: &ir.Entry{Kind: ir.EntryBrowser, UseCase: "UploadPhoto"}}
	if err := client.WriteCompositionRoot(path, "typescript", root); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.Locate(specPath, "UploadPage"); err != nil {
		t.Errorf("expected the spec: %v", err)
	}
	root.Entry = &ir.Entry{Kind: ir.EntryCLI, UseCase: "UploadPhoto"}
	if err := client.WriteCompositionRoot(path, "typescript", root); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"UploadPage", "createUploadPage", "main"}, client.Order[path]); diff != "" {
		t.Errorf("Order mismatch (-want +got):\n%s", diff)
	}
	if _, _, err := client.Locate(specPath, "UploadPage"); !errors.Is(err, c.ErrSymbolNotFound) {
		t.Errorf("expected the spec to be removed, got %v", err)
	}
}

func TestMemoryCodeClient_WriteUseCaseRecordsTheConstructor(t *testing.T) {
	t.Run("go", func(t *testing.T) {
		client := &c.MemoryCodeClient{}
		path := "application/RefundPayment.go"
		for i := 0; i < 2; i++ {
			if err := client.WriteUseCase(path, "go", &ir.UseCase{Name: "RefundPayment"}); err != nil {
				t.Fatal(err)
			}
		}
		if diff := cmp.Diff([]string{"RefundPayment", "NewRefundPayment"}, client.Order[path]); diff != "" {
			t.Errorf("Order mismatch (-want +got):\n%s", diff)
		}
	})
	t.Run("typescript", func(t *testing.T) {
		client := &c.MemoryCodeClient{}
		path := "application/RefundPayment.ts"
		if err := client.WriteUseCase(path, "typescript", &ir.UseCase{Name: "RefundPayment"}); err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff([]string{"RefundPayment"}, client.Order[path]); diff != "" {
			t.Errorf("Order mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestMemoryCodeClient_WriteUseCaseTestUsesTheTestSymbol(t *testing.T) {
	testCases := []struct {
		language string
		path     string
		symbol   string
	}{
		{"go", "application/RefundPayment_test.go", "TestRefundPayment"},
		{"typescript", "application/RefundPayment.spec.ts", "RefundPayment"},
	}
	for _, tc := range testCases {
		t.Run(tc.language, func(t *testing.T) {
			client := &c.MemoryCodeClient{}
			if err := client.WriteUseCaseTest(tc.path, tc.language, &ir.UseCase{Name: "RefundPayment"}, nil); err != nil {
				t.Fatal(err)
			}
			if _, _, err := client.Locate(tc.path, tc.symbol); err != nil {
				t.Errorf("expected %s to be written: %v", tc.symbol, err)
			}
		})
	}
}

func TestMemoryCodeClient_WriteUseCaseTestRecordsTheScenarios(t *testing.T) {
	client := &c.MemoryCodeClient{}
	path := "application/RefundPayment_test.go"
	scenarios := []ir.Scenario{{ID: "happy", When: map[string]string{"action": "refund"}}}
	if err := client.WriteUseCaseTest(path, "go", &ir.UseCase{Name: "RefundPayment"}, scenarios); err != nil {
		t.Fatal(err)
	}
	scenarios[0].ID = "other" // later caller mutations must not leak into the record
	if diff := cmp.Diff([]ir.Scenario{{ID: "happy", When: map[string]string{"action": "refund"}}}, client.TestScenarios[path]); diff != "" {
		t.Errorf("TestScenarios mismatch (-want +got):\n%s", diff)
	}
}

func TestMemoryCodeClient_WriteAdapterTestRecordsTheFragment(t *testing.T) {
	client := &c.MemoryCodeClient{}
	path := "adapters/WeatherAPI.spec.ts"
	adapter := ir.Adapter{Name: "WeatherAPI", Port: "WeatherClient", Domain: "weather", Type: "http", Kind: "http_json"}
	for i := 0; i < 2; i++ {
		if err := client.WriteAdapterTest(path, "typescript", adapter); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := client.Locate(path, "WeatherAPI"); err != nil {
		t.Fatalf("locate: %v", err)
	}
	if got := client.AdapterTests[path]; got.Kind != "http_json" {
		t.Errorf("expected the adapter to be recorded, got %+v", got)
	}
}
