// Copyright matttrach 2026

package kinds

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// guidesDir holds the guides tfplugindocs copies into docs/guides.
const guidesDir = "../../templates/guides"

// TestGuides checks that every kind has a guide, listed in the adapter kinds overview, that names
// its methods, settings with their defaults, and environment keys, and says whether it runs in
// browsers, and that there is no guide for a kind that doesn't exist.
func TestGuides(t *testing.T) {
	overview, err := os.ReadFile(filepath.Join(guidesDir, "adapter-kinds.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range Names() {
		kind, _ := Get(name)
		file := "adapter-kind-" + name + ".md"
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(string(overview), "]("+file+")") {
				t.Errorf("adapter-kinds.md doesn't link to %s", file)
			}
			data, err := os.ReadFile(filepath.Join(guidesDir, file))
			if err != nil {
				t.Fatalf("every kind needs a guide: %v", err)
			}
			guide := string(data)
			var want []string
			for _, method := range kind.Methods {
				want = append(want, "`"+method.Name+"(")
			}
			for _, setting := range kind.Settings {
				want = append(want, "`"+setting.Name+"`")
				if setting.Default != "" {
					want = append(want, "`"+setting.Default+"`")
				}
			}
			for _, env := range kind.Env {
				want = append(want, "`"+env.Key+"`")
			}
			if kind.Browser {
				want = append(want, "static readonly environment")
			} else {
				want = append(want, "doesn't run in browsers")
			}
			for _, s := range want {
				if !strings.Contains(guide, s) {
					t.Errorf("%s doesn't contain %s", file, s)
				}
			}
		})
	}

	files, err := filepath.Glob(filepath.Join(guidesDir, "adapter-kind-*.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(file), "adapter-kind-"), ".md")
		if _, ok := Get(name); !ok {
			t.Errorf("%s is the guide of no kind", filepath.Base(file))
		}
	}
}
