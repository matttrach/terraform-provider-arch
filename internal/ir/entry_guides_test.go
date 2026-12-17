// Copyright matttrach 2026

package ir_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// guidesDir holds the guides tfplugindocs copies into docs/guides.
const guidesDir = "../../templates/guides"

// TestEntryGuides checks that every entry kind has a guide, listed in the entry kinds overview,
// that the browser guide names every browser input, and that there is no guide for an entry kind
// that doesn't exist.
func TestEntryGuides(t *testing.T) {
	overview, err := os.ReadFile(filepath.Join(guidesDir, "entry-kinds.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range ir.EntryKinds {
		file := "entry-kind-" + kind + ".md"
		if !strings.Contains(string(overview), "]("+file+")") {
			t.Errorf("entry-kinds.md doesn't link to %s", file)
		}
		if _, err := os.Stat(filepath.Join(guidesDir, file)); err != nil {
			t.Errorf("every entry kind needs a guide: %v", err)
		}
	}

	browser, err := os.ReadFile(filepath.Join(guidesDir, "entry-kind-"+ir.EntryBrowser+".md"))
	if err != nil {
		t.Fatal(err)
	}
	for name := range ir.BrowserInputs {
		if !strings.Contains(string(browser), "`"+name+"`") {
			t.Errorf("entry-kind-browser.md doesn't name the input %s", name)
		}
	}

	files, err := filepath.Glob(filepath.Join(guidesDir, "entry-kind-*.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		kind := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(file), "entry-kind-"), ".md")
		if !slices.Contains(ir.EntryKinds, kind) {
			t.Errorf("%s is the guide of no entry kind", filepath.Base(file))
		}
	}
}
