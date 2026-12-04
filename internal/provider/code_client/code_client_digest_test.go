// Copyright matttrach 2026

package code_client_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	c "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
)

func TestDigest(t *testing.T) {
	src := []byte("package x\n\ntype A struct{}\n\ntype B struct{}\n")

	t.Run("covers only the requested lines", func(t *testing.T) {
		before := c.Digest(src, 3, 3)
		edited := []byte(strings.Replace(string(src), "type B", "type C", 1))
		if got := c.Digest(edited, 3, 3); got != before {
			t.Errorf("an edit outside the range changed the digest")
		}
		edited = []byte(strings.Replace(string(src), "type A struct{}", "type A struct{ X int }", 1))
		if got := c.Digest(edited, 3, 3); got == before {
			t.Errorf("an edit inside the range left the digest unchanged")
		}
	})

	t.Run("ignores carriage returns", func(t *testing.T) {
		crlf := []byte(strings.ReplaceAll(string(src), "\n", "\r\n"))
		if c.Digest(crlf, 1, 5) != c.Digest(src, 1, 5) {
			t.Errorf("CRLF and LF digests differ")
		}
	})

	t.Run("clamps out-of-range spans", func(t *testing.T) {
		if c.Digest(src, 0, 100) != c.Digest(src, 1, 6) {
			t.Errorf("expected the span to be clamped to the file")
		}
		if c.Digest(src, 9, 3) != c.Digest(nil, 1, 0) {
			t.Errorf("expected an empty span to digest like empty input")
		}
	})

	t.Run("is hex sha256", func(t *testing.T) {
		if got := c.Digest(src, 1, 1); len(got) != 64 {
			t.Errorf("expected 64 hex characters, got %q", got)
		}
	})
}

func TestMemoryCodeClient_InspectAndTamper(t *testing.T) {
	client := &c.MemoryCodeClient{}
	path := "domain/billing/User.go"
	if err := client.WriteEntity(path, "go", ir.Entity{Name: "User", Domain: "billing"}); err != nil {
		t.Fatal(err)
	}

	start, end, original, err := client.Inspect(path, "User")
	if err != nil {
		t.Fatal(err)
	}
	if start != 3 || end != 12 {
		t.Errorf("expected lines 3-12, got %d-%d", start, end)
	}

	if !client.Tamper(path, "User") {
		t.Fatal("expected Tamper to find the fragment")
	}
	_, _, tampered, err := client.Inspect(path, "User")
	if err != nil {
		t.Fatal(err)
	}
	if tampered == original {
		t.Errorf("expected Tamper to change the digest")
	}

	if err := client.WriteEntity(path, "go", ir.Entity{Name: "User", Domain: "billing"}); err != nil {
		t.Fatal(err)
	}
	if _, _, rewritten, _ := client.Inspect(path, "User"); rewritten != original {
		t.Errorf("expected a rewrite to restore the original digest")
	}

	if client.Tamper(path, "Nope") {
		t.Errorf("expected Tamper to report a missing fragment")
	}
	if _, _, _, err := client.Inspect(path, "Nope"); !errors.Is(err, c.ErrSymbolNotFound) {
		t.Errorf("expected ErrSymbolNotFound, got %v", err)
	}
}

func TestOsCodeClient_InspectDetectsEdits(t *testing.T) {
	dir := t.TempDir()
	client := &c.OsCodeClient{}
	path := filepath.Join(dir, "domain", "billing", "User.go")
	if err := client.WriteEntity(path, "go", ir.Entity{Name: "User", Domain: "billing"}); err != nil {
		t.Fatal(err)
	}

	start, end, original, err := client.Inspect(path, "User")
	if err != nil {
		t.Fatal(err)
	}
	if lstart, lend, _ := client.Locate(path, "User"); lstart != start || lend != end {
		t.Errorf("Inspect span %d-%d differs from Locate span %d-%d", start, end, lstart, lend)
	}

	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Append an unrelated declaration: the fragment itself is unchanged.
	if err := os.WriteFile(path, append(src, []byte("\nvar unrelated = 1\n")...), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, got, _ := client.Inspect(path, "User"); got != original {
		t.Errorf("an edit outside the fragment changed its digest")
	}

	// Edit inside the fragment.
	lines := strings.Split(string(src), "\n")
	lines[end-1] = lines[end-1] + " // edited"
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, got, _ := client.Inspect(path, "User"); got == original {
		t.Errorf("an edit inside the fragment left its digest unchanged")
	}

	if _, _, _, err := client.Inspect(filepath.Join(dir, "missing.go"), "User"); !errors.Is(err, c.ErrSymbolNotFound) {
		t.Errorf("expected ErrSymbolNotFound for a missing file, got %v", err)
	}
}
