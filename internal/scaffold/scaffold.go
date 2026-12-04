// Copyright matttrach 2026

// Package scaffold renders the files of a new, empty project that the provider can generate
// code into: the module or package manifest, the compiler configuration, and the test harness
// the provider verifies generated code with. It only renders; writing and installing belong to
// the caller.
package scaffold

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"

	"golang.org/x/mod/module"

	"github.com/matttrach/terraform-provider-arch/internal/catalog"
)

// Spec describes the project to scaffold.
type Spec struct {
	// Language is "go" or "typescript".
	Language string
	// Module is the Go module path or the npm package name.
	Module string
	// Workspaces are npm workspace paths or globs, relative to the project. TypeScript only.
	Workspaces []string
}

// File is one rendered file. Path is relative to the project root and uses forward slashes.
type File struct {
	Path    string
	Content []byte
}

// TestCommand runs every spec in a TypeScript project with Node's built-in test runner. Node
// strips the types itself, so the project needs no build step and no test framework.
const TestCommand = `node --experimental-transform-types --no-warnings --import ./test/globals.ts --test "**/*.spec.ts"`

// Manifest returns the file that marks the root of a project in the language: go.mod or package.json.
func Manifest(language string) string {
	if language == "typescript" {
		return "package.json"
	}
	return "go.mod"
}

// Validate reports why the spec can't be scaffolded, or nil.
func Validate(spec Spec) error {
	switch spec.Language {
	case "go":
		if err := module.CheckImportPath(spec.Module); err != nil {
			return fmt.Errorf("module %q is not a valid Go module path: %w", spec.Module, err)
		}
		if len(spec.Workspaces) > 0 {
			return fmt.Errorf("workspaces are only supported for TypeScript projects")
		}
	case "typescript":
		if err := checkPackageName(spec.Module); err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, w := range spec.Workspaces {
			if err := checkWorkspace(w); err != nil {
				return err
			}
			if seen[w] {
				return fmt.Errorf("workspace %q is listed twice", w)
			}
			seen[w] = true
		}
	default:
		return fmt.Errorf("unsupported language %q: expected go or typescript", spec.Language)
	}
	return nil
}

// Files renders the project's files, in a fixed order. The same spec always renders the same bytes.
func Files(spec Spec) ([]File, error) {
	if err := Validate(spec); err != nil {
		return nil, err
	}
	if spec.Language == "go" {
		return []File{{Path: "go.mod", Content: goMod(spec)}}, nil
	}
	pkg, err := packageJSON(spec)
	if err != nil {
		return nil, err
	}
	return []File{
		{Path: "package.json", Content: pkg},
		{Path: "tsconfig.json", Content: []byte(tsconfig)},
		{Path: "test/globals.ts", Content: []byte(globalsTS)},
		{Path: "test/describe.d.ts", Content: []byte(globalsDTS)},
		{Path: "test/load.spec.ts", Content: []byte(loadSpecTS)},
	}, nil
}

func goMod(spec Spec) []byte {
	return []byte(fmt.Sprintf("module %s\n\ngo %s\n", spec.Module, catalog.Go))
}

// packageManifest is package.json; the struct fixes the field order, and encoding/json sorts the
// dependency map, so the output is deterministic.
type packageManifest struct {
	Name            string            `json:"name"`
	Private         bool              `json:"private"`
	Type            string            `json:"type"`
	Scripts         map[string]string `json:"scripts"`
	Workspaces      []string          `json:"workspaces,omitempty"`
	DevDependencies map[string]string `json:"devDependencies"`
}

func packageJSON(spec Spec) ([]byte, error) {
	m := packageManifest{
		Name:            spec.Module,
		Private:         true,
		Type:            "module",
		Scripts:         map[string]string{"test": TestCommand},
		Workspaces:      spec.Workspaces,
		DevDependencies: catalog.DevDependencies(),
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return nil, fmt.Errorf("rendering package.json: %w", err)
	}
	return buf.Bytes(), nil
}

// packageName is npm's rule for package names: lowercase, URL-safe, optionally scoped.
var packageName = regexp.MustCompile(`^(@[a-z0-9-~][a-z0-9-._~]*/)?[a-z0-9-~][a-z0-9-._~]*$`)

func checkPackageName(name string) error {
	if len(name) == 0 || len(name) > 214 || !packageName.MatchString(name) {
		return fmt.Errorf("module %q is not a valid npm package name: use lowercase letters, digits, '-', '.', '_' or '~', optionally scoped as @scope/name, at most 214 characters", name)
	}
	return nil
}

// checkWorkspace accepts a relative path or glob that stays inside the project.
func checkWorkspace(w string) error {
	clean := path.Clean(w)
	if w == "" || strings.Contains(w, `\`) || path.IsAbs(w) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("workspace %q must be a relative path inside the project, using forward slashes", w)
	}
	return nil
}

// tsconfig matches the defaults the provider type-checks a target without a tsconfig.json with,
// except that it lists Node's types: TypeScript 6 and later load no @types packages unless they
// are listed, and the project's programs (cli entries, test/load.spec.ts) use Node's APIs.
// Generated value imports carry a .ts extension, so Node's type stripping can run them unbuilt.
const tsconfig = `{
  "compilerOptions": {
    "strict": true,
    "noEmit": true,
    "skipLibCheck": true,
    "target": "ES2022",
    "module": "ESNext",
    "moduleResolution": "Bundler",
    "allowImportingTsExtensions": true,
    "types": ["node"]
  },
  "include": ["**/*.ts"],
  "exclude": ["node_modules", "**/node_modules"]
}
`

const globalsTS = `// The generated specs call describe/it as globals (Jest style).
// Expose node:test's versions so the project needs no test framework.
import { describe, it } from "node:test";

Object.assign(globalThis, { describe, it });
`

// globalsDTS is written to test/describe.d.ts: TypeScript skips a .d.ts beside a .ts file of the
// same name, so test/globals.d.ts would never be type-checked.
const globalsDTS = `// Types for the describe/it globals test/globals.ts installs.
declare function describe(name: string, fn: () => void | Promise<void>): void;
declare function it(name: string, fn: () => void | Promise<void>): void;
`

const loadSpecTS = `// Imports every non-spec module in the project, so a project holding only entities
// (and therefore no generated specs) still has its generated code loaded and checked.
import { readdirSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const root = join(import.meta.dirname, "..");

// modules lists the project's modules, skipping dependencies, hidden directories and test/.
function modules(dir: string, rel: string[] = []): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const name = entry.name;
    if (name === "node_modules" || name.startsWith(".") || (rel.length === 0 && name === "test")) {
      return [];
    }
    if (entry.isDirectory()) {
      return modules(join(dir, name), [...rel, name]);
    }
    const isModule = name.endsWith(".ts") && !name.endsWith(".spec.ts") && !name.endsWith(".d.ts");
    return isModule ? [[...rel, name].join("/")] : [];
  });
}

describe("project modules", () => {
  for (const file of modules(root).sort()) {
    it(` + "`loads ${file}`" + `, async () => {
      await import(pathToFileURL(join(root, file)).href);
    });
  }
});
`
