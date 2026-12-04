// Copyright matttrach 2026

package project_client_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/provider/project_client"
	"github.com/matttrach/terraform-provider-arch/internal/scaffold"
)

// A Go project is scaffolded into a directory that doesn't exist yet, inside another module,
// and removed again, leaving the directory empty.
func TestOsProjectClient_GoLifecycle(t *testing.T) {
	outer := t.TempDir()
	writeFile(t, filepath.Join(outer, "go.mod"), "module example.com/outer\n\ngo 1.26.0\n")
	target := filepath.Join(outer, "apps", "birds")
	c := &project_client.OsProjectClient{}

	result, err := c.Create(target, scaffold.Spec{Language: "go", Module: "example.com/birds"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Written) != 1 || result.Written[0].Path != "go.mod" || len(result.Skipped) != 0 {
		t.Fatalf("unexpected result %+v", result)
	}
	if ok, err := c.Exists(target, "go"); err != nil || !ok {
		t.Fatalf("expected the project to exist: %v %v", ok, err)
	}
	content, _ := os.ReadFile(filepath.Join(target, "go.mod"))
	if result.Written[0].SHA256 != project_client.Sum(content) {
		t.Error("recorded hash doesn't match the file")
	}

	kept, err := c.Delete(target, "go", result.Written, true)
	if err != nil || len(kept) != 0 {
		t.Fatalf("delete: kept %v, err %v", kept, err)
	}
	if ok, _ := c.Exists(target, "go"); ok {
		t.Error("expected go.mod to be removed")
	}
	if _, err := os.Stat(target); err != nil {
		t.Errorf("expected the target directory to stay: %v", err)
	}
}

// Existing files are never overwritten, and Delete keeps files that changed since they were written.
func TestOsProjectClient_SkipsExistingAndKeepsChanged(t *testing.T) {
	if _, err := exec.LookPath("npm"); err != nil {
		t.Skip("npm is not installed")
	}
	target := t.TempDir()
	writeFile(t, filepath.Join(target, "tsconfig.json"), "{}\n")
	c := &project_client.OsProjectClient{}

	result, err := c.Create(target, scaffold.Spec{Language: "typescript", Module: "birds"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Skipped, []string{"tsconfig.json"}) {
		t.Errorf("skipped: got %v", result.Skipped)
	}
	if got, _ := os.ReadFile(filepath.Join(target, "tsconfig.json")); string(got) != "{}\n" {
		t.Errorf("tsconfig.json was overwritten: %q", got)
	}
	if len(result.Written) != 4 {
		t.Fatalf("expected 4 written files, got %v", result.Written)
	}

	writeFile(t, filepath.Join(target, "package.json"), `{"name":"birds","private":true}`)
	kept, err := c.Delete(target, "typescript", result.Written, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(kept, []string{"package.json"}) {
		t.Errorf("kept: got %v", kept)
	}
	if _, err := os.Stat(filepath.Join(target, "test")); !os.IsNotExist(err) {
		t.Errorf("expected the emptied test directory to be removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "tsconfig.json")); err != nil {
		t.Errorf("a file the provider didn't write was removed: %v", err)
	}
}

// When the new project's suite fails, nothing is written.
func TestOsProjectClient_VerifyFailureWritesNothing(t *testing.T) {
	target := t.TempDir()
	writeFile(t, filepath.Join(target, "broken", "broken.go"), "package broken\n\nfunc Broken() int { return \"no\" }\n")
	c := &project_client.OsProjectClient{}

	if _, err := c.Create(target, scaffold.Spec{Language: "go", Module: "example.com/birds"}, false); err == nil {
		t.Fatal("expected verification to fail")
	} else if !strings.Contains(err.Error(), "verification failed") {
		t.Errorf("unexpected error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "go.mod")); !os.IsNotExist(err) {
		t.Errorf("go.mod was written although verification failed: %v", err)
	}
}

func TestOsProjectClient_InvalidSpec(t *testing.T) {
	target := filepath.Join(t.TempDir(), "never")
	c := &project_client.OsProjectClient{}
	if _, err := c.Create(target, scaffold.Spec{Language: "typescript", Module: "Not Valid"}, false); err == nil {
		t.Fatal("expected an invalid module to fail")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Errorf("the target was created for an invalid spec: %v", err)
	}
}

func TestOsProjectClient_DeleteMissingTarget(t *testing.T) {
	c := &project_client.OsProjectClient{}
	kept, err := c.Delete(filepath.Join(t.TempDir(), "gone"), "go", []project_client.WrittenFile{{Path: "go.mod", SHA256: "x"}}, false)
	if err != nil || len(kept) != 0 {
		t.Errorf("expected a missing target to be a no-op: kept %v, err %v", kept, err)
	}
}

func writeFile(t *testing.T, p string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
