// Copyright matttrach 2026

package ts_ast_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/kinds"
)

// kindTSConfig checks the domain, the adapters and their specs with the strictest options and
// Node's types, like a scaffolded project installs.
func kindTSConfig(t *testing.T) string {
	t.Helper()
	return strings.NewReplacer(
		`"include": ["application/**/*.ts", "app/**/*.ts"]`, `"include": ["domain/**/*.ts", "adapters/**/*.ts", "test/**/*.ts"]`,
	).Replace(entryTSConfig(t))
}

const describeDTS = `declare function describe(name: string, fn: () => void | Promise<void>): void;
declare function it(name: string, fn: () => void | Promise<void>): void;
`

// kindTarget generates the port, a kind adapter and its spec in a new target, and returns its root.
func kindTarget(t *testing.T, port ir.Port, adapter ir.Adapter) string {
	t.Helper()
	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":                     `{"type": "module"}`,
		"tsconfig.json":                    kindTSConfig(t),
		"test/globals.ts":                  "import { describe, it } from \"node:test\";\nObject.assign(globalThis, { describe, it });\n",
		"test/describe.d.ts":               describeDTS,
		"adapters/.keep":                   "",
		"domain/" + port.Domain + "/.keep": "",
	})
	portPath := filepath.Join(root, "domain", port.Domain, port.Name+".ts")
	if err := ts_ast.GeneratePort(portPath, port); err != nil {
		t.Fatalf("generate port: %v", err)
	}
	if err := ts_ast.GeneratePortUnimplemented(portPath, port); err != nil {
		t.Fatalf("generate unimplemented: %v", err)
	}
	if err := ts_ast.GenerateAdapter(filepath.Join(root, "adapters", adapter.Name+".ts"), adapter); err != nil {
		t.Fatalf("generate adapter: %v", err)
	}
	if err := ts_ast.GenerateAdapterTest(filepath.Join(root, "adapters", adapter.Name+".spec.ts"), adapter); err != nil {
		t.Fatalf("generate adapter test: %v", err)
	}
	return root
}

func typeCheckDiagnostics(t *testing.T, root string) string {
	t.Helper()
	diagnostics, err := ts_ast.TypeCheck(root, append(archLayers, "test"))
	if err != nil {
		t.Fatalf("type check: %v", err)
	}
	return strings.Join(diagnostics, "\n")
}

func TestGenerateAdapterHTTPJSON(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	port := ir.Port{Name: "WeatherClient", Domain: "weather", Methods: []ir.Method{
		method(t, "Get", "string", true, [2]string{"path", "string"}),
		method(t, "Post", "string", false, [2]string{"path", "string"}, [2]string{"body", "string"}),
		method(t, "Forecast", "int", false),
	}}
	adapter := ir.Adapter{Name: "WeatherAPI", Port: port.Name, Domain: port.Domain, Type: "http", Kind: kinds.HTTPJSON,
		Config: map[string]string{"timeout_ms": "2500"}}
	root := kindTarget(t, port, adapter)
	src := readFile(t, filepath.Join(root, "adapters", "WeatherAPI.ts"))

	t.Run("Generates a working adapter", func(t *testing.T) {
		for _, want := range []string{
			`import { UnimplementedWeatherClient } from "../domain/weather/WeatherClient.ts";`,
			"export class WeatherAPI extends UnimplementedWeatherClient {",
			"constructor(env: Readonly<Record<string, string | undefined>> = process.env, fetchFn: typeof fetch = fetch) {",
			"override async get(path: string): Promise<string | undefined> {",
			"override async post(path: string, body: string): Promise<string> {",
			`this.#env["WEATHER_API_BASE_URL"]`,
			"AbortSignal.timeout(2500)",
		} {
			if !strings.Contains(src, want) {
				t.Errorf("missing %q in:\n%s", want, src)
			}
		}
	})

	t.Run("Type checks", func(t *testing.T) {
		if diagnostics := typeCheckDiagnostics(t, root); diagnostics != "" {
			t.Errorf("expected no diagnostics, got:\n%s\n%s", diagnostics, src)
		}
	})

	t.Run("The generated spec passes", func(t *testing.T) {
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
			"--test-reporter=tap", "--test", "adapters/WeatherAPI.spec.ts")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "# pass 6") || !strings.Contains(string(out), "# fail 0") {
			t.Errorf("expected 6 passing tests, got err=%v:\n%s\n%s", err, out, readFile(t, filepath.Join(root, "adapters", "WeatherAPI.spec.ts")))
		}
	})

	t.Run("The default timeout applies without config", func(t *testing.T) {
		path := writeTS(t, "")
		bare := adapter
		bare.Config = nil
		if err := ts_ast.GenerateAdapter(path, bare); err != nil {
			t.Fatal(err)
		}
		if src := readFile(t, path); !strings.Contains(src, "AbortSignal.timeout(10000)") {
			t.Errorf("expected the default timeout:\n%s", src)
		}
	})

	t.Run("Rejects an invalid config", func(t *testing.T) {
		bad := adapter
		bad.Config = map[string]string{"timeout_ms": "1); evil("}
		if err := ts_ast.GenerateAdapter(writeTS(t, ""), bad); err == nil || !strings.Contains(err.Error(), "timeout_ms") {
			t.Errorf("expected a timeout_ms error, got %v", err)
		}
	})

	t.Run("Removing the spec block empties the file", func(t *testing.T) {
		path := filepath.Join(root, "adapters", "WeatherAPI.spec.ts")
		removed, empty, err := ts_ast.RemoveSymbol(path, adapter.Name)
		if err != nil || !removed || !empty {
			t.Errorf("expected removed and empty, got removed=%v empty=%v err=%v", removed, empty, err)
		}
	})

	t.Run("A port that declares a method differently fails the type check", func(t *testing.T) {
		wrong := port
		wrong.Methods = []ir.Method{
			method(t, "Get", "int", false, [2]string{"path", "string"}),
			port.Methods[1],
		}
		if diagnostics := typeCheckDiagnostics(t, kindTarget(t, wrong, adapter)); !strings.Contains(diagnostics, "TS2416") {
			t.Errorf("expected TS2416, got:\n%s", diagnostics)
		}
	})

	t.Run("A port that lacks a method fails the type check", func(t *testing.T) {
		missing := port
		missing.Methods = port.Methods[1:]
		if diagnostics := typeCheckDiagnostics(t, kindTarget(t, missing, adapter)); !strings.Contains(diagnostics, "TS4113") {
			t.Errorf("expected TS4113, got:\n%s", diagnostics)
		}
	})
}

func TestEveryKindHasARenderer(t *testing.T) {
	for _, name := range kinds.Names() {
		adapter := ir.Adapter{Name: "Thing", Port: "ThingPort", Domain: "things", Type: "x", Kind: name}
		if err := ts_ast.GenerateAdapter(writeTS(t, ""), adapter); err != nil {
			t.Errorf("kind %s: %v", name, err)
		}
		if err := ts_ast.GenerateAdapterTest(writeTS(t, ""), adapter); err != nil {
			t.Errorf("kind %s test: %v", name, err)
		}
	}
	unknown := ir.Adapter{Name: "Thing", Port: "ThingPort", Domain: "things", Type: "x", Kind: "bogus"}
	if err := ts_ast.GenerateAdapter(writeTS(t, ""), unknown); err == nil || !strings.Contains(err.Error(), `"bogus"`) {
		t.Errorf("expected an unknown kind error, got %v", err)
	}
}
