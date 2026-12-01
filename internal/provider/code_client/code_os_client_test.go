// Copyright (c) HashiCorp, Inc.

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

func TestOsCodeClient_WriteEntityUpserts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "domain", "billing", "User.go")
	client := &c.OsCodeClient{}
	entity := ir.Entity{Name: "User", Domain: "billing"}

	for i := 0; i < 2; i++ {
		if err := client.WriteEntity(path, "go", entity); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}

	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(src), "type User struct"); n != 1 {
		t.Errorf("expected exactly one User declaration after two writes, got %d:\n%s", n, src)
	}

	start, end, err := client.Locate(path, "User")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if start < 1 || end < start {
		t.Errorf("expected a valid line range, got %d-%d", start, end)
	}
}

func TestOsCodeClient_WriteUseCaseTestUpserts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "application", "RefundPayment_test.go")
	client := &c.OsCodeClient{}
	uc := &ir.UseCase{Name: "RefundPayment"}
	scenarios := []ir.Scenario{{ID: "happy"}}

	for i := 0; i < 2; i++ {
		if err := client.WriteUseCaseTest(path, "go", uc, scenarios); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}

	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(src), "func TestRefundPayment("); n != 1 {
		t.Errorf("expected exactly one TestRefundPayment after two writes, got %d:\n%s", n, src)
	}
}

func TestOsCodeClient_Locate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "User.go")
	src := "package billing\n\n// User is a user.\ntype User struct {\n\tID string\n}\n"
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	client := &c.OsCodeClient{}

	start, end, err := client.Locate(path, "User")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if start != 3 || end != 6 {
		t.Errorf("expected lines 3-6, got %d-%d", start, end)
	}

	if _, _, err := client.Locate(path, "Account"); !errors.Is(err, c.ErrSymbolNotFound) {
		t.Errorf("expected ErrSymbolNotFound for a missing symbol, got %v", err)
	}
	if _, _, err := client.Locate(filepath.Join(dir, "missing.go"), "User"); !errors.Is(err, c.ErrSymbolNotFound) {
		t.Errorf("expected ErrSymbolNotFound for a missing file, got %v", err)
	}
}

func TestOsCodeClient_Remove(t *testing.T) {
	dir := t.TempDir()
	client := &c.OsCodeClient{}

	t.Run("deletes the file when it becomes empty", func(t *testing.T) {
		path := filepath.Join(dir, "domain", "billing", "User.go")
		if err := client.WriteEntity(path, "go", ir.Entity{Name: "User", Domain: "billing"}); err != nil {
			t.Fatal(err)
		}
		if err := client.Remove(path, "User"); err != nil {
			t.Fatalf("remove: %v", err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted, got err=%v", path, err)
		}
	})

	t.Run("keeps other symbols", func(t *testing.T) {
		path := filepath.Join(dir, "shared.go")
		src := "package billing\n\ntype User struct{}\n\ntype Account struct{}\n"
		if err := os.WriteFile(path, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
		if err := client.Remove(path, "User"); err != nil {
			t.Fatalf("remove: %v", err)
		}
		if _, _, err := client.Locate(path, "User"); !errors.Is(err, c.ErrSymbolNotFound) {
			t.Errorf("expected User to be gone, got %v", err)
		}
		if _, _, err := client.Locate(path, "Account"); err != nil {
			t.Errorf("expected Account to remain, got %v", err)
		}
	})

	t.Run("missing file or symbol is a no-op", func(t *testing.T) {
		if err := client.Remove(filepath.Join(dir, "missing.go"), "User"); err != nil {
			t.Errorf("expected no error for a missing file, got %v", err)
		}
		if err := client.Remove(filepath.Join(dir, "shared.go"), "Nope"); err != nil {
			t.Errorf("expected no error for a missing symbol, got %v", err)
		}
	})
}
