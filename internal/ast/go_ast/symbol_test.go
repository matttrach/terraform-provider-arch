// Copyright matttrach 2026

package go_ast_test

import (
	"bytes"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/go_ast"
)

const symbolSrc = `package billing

import (
	"fmt"
	"strings"
)

// User is an entity.
type User struct {
	ID string
}

func (u *User) String() string {
	return fmt.Sprint(u.ID)
}

type Account struct {
	Owner string
}

func NewAccount(owner string) Account {
	return Account{Owner: strings.TrimSpace(owner)}
}

func TestThing(t *testing.T) {
}
`

func TestLocateSymbol(t *testing.T) {
	testCases := []struct {
		name      string
		symbol    string
		wantStart int
		wantEnd   int
		wantFound bool
	}{
		{"type with doc comment and method", "User", 8, 15, true},
		{"type only, constructor is a separate symbol", "Account", 17, 19, true},
		{"plain function", "NewAccount", 21, 23, true},
		{"test function", "TestThing", 25, 26, true},
		{"missing symbol", "Missing", 0, 0, false},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			start, end, found, err := go_ast.LocateSymbol([]byte(symbolSrc), tc.symbol)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if found != tc.wantFound || start != tc.wantStart || end != tc.wantEnd {
				t.Errorf("LocateSymbol(%q) = (%d, %d, %v), want (%d, %d, %v)",
					tc.symbol, start, end, found, tc.wantStart, tc.wantEnd, tc.wantFound)
			}
		})
	}
}

const assertionSrc = `package adapters

import (
	"io"

	refunds "example.com/shop/domain/refunds"
)

// PaymentReaderSQL is the sql adapter for refunds.PaymentReader.
type PaymentReaderSQL struct{}

var _ refunds.PaymentReader = (*PaymentReaderSQL)(nil)

type Other struct{}

var (
	_     io.Reader = Other{}
	limit           = 5
)
`

func TestLocateSymbol_InterfaceAssertions(t *testing.T) {
	testCases := []struct {
		name      string
		symbol    string
		wantStart int
		wantEnd   int
	}{
		{"assertion declaration", "PaymentReaderSQL", 9, 12},
		{"assertion spec in a group", "Other", 14, 17},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			start, end, found, err := go_ast.LocateSymbol([]byte(assertionSrc), tc.symbol)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !found || start != tc.wantStart || end != tc.wantEnd {
				t.Errorf("LocateSymbol(%q) = (%d, %d, %v), want (%d, %d, true)",
					tc.symbol, start, end, found, tc.wantStart, tc.wantEnd)
			}
		})
	}
}

func TestEditor_RemoveSymbol_InterfaceAssertions(t *testing.T) {
	testCases := []struct {
		name   string
		symbol string
		gone   []string
		kept   []string
	}{
		{
			name:   "removes the assertion declaration and prunes its import",
			symbol: "PaymentReaderSQL",
			gone:   []string{"type PaymentReaderSQL", "refunds", "(*PaymentReaderSQL)(nil)"},
			kept:   []string{"type Other", `"io"`, "Other{}", "limit"},
		},
		{
			name:   "removes only the assertion spec from a group",
			symbol: "Other",
			gone:   []string{"type Other", `"io"`, "Other{}"},
			kept:   []string{"type PaymentReaderSQL", "refunds", "limit"},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			editor, err := go_ast.ParseSource([]byte(assertionSrc))
			if err != nil {
				t.Fatalf("failed to parse: %v", err)
			}
			if !editor.RemoveSymbol(tc.symbol) {
				t.Fatal("expected RemoveSymbol to report a removal")
			}
			out, err := editor.Bytes()
			if err != nil {
				t.Fatalf("failed to restore: %v", err)
			}
			for _, gone := range tc.gone {
				if bytes.Contains(out, []byte(gone)) {
					t.Errorf("expected %q to be removed, got:\n%s", gone, out)
				}
			}
			for _, kept := range tc.kept {
				if !bytes.Contains(out, []byte(kept)) {
					t.Errorf("expected %q to be kept, got:\n%s", kept, out)
				}
			}
		})
	}
}

func TestLocateSymbol_ParseError(t *testing.T) {
	if _, _, _, err := go_ast.LocateSymbol([]byte("not go"), "User"); err == nil {
		t.Error("expected a parse error")
	}
}

func TestEditor_RemoveSymbol(t *testing.T) {
	t.Run("removes the type and its methods, and prunes imports they alone used", func(t *testing.T) {
		editor, err := go_ast.ParseSource([]byte(symbolSrc))
		if err != nil {
			t.Fatalf("failed to parse: %v", err)
		}
		if !editor.RemoveSymbol("User") {
			t.Fatal("expected RemoveSymbol to report a removal")
		}
		out, err := editor.Bytes()
		if err != nil {
			t.Fatalf("failed to restore: %v", err)
		}
		for _, gone := range []string{"type User", "func (u *User)", `"fmt"`, "User is an entity"} {
			if bytes.Contains(out, []byte(gone)) {
				t.Errorf("expected %q to be removed, got:\n%s", gone, out)
			}
		}
		for _, kept := range []string{"type Account", "func NewAccount", `"strings"`, "func TestThing"} {
			if !bytes.Contains(out, []byte(kept)) {
				t.Errorf("expected %q to be kept, got:\n%s", kept, out)
			}
		}
		if editor.IsEmpty() {
			t.Error("expected the file not to be empty")
		}
	})

	t.Run("missing symbol is a no-op", func(t *testing.T) {
		editor, err := go_ast.ParseSource([]byte(symbolSrc))
		if err != nil {
			t.Fatalf("failed to parse: %v", err)
		}
		if editor.RemoveSymbol("Missing") {
			t.Error("expected RemoveSymbol to report no removal")
		}
	})

	t.Run("file is empty once every symbol is removed", func(t *testing.T) {
		editor, err := go_ast.ParseSource([]byte(symbolSrc))
		if err != nil {
			t.Fatalf("failed to parse: %v", err)
		}
		for _, s := range []string{"User", "Account", "NewAccount", "TestThing"} {
			editor.RemoveSymbol(s)
		}
		if !editor.IsEmpty() {
			out, _ := editor.Bytes()
			t.Errorf("expected the file to be empty, got:\n%s", out)
		}
	})
}
