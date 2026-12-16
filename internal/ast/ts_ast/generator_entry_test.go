// Copyright matttrach 2026

package ts_ast_test

import (
	"bytes"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// greetTS is shaped like a generated use case: Greet has an input and an output, Ping has neither.
const greetTS = `export class GreetInput {
    readonly name: string;
    readonly photoId: string;

    constructor(init: { name: string; photoId: string }) {
        this.name = init.name;
        this.photoId = init.photoId;
    }
}

export interface GreetOutput {
    readonly message: string;
    readonly photoId: string;
    readonly at: Date;
}

export class GreetError extends Error {
    readonly kind: string;

    constructor(kind: string, message: string) {
        super(message);
        this.kind = kind;
    }
}

export class Greet {
    async execute(input: GreetInput): Promise<GreetOutput> {
        if (input.name === "") {
            throw new GreetError("invalid_input", "name is empty");
        }
        if (input.name === "boom") {
            throw new Error("boom");
        }
        if (["unauthorized", "forbidden", "not_found", "conflict"].includes(input.name)) {
            throw new GreetError(input.name, "greeting " + input.name + " failed");
        }
        return { message: "Hello, " + input.name, photoId: input.photoId, at: new Date(0) };
    }
}
`

const pingTS = `export class PingError extends Error {
    readonly kind: string;

    constructor(kind: string, message: string) {
        super(message);
        this.kind = kind;
    }
}

export class Ping {
    async execute(): Promise<void> {
        console.log("pong");
    }
}
`

// entryTSConfig checks application/ and app/ strictly, with Node's types from the sidecar's
// node_modules, which a scaffolded project installs itself.
func entryTSConfig(t *testing.T) string {
	t.Helper()
	typeRoots, err := filepath.Abs(filepath.Join("sidecar", "node_modules", "@types"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer(
		`"include": ["domain/**/*.ts"]`, `"include": ["application/**/*.ts", "app/**/*.ts"]`,
		`"strict": true,`, `"strict": true, "noUnusedLocals": true, "noUnusedParameters": true,`,
		`"types": []`, `"types": ["node"], "typeRoots": [`+strings.ReplaceAll(`"`+filepath.ToSlash(typeRoots)+`"`, `\`, `/`)+`]`,
	).Replace(strictTSConfig)
}

func TestDescribeExecute(t *testing.T) {
	root := t.TempDir()
	writeTarget(t, root, map[string]string{"application/Greet.ts": greetTS, "application/Ping.ts": pingTS})
	testCases := []struct {
		file, class string
		want        ts_ast.ExecuteShape
	}{
		{"Greet.ts", "Greet", ts_ast.ExecuteShape{Found: true, HasInput: true, HasOutput: true, Inputs: []string{"name", "photoId"}}},
		{"Ping.ts", "Ping", ts_ast.ExecuteShape{Found: true}},
		{"Greet.ts", "GreetInput", ts_ast.ExecuteShape{}},
		{"Missing.ts", "Missing", ts_ast.ExecuteShape{}},
	}
	for _, tc := range testCases {
		t.Run(tc.class, func(t *testing.T) {
			got, err := ts_ast.DescribeExecute(filepath.Join(root, "application", tc.file), tc.class)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.want, got, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("unexpected shape (-want +got):\n%s", diff)
			}
		})
	}
}

func TestDescribeAdapter(t *testing.T) {
	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"adapters/Sender.ts": `import type { Readable } from "node:stream";
import { Unimplemented } from "../domain/Sender.ts";
import * as fs from "node:fs";

export class Sender extends Unimplemented {
    static readonly environment: readonly string[] = ["BASE_URL"];
    static other = 1;
}
`,
		"adapters/Plain.ts": "export class Plain {\n    environment = [];\n}\n",
	})
	testCases := []struct {
		file, class string
		want        ts_ast.AdapterShape
	}{
		{"Sender.ts", "Sender", ts_ast.AdapterShape{Found: true, Imports: []string{"../domain/Sender.ts", "node:fs"}, Environment: true}},
		{"Plain.ts", "Plain", ts_ast.AdapterShape{Found: true}},
		{"Plain.ts", "Other", ts_ast.AdapterShape{}},
		{"Missing.ts", "Missing", ts_ast.AdapterShape{}},
	}
	for _, tc := range testCases {
		t.Run(tc.file+"/"+tc.class, func(t *testing.T) {
			got, err := ts_ast.DescribeAdapter(filepath.Join(root, "adapters", tc.file), tc.class)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.want, got, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("unexpected shape (-want +got):\n%s", diff)
			}
		})
	}
}

// runEntry runs app/<file> with Node, returning stdout, stderr and the exit code.
func runEntry(t *testing.T, root, file, stdin string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command("node", append([]string{"--experimental-transform-types", "--no-warnings", filepath.Join("app", file)}, args...)...)
	cmd.Dir = root
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return stdout.String(), stderr.String(), 0
	case errors.As(err, &exitErr):
		return stdout.String(), stderr.String(), exitErr.ExitCode()
	default:
		t.Fatalf("running %s: %v", file, err)
		return "", "", 0
	}
}

func TestGenerateCompositionRootCLIEntry(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":         `{"type": "module"}`,
		"tsconfig.json":        entryTSConfig(t),
		"app/.keep":            "",
		"application/Greet.ts": greetTS,
		"application/Ping.ts":  pingTS,
	})
	greetPath := filepath.Join(root, "app", "Hello.ts")
	greet := ir.CompositionRoot{
		Name:     "Hello",
		UseCases: []ir.UseCaseWiring{{Name: "Greet"}},
		Entry:    &ir.Entry{Kind: ir.EntryCLI, UseCase: "Greet", HasInput: true, HasOutput: true},
	}
	if err := ts_ast.GenerateCompositionRoot(greetPath, greet); err != nil {
		t.Fatal(err)
	}
	pingPath := filepath.Join(root, "app", "Pinger.ts")
	ping := ir.CompositionRoot{
		Name:     "Pinger",
		UseCases: []ir.UseCaseWiring{{Name: "Ping"}},
		Entry:    &ir.Entry{Kind: ir.EntryCLI, UseCase: "Ping"},
	}
	if err := ts_ast.GenerateCompositionRoot(pingPath, ping); err != nil {
		t.Fatal(err)
	}
	src := readFile(t, greetPath)

	t.Run("Generates main and its guard", func(t *testing.T) {
		for _, want := range []string{
			`import { Greet, GreetInput, GreetError } from "../application/Greet.ts";`,
			"export async function main(args: string[]): Promise<number> {",
			"const output = await app.greet.execute(new GreetInput(init as ConstructorParameters<typeof GreetInput>[0]));",
			"if (import.meta.main) {\n    process.exitCode = await main(process.argv.slice(2));\n}",
		} {
			if !strings.Contains(src, want) {
				t.Errorf("missing %q in:\n%s", want, src)
			}
		}
		if pingSrc := readFile(t, pingPath); !strings.Contains(pingSrc, "await app.ping.execute();") ||
			strings.Contains(pingSrc, "camelKeys") || strings.Contains(pingSrc, "snakeKeys") {
			t.Errorf("expected Ping's main to call execute() without JSON helpers:\n%s", pingSrc)
		}
	})

	t.Run("Type checks", func(t *testing.T) {
		assertTypeChecks(t, root)
	})

	t.Run("Runs the use case", func(t *testing.T) {
		testCases := []struct {
			name, stdin      string
			args             []string
			wantOut, wantErr string
			wantCode         int
		}{
			{"argument", "", []string{`{"name":"Ann","photo_id":"p1"}`},
				`{"message":"Hello, Ann","photo_id":"p1","at":"1970-01-01T00:00:00.000Z"}` + "\n", "", 0},
			{"stdin", `{"name":"Bo","photo_id":"p2"}`, nil,
				`{"message":"Hello, Bo","photo_id":"p2","at":"1970-01-01T00:00:00.000Z"}` + "\n", "", 0},
			{"use case failure", "", []string{`{"name":""}`}, "", `{"kind":"invalid_input","message":"name is empty"}` + "\n", 1},
			{"other failure", "", []string{`{"name":"boom"}`}, "", `{"kind":"internal","message":"boom"}` + "\n", 1},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				out, errOut, code := runEntry(t, root, "Hello.ts", tc.stdin, tc.args...)
				if out != tc.wantOut || errOut != tc.wantErr || code != tc.wantCode {
					t.Errorf("got stdout %q, stderr %q, code %d; want %q, %q, %d", out, errOut, code, tc.wantOut, tc.wantErr, tc.wantCode)
				}
			})
		}
		_, errOut, code := runEntry(t, root, "Hello.ts", "", "not json")
		if code != 1 || !strings.HasPrefix(errOut, `{"kind":"invalid_input","message":"the input is not JSON: `) {
			t.Errorf("expected invalid JSON to fail with invalid_input, got code %d, stderr %q", code, errOut)
		}
		if out, errOut, code := runEntry(t, root, "Pinger.ts", ""); out != "pong\n" || errOut != "" || code != 0 {
			t.Errorf("expected Ping to run, got stdout %q, stderr %q, code %d", out, errOut, code)
		}
	})

	t.Run("Importing the root does not run main", func(t *testing.T) {
		writeTarget(t, root, map[string]string{"app/import.ts": "import { createHello } from \"./Hello.ts\";\n\nconsole.log(typeof createHello);\n"})
		if out, errOut, code := runEntry(t, root, "import.ts", ""); out != "function\n" || errOut != "" || code != 0 {
			t.Errorf("got stdout %q, stderr %q, code %d", out, errOut, code)
		}
	})

	t.Run("main owns its guard", func(t *testing.T) {
		start, end, found, err := ts_ast.LocateSymbol(greetPath, "main")
		if err != nil || !found {
			t.Fatalf("expected main, got found=%v err=%v", found, err)
		}
		lines := strings.Split(src, "\n")
		if got := strings.Join(lines[start-1:end], "\n"); !strings.HasPrefix(got, "/**") || !strings.HasSuffix(got, "process.exitCode = await main(process.argv.slice(2));\n}") {
			t.Errorf("expected main's span to run from its comment to its guard, got:\n%s", got)
		}
		if removed, _, err := ts_ast.RemoveSymbol(greetPath, "main"); err != nil || !removed {
			t.Fatalf("expected main removed, got removed=%v err=%v", removed, err)
		}
		after := readFile(t, greetPath)
		for _, gone := range []string{"import.meta.main", "GreetInput", "GreetError", "function main"} {
			if strings.Contains(after, gone) {
				t.Errorf("expected %q to be gone:\n%s", gone, after)
			}
		}
		if !strings.Contains(after, "export function createHello(): Hello") {
			t.Errorf("expected the rest of the root to stay:\n%s", after)
		}
	})
}
