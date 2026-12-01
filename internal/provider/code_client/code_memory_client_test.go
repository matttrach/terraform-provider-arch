// Copyright (c) HashiCorp, Inc.

package code_client_test

import (
	"errors"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	c "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
)

func TestMemoryCodeClient_LocateAndRemove(t *testing.T) {
	client := &c.MemoryCodeClient{}
	path := "domain/billing/User.go"
	if err := client.WriteEntity(path, "go", ir.Entity{Name: "User", Domain: "billing"}); err != nil {
		t.Fatal(err)
	}
	if err := client.WriteEntity(path, "go", ir.Entity{Name: "Account", Domain: "billing"}); err != nil {
		t.Fatal(err)
	}

	start, end, err := client.Locate(path, "Account")
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if start != 14 || end != 23 {
		t.Errorf("expected Account at lines 14-23, got %d-%d", start, end)
	}

	if err := client.Remove(path, "User"); err != nil {
		t.Fatalf("remove: %v", err)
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
