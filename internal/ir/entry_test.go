// Copyright matttrach 2026

package ir_test

import (
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

func TestEntrySymbol(t *testing.T) {
	for kind, want := range map[string]string{
		ir.EntryCLI:           "main",
		ir.EntryLambdaHTTP:    "handler",
		ir.EntryLambdaS3Event: "handler",
		"grpc":                "",
	} {
		if got := ir.EntrySymbol(kind); got != want {
			t.Errorf("EntrySymbol(%q) = %q, want %q", kind, got, want)
		}
	}
	for kind, want := range map[string]bool{ir.EntryCLI: false, ir.EntryLambdaHTTP: true, ir.EntryLambdaS3Event: true} {
		if got := ir.EntryIsLambda(kind); got != want {
			t.Errorf("EntryIsLambda(%q) = %v, want %v", kind, got, want)
		}
	}
	for _, kind := range ir.EntryKinds {
		if ir.EntrySymbol(kind) == "" {
			t.Errorf("entry kind %q has no symbol", kind)
		}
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
