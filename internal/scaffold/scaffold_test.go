// Copyright matttrach 2026

package scaffold_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/catalog"
	"github.com/matttrach/terraform-provider-arch/internal/scaffold"
)

func TestFiles_Go(t *testing.T) {
	files, err := scaffold.Files(scaffold.Spec{Language: "go", Module: "example.com/birds"})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Path != "go.mod" {
		t.Fatalf("expected only go.mod, got %v", paths(files))
	}
	want := "module example.com/birds\n\ngo " + catalog.Go + "\n"
	if got := string(files[0].Content); got != want {
		t.Errorf("go.mod:\ngot  %q\nwant %q", got, want)
	}
}

func TestFiles_TypeScript(t *testing.T) {
	files, err := scaffold.Files(scaffold.Spec{Language: "typescript", Module: "@birds/site", Workspaces: []string{"packages/*"}})
	if err != nil {
		t.Fatal(err)
	}
	wantPaths := []string{"package.json", "tsconfig.json", "test/globals.ts", "test/describe.d.ts", "test/load.spec.ts"}
	if got := paths(files); strings.Join(got, ",") != strings.Join(wantPaths, ",") {
		t.Fatalf("paths: got %v, want %v", got, wantPaths)
	}
	want := `{
  "name": "@birds/site",
  "private": true,
  "type": "module",
  "scripts": {
    "test": "node --experimental-transform-types --no-warnings --import ./test/globals.ts --test \"**/*.spec.ts\""
  },
  "workspaces": [
    "packages/*"
  ],
  "devDependencies": {
    "@types/node": "` + catalog.NodeTypes + `",
    "esbuild": "` + catalog.ESBuild + `",
    "typescript": "` + catalog.TypeScript + `"
  }
}
`
	if got := string(files[0].Content); got != want {
		t.Errorf("package.json:\ngot\n%s\nwant\n%s", got, want)
	}
	// TypeScript 6 and later load no @types packages unless they are listed, and the project's
	// generated programs (and test/load.spec.ts) use Node's types.
	if !bytes.Contains(files[1].Content, []byte(`"types": ["node"]`)) {
		t.Errorf("expected tsconfig.json to list Node's types, got:\n%s", files[1].Content)
	}
}

// Without workspaces, package.json has no workspaces field, so the project is not a workspace root.
func TestFiles_TypeScriptWithoutWorkspaces(t *testing.T) {
	files, err := scaffold.Files(scaffold.Spec{Language: "typescript", Module: "birds"})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(files[0].Content, []byte("workspaces")) {
		t.Errorf("unexpected workspaces field:\n%s", files[0].Content)
	}
}

func TestFiles_Deterministic(t *testing.T) {
	spec := scaffold.Spec{Language: "typescript", Module: "birds", Workspaces: []string{"a", "b"}}
	first, _ := scaffold.Files(spec)
	for i := 0; i < 20; i++ {
		again, _ := scaffold.Files(spec)
		for j := range first {
			if !bytes.Equal(first[j].Content, again[j].Content) {
				t.Fatalf("%s rendered differently", first[j].Path)
			}
		}
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name string
		spec scaffold.Spec
		ok   bool
	}{
		{"go module", scaffold.Spec{Language: "go", Module: "github.com/acme/birds"}, true},
		{"go single element", scaffold.Spec{Language: "go", Module: "birds"}, true},
		{"go bad path", scaffold.Spec{Language: "go", Module: "Birds Site"}, false},
		{"go empty", scaffold.Spec{Language: "go", Module: ""}, false},
		{"go workspaces", scaffold.Spec{Language: "go", Module: "birds", Workspaces: []string{"a"}}, false},
		{"ts name", scaffold.Spec{Language: "typescript", Module: "bird-site"}, true},
		{"ts scoped", scaffold.Spec{Language: "typescript", Module: "@acme/bird-site"}, true},
		{"ts upper", scaffold.Spec{Language: "typescript", Module: "BirdSite"}, false},
		{"ts leading dot", scaffold.Spec{Language: "typescript", Module: ".birds"}, false},
		{"ts too long", scaffold.Spec{Language: "typescript", Module: strings.Repeat("a", 215)}, false},
		{"ts workspace glob", scaffold.Spec{Language: "typescript", Module: "b", Workspaces: []string{"packages/*"}}, true},
		{"ts workspace parent", scaffold.Spec{Language: "typescript", Module: "b", Workspaces: []string{"../other"}}, false},
		{"ts workspace absolute", scaffold.Spec{Language: "typescript", Module: "b", Workspaces: []string{"/abs"}}, false},
		{"ts workspace dot", scaffold.Spec{Language: "typescript", Module: "b", Workspaces: []string{"."}}, false},
		{"ts workspace backslash", scaffold.Spec{Language: "typescript", Module: "b", Workspaces: []string{`a\b`}}, false},
		{"ts workspace duplicate", scaffold.Spec{Language: "typescript", Module: "b", Workspaces: []string{"a", "a"}}, false},
		{"unknown language", scaffold.Spec{Language: "rust", Module: "b"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := scaffold.Validate(tc.spec)
			if tc.ok && err != nil {
				t.Errorf("expected valid, got %v", err)
			}
			if !tc.ok && err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestManifest(t *testing.T) {
	if got := scaffold.Manifest("go"); got != "go.mod" {
		t.Errorf("go: got %q", got)
	}
	if got := scaffold.Manifest("typescript"); got != "package.json" {
		t.Errorf("typescript: got %q", got)
	}
}

// A scaffolded TypeScript project runs its own suite with nothing installed: the load spec
// imports every module, and a broken module fails it.
func TestFiles_TypeScriptSuiteRuns(t *testing.T) {
	if _, err := exec.LookPath("npm"); err != nil {
		t.Skip("npm is not installed")
	}
	dir := t.TempDir()
	files, err := scaffold.Files(scaffold.Spec{Language: "typescript", Module: "birds"})
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, files)
	write(t, dir, []scaffold.File{
		{Path: "domain/birds/Bird.ts", Content: []byte("export class Bird { constructor(public readonly name: string) {} }\n")},
		{Path: "node_modules/broken/index.ts", Content: []byte("throw new Error('dependencies are not project modules');\n")},
	})
	out, err := npmTest(dir)
	if err != nil {
		t.Fatalf("npm test failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "loads domain/birds/Bird.ts") {
		t.Errorf("expected the load spec to import domain/birds/Bird.ts:\n%s", out)
	}

	write(t, dir, []scaffold.File{{Path: "domain/birds/Broken.ts", Content: []byte("throw new Error('broken');\n")}})
	if out, err := npmTest(dir); err == nil {
		t.Errorf("expected npm test to fail on a broken module:\n%s", out)
	}
}

func npmTest(dir string) (string, error) {
	cmd := exec.Command("npm", "test")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func write(t *testing.T, dir string, files []scaffold.File) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, f.Content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func paths(files []scaffold.File) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}
