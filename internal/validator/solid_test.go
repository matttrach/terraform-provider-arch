// Copyright matttrach 2026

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

func TestValidateDependencyRule(t *testing.T) {
	testCases := []struct {
		name    string
		file    string
		imports []string
		wantErr string
	}{
		{"domain importing domain and outside packages", "domain/refunds/Refund.go", []string{"domain/shared", "fmt", "github.com/google/uuid"}, ""},
		{"application importing domain", "application/IssueRefund.go", []string{"domain/refunds", "application/ports"}, ""},
		{"adapters importing domain and application", "adapters/PaymentReaderSQL.go", []string{"domain/refunds", "application", "adapters/shared"}, ""},
		{"the Go composition root importing every layer", "cmd/refundsapi/main.go", []string{"domain/refunds", "application", "adapters"}, ""},
		{"the TypeScript composition root importing every layer", "app/RefundsAPI.ts", []string{"domain/refunds/Refund.ts", "application/IssueRefund.ts", "adapters/PaymentReaderSQL.ts"}, ""},
		{"a file outside the layers", "scripts/seed.go", []string{"adapters", "cmd/refundsapi"}, ""},
		{"a layer name prefix", "domain/refunds/Refund.go", []string{"applications/x", "adaptersx", "cmdline", "apps/y"}, ""},
		{"domain importing application", "domain/refunds/Refund.go", []string{"application"}, "domain/refunds/Refund.go imports application: domain must not depend on application"},
		{"domain importing adapters", "domain/refunds/Refund.ts", []string{"adapters/PaymentReaderSQL.ts"}, "domain/refunds/Refund.ts imports adapters/PaymentReaderSQL.ts: domain must not depend on adapters"},
		{"domain importing the Go composition root", "domain/refunds/Refund.go", []string{"cmd/refundsapi"}, "domain/refunds/Refund.go imports cmd/refundsapi: domain must not depend on cmd"},
		{"domain importing the TypeScript composition root", "domain/refunds/Refund.ts", []string{"app/RefundsAPI.ts"}, "domain/refunds/Refund.ts imports app/RefundsAPI.ts: domain must not depend on app"},
		{"application importing adapters", "application/IssueRefund.go", []string{"adapters"}, "application/IssueRefund.go imports adapters: application must not depend on adapters"},
		{"application importing the composition root", "application/IssueRefund.ts", []string{"app/RefundsAPI.ts"}, "application/IssueRefund.ts imports app/RefundsAPI.ts: application must not depend on app"},
		{"adapters importing the composition root", "adapters/PaymentReaderSQL.go", []string{"cmd/refundsapi"}, "adapters/PaymentReaderSQL.go imports cmd/refundsapi: adapters must not depend on cmd"},
		{"presenters importing domain and adapters", "presenters/SitePresenter.ts", []string{"domain/photos/Photo.ts", "adapters/PhotoStore.ts"}, ""},
		{"presenters importing the composition root", "presenters/SitePresenter.ts", []string{"app/Site.ts"}, "presenters/SitePresenter.ts imports app/Site.ts: presenters must not depend on app"},
		{"application importing presenters", "application/ListPhotos.ts", []string{"presenters/SitePresenter.ts"}, "application/ListPhotos.ts imports presenters/SitePresenter.ts: application must not depend on presenters"},
		{
			"every violation is reported",
			"domain/refunds/Refund.go",
			[]string{"application", "fmt", "adapters"},
			"domain/refunds/Refund.go imports application: domain must not depend on application\n" +
				"domain/refunds/Refund.go imports adapters: domain must not depend on adapters",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := validator.ValidateDependencyRule(tc.file, tc.imports)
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
		{
			"cli entry",
			ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{issueRefund}, Entry: &ir.Entry{Kind: "cli", UseCase: "IssueRefund"}},
			"",
		},
		{
			"unknown entry kind",
			ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{issueRefund}, Entry: &ir.Entry{Kind: "grpc", UseCase: "IssueRefund"}},
			`composition root RefundsAPI has entry kind "grpc", which must be one of cli, lambda_http, lambda_s3_event, browser`,
		},
		{
			"entry for an unwired use case",
			ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{issueRefund}, Entry: &ir.Entry{Kind: "cli", UseCase: "ListRefunds"}},
			`composition root RefundsAPI runs use case "ListRefunds", which it does not wire: add it to use_cases`,
		},
		{
			"lambda_http entry with auth",
			ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{issueRefund}, Entry: &ir.Entry{Kind: "lambda_http", UseCase: "IssueRefund", Auth: "StaffAuth"}},
			"",
		},
		{
			"cli entry with auth",
			ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{issueRefund}, Entry: &ir.Entry{Kind: "cli", UseCase: "IssueRefund", Auth: "StaffAuth"}},
			`composition root RefundsAPI has entry auth, which only a lambda_http entry supports`,
		},
		{
			"auth that is not an identifier",
			ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{issueRefund}, Entry: &ir.Entry{Kind: "lambda_http", UseCase: "IssueRefund", Auth: "staff-auth"}},
			`composition root RefundsAPI has entry auth "staff-auth", which is not an exported identifier`,
		},
		{
			"browser entry with sign_in",
			ir.CompositionRoot{Name: "RefundsPage", UseCases: []ir.UseCaseWiring{issueRefund}, Entry: &ir.Entry{Kind: "browser", UseCase: "IssueRefund", SignIn: "StaffSignIn"}},
			"",
		},
		{
			"lambda_http entry with sign_in",
			ir.CompositionRoot{Name: "RefundsAPI", UseCases: []ir.UseCaseWiring{issueRefund}, Entry: &ir.Entry{Kind: "lambda_http", UseCase: "IssueRefund", SignIn: "StaffSignIn"}},
			`composition root RefundsAPI has entry sign_in, which only a browser entry supports`,
		},
		{
			"sign_in that is not an identifier",
			ir.CompositionRoot{Name: "RefundsPage", UseCases: []ir.UseCaseWiring{issueRefund}, Entry: &ir.Entry{Kind: "browser", UseCase: "IssueRefund", SignIn: "staff-sign-in"}},
			`composition root RefundsPage has entry sign_in "staff-sign-in", which is not an exported identifier`,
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
