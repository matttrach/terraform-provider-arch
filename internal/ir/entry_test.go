// Copyright matttrach 2026

package ir_test

import (
	"slices"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

func TestEntrySymbol(t *testing.T) {
	for kind, want := range map[string]string{
		ir.EntryCLI:           "main",
		ir.EntryLambdaHTTP:    "handler",
		ir.EntryLambdaS3Event: "handler",
		ir.EntryBrowser:       "mount",
		"grpc":                "",
	} {
		if got := ir.EntrySymbol(kind); got != want {
			t.Errorf("EntrySymbol(%q) = %q, want %q", kind, got, want)
		}
	}
	for kind, want := range map[string]bool{ir.EntryCLI: false, ir.EntryLambdaHTTP: true, ir.EntryLambdaS3Event: true, ir.EntryBrowser: false} {
		if got := ir.EntryIsLambda(kind); got != want {
			t.Errorf("EntryIsLambda(%q) = %v, want %v", kind, got, want)
		}
	}
	for _, kind := range ir.EntryKinds {
		if ir.EntrySymbol(kind) == "" {
			t.Errorf("entry kind %q has no symbol", kind)
		}
		if symbols := ir.EntrySymbols(kind); len(symbols) == 0 || symbols[0] != ir.EntrySymbol(kind) {
			t.Errorf("EntrySymbols(%q) = %v, want it to start with %q", kind, symbols, ir.EntrySymbol(kind))
		}
	}
	if got := ir.EntrySymbols(ir.EntryBrowser); !slices.Equal(got, []string{"mount", "attributes", "reduce", "run", "PageState", "PageEvent"}) {
		t.Errorf("EntrySymbols(browser) = %v", got)
	}
	if got := ir.EntrySymbols("grpc"); got != nil {
		t.Errorf("EntrySymbols(grpc) = %v, want nil", got)
	}
}

func TestHTTPStatus(t *testing.T) {
	for kind, want := range map[string]int{
		ir.FailInvalidInput: 400,
		ir.FailUnauthorized: 401,
		ir.FailForbidden:    403,
		ir.FailNotFound:     404,
		ir.FailConflict:     409,
		"internal":          500,
	} {
		if got := ir.HTTPStatus(kind); got != want {
			t.Errorf("HTTPStatus(%q) = %d, want %d", kind, got, want)
		}
	}
	for _, kind := range ir.FailureKinds {
		if ir.HTTPStatus(kind) == 500 {
			t.Errorf("failure kind %q has no HTTP status", kind)
		}
	}
}
