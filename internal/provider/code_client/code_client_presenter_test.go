// Copyright matttrach 2026

package code_client_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	c "github.com/matttrach/terraform-provider-arch/internal/provider/code_client"
	"github.com/matttrach/terraform-provider-arch/internal/validator"
)

// testPresenter compiles a presenter with an object view, reading its output from photos.json
// when sourced.
func testPresenter(t *testing.T, sourced bool) ir.Presenter {
	t.Helper()
	cfg := validator.PresenterConfig{
		Name: "SitePresenter", UseCase: "ListPhotos", Output: "photos",
		Entity: ir.Entity{Name: "Photo", Domain: "photos", Fields: []ir.Field{{Name: "title", Type: ir.FieldType{Kind: ir.KindString}}}},
		Views: []validator.ViewConfig{
			{Name: "home", Kind: "object", Fields: map[string]string{"canonical": "site + '/'"}},
			{Name: "titles", Fields: map[string]string{"title": "photo.title"}},
		},
	}
	if sourced {
		cfg.Source = &ir.PresenterSource{JSONFile: "photos.json", SiteURLEnv: "SITE_URL", SiteURL: "http://localhost:4321"}
	}
	p, err := validator.CompilePresenter(cfg)
	if err != nil {
		t.Fatalf("CompilePresenter() error: %v", err)
	}
	return p
}

func TestPresenterSymbols(t *testing.T) {
	if got := c.PresenterSymbols(testPresenter(t, true)); strings.Join(got, ",") != "SitePresenter,sitePresenter" {
		t.Errorf("sourced PresenterSymbols() = %v", got)
	}
	if got := c.PresenterSymbols(testPresenter(t, false)); strings.Join(got, ",") != "SitePresenter" {
		t.Errorf("PresenterSymbols() = %v", got)
	}
}

func TestOsCodeClient_WritePresenterUpserts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presenters", "SitePresenter.ts")
	client := &c.OsCodeClient{}
	for i := 0; i < 2; i++ {
		if err := client.WritePresenter(path, "typescript", testPresenter(t, true)); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	src := readFile(t, path)
	for want, n := range map[string]int{"export class SitePresenter {": 1, "export const sitePresenter = {": 1} {
		if got := strings.Count(src, want); got != n {
			t.Errorf("expected %d %q, got %d:\n%s", n, want, got, src)
		}
	}
	if _, _, err := client.Locate(path, "sitePresenter"); err != nil {
		t.Errorf("locate sitePresenter: %v", err)
	}

	// Dropping the source drops the const object.
	if err := client.WritePresenter(path, "typescript", testPresenter(t, false)); err != nil {
		t.Fatalf("write without source: %v", err)
	}
	src = readFile(t, path)
	if strings.Contains(src, "sitePresenter") || strings.Contains(src, "readFileSync") {
		t.Errorf("expected no const object nor fs import without a source:\n%s", src)
	}
	if err := client.Remove(path, "SitePresenter"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected %s to be deleted, got err=%v", path, err)
	}
}

func TestOsCodeClient_WritePresenterTestUpserts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presenters", "SitePresenter.spec.ts")
	client := &c.OsCodeClient{}
	for i := 0; i < 2; i++ {
		if err := client.WritePresenterTest(path, "typescript", testPresenter(t, true)); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	src := readFile(t, path)
	if n := strings.Count(src, `describe("SitePresenter", () => {`); n != 1 {
		t.Errorf("expected exactly one SitePresenter block, got %d:\n%s", n, src)
	}
	if !strings.Contains(src, `import { SitePresenter } from "./SitePresenter.ts";`) {
		t.Errorf("expected the presenter import:\n%s", src)
	}
	if err := client.Remove(path, "SitePresenter"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected %s to be deleted, got err=%v", path, err)
	}
}

func TestOsCodeClient_WritePresenterRejectsGo(t *testing.T) {
	dir := t.TempDir()
	client := &c.OsCodeClient{}
	if err := client.WritePresenter(filepath.Join(dir, "presenters", "site_presenter.go"), "go", testPresenter(t, false)); err == nil || !strings.Contains(err.Error(), "TypeScript") {
		t.Errorf("WritePresenter: expected a TypeScript only error, got %v", err)
	}
	if err := client.WritePresenterTest(filepath.Join(dir, "presenters", "site_presenter_test.go"), "go", testPresenter(t, false)); err == nil || !strings.Contains(err.Error(), "TypeScript") {
		t.Errorf("WritePresenterTest: expected a TypeScript only error, got %v", err)
	}
}

func TestMemoryCodeClient_WritePresenterRecordsTheFragments(t *testing.T) {
	client := &c.MemoryCodeClient{}
	path := "presenters/SitePresenter.ts"
	for i := 0; i < 2; i++ {
		if err := client.WritePresenter(path, "typescript", testPresenter(t, true)); err != nil {
			t.Fatal(err)
		}
	}
	for _, symbol := range []string{"SitePresenter", "sitePresenter"} {
		if _, _, err := client.Locate(path, symbol); err != nil {
			t.Errorf("locate %s: %v", symbol, err)
		}
	}
	if got := client.Presenters[path]; got.Name != "SitePresenter" || got.Source == nil {
		t.Errorf("expected the presenter to be recorded, got %+v", got)
	}
	if err := client.WritePresenter(path, "typescript", testPresenter(t, false)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.Locate(path, "sitePresenter"); err == nil {
		t.Errorf("expected the const object to be removed without a source")
	}

	specPath := "presenters/SitePresenter.spec.ts"
	if err := client.WritePresenterTest(specPath, "typescript", testPresenter(t, false)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.Locate(specPath, "SitePresenter"); err != nil {
		t.Errorf("locate spec: %v", err)
	}
	if got := client.PresenterTests[specPath]; got.Name != "SitePresenter" {
		t.Errorf("expected the presenter spec to be recorded, got %+v", got)
	}
}
