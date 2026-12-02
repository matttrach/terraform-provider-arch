// Copyright (c) matttrach

package validator_test

import (
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

func TestValidateUseCase(t *testing.T) {
	deps := map[string]ir.Dependency{"Payments": {Port: "PaymentReader", Method: "Get"}}
	testCases := []struct {
		name    string
		uc      ir.UseCase
		wantErr string
	}{
		{"valid", ir.UseCase{Name: "IssueRefund", Domain: "refunds", Dependencies: deps}, ""},
		{"valid without dependencies", ir.UseCase{Name: "IssueRefund", Domain: "refunds"}, ""},
		{"underscore domain", ir.UseCase{Name: "IssueRefund", Domain: "refund_ops"}, ""},
		{
			"dependency without a port",
			ir.UseCase{Name: "IssueRefund", Domain: "refunds", Dependencies: map[string]ir.Dependency{"Payments": {Method: "Get"}}},
			"use case IssueRefund has dependency Payments with no port defined",
		},
		{"empty domain", ir.UseCase{Name: "IssueRefund"}, `use case IssueRefund has domain "" which is not a valid Go package name`},
		{"hyphenated domain", ir.UseCase{Name: "IssueRefund", Domain: "my-refunds"}, `use case IssueRefund has domain "my-refunds" which is not a valid Go package name`},
		{"keyword domain", ir.UseCase{Name: "IssueRefund", Domain: "func"}, `use case IssueRefund has domain "func" which is not a valid Go package name`},
		{"blank domain", ir.UseCase{Name: "IssueRefund", Domain: "_"}, `use case IssueRefund has domain "_" which is not a valid Go package name`},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := validator.ValidateUseCase(&tc.uc)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Errorf("unexpected error: %v", err)
			case tc.wantErr != "" && err == nil:
				t.Errorf("expected error %q, got nil", tc.wantErr)
			case tc.wantErr != "" && err.Error() != tc.wantErr:
				t.Errorf("got error %q, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestValidateCompositionRoot(t *testing.T) {
	issueRefund := ir.UseCaseWiring{Name: "IssueRefund", Bindings: map[string]string{"payments": "PaymentReaderSQL"}}
	testCases := []struct {
		name    string
		root    ir.CompositionRoot
		wantErr string
	}{
		{"valid", ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{issueRefund}}, ""},
		{"valid without use cases", ir.CompositionRoot{Name: "RefundsAPI"}, ""},
		{"valid without bindings", ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{{Name: "ListRefunds"}}}, ""},
		{"unexported name", ir.CompositionRoot{Name: "refundsAPI"}, `composition root name "refundsAPI" must be an exported identifier`},
		{"hyphenated name", ir.CompositionRoot{Name: "Refunds-API"}, `composition root name "Refunds-API" must be an exported identifier`},
		{
			"use case without a name",
			ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{{Name: ""}}},
			`composition root RefundsAPI has use case "" which is not an exported identifier`,
		},
		{
			"duplicate use case",
			ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{issueRefund, issueRefund}},
			"composition root RefundsAPI wires use case IssueRefund more than once",
		},
		{
			"binding without an adapter",
			ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{{Name: "IssueRefund", Bindings: map[string]string{"payments": ""}}}},
			`composition root RefundsAPI binds dependency payments of IssueRefund to adapter "" which is not an exported identifier`,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := validator.ValidateCompositionRoot(&tc.root)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Errorf("unexpected error: %v", err)
			case tc.wantErr != "" && err == nil:
				t.Errorf("expected error %q, got nil", tc.wantErr)
			case tc.wantErr != "" && err.Error() != tc.wantErr:
				t.Errorf("got error %q, want %q", err, tc.wantErr)
			}
		})
	}
}
