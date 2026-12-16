// Copyright matttrach 2026

package ts_ast_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// browserPortsTS declares the ports of the browser fixtures: the photo sender, and the sign-in
// port with its unimplemented class, like a generated port.
const browserPortsTS = `export interface PhotoSender {
    send(token: string, fileName: string, contentType: string, fileUrl: string): Promise<string | undefined>;
}

export interface UploaderSignIn {
    signIn(username: string, password: string): Promise<string | undefined>;
}

export class UnimplementedUploaderSignIn implements UploaderSignIn {
    async signIn(_username: string, _password: string): Promise<string | undefined> {
        throw new Error("not implemented");
    }
}
`

// uploadPhotoTS is shaped like a generated use case taking every input a browser entry gives.
const uploadPhotoTS = `import type { PhotoSender } from "../domain/PhotoSender.ts";

export class UploadPhotoInput {
    readonly token: string;
    readonly fileName: string;
    readonly contentType: string;
    readonly size: number;
    readonly fileUrl: string;

    constructor(init: { token: string; fileName: string; contentType: string; size: number; fileUrl: string }) {
        this.token = init.token;
        this.fileName = init.fileName;
        this.contentType = init.contentType;
        this.size = init.size;
        this.fileUrl = init.fileUrl;
    }
}

export interface UploadPhotoOutput {
    readonly key: string;
}

export class UploadPhotoError extends Error {
    readonly kind: string;

    constructor(kind: string, message: string) {
        super(message);
        this.kind = kind;
    }
}

export class UploadPhoto {
    private readonly send: PhotoSender;

    constructor(send: PhotoSender) {
        this.send = send;
    }

    async execute(input: UploadPhotoInput): Promise<UploadPhotoOutput> {
        if (input.contentType !== "image/jpeg") {
            throw new UploadPhotoError("invalid_input", "jpeg_only");
        }
        const key = await this.send.send(input.token, input.fileName, input.contentType, input.fileUrl);
        if (key === undefined) {
            throw new UploadPhotoError("unauthorized", "the token is not valid");
        }
        return { key };
    }
}
`

// tagPhotoTS is a use case taking some of the inputs, with no dependencies.
const tagPhotoTS = `export class TagPhotoInput {
    readonly fileName: string;
    readonly size: number;

    constructor(init: { fileName: string; size: number }) {
        this.fileName = init.fileName;
        this.size = init.size;
    }
}

export interface TagPhotoOutput {
    readonly key: string;
}

export class TagPhotoError extends Error {
    readonly kind: string;

    constructor(kind: string, message: string) {
        super(message);
        this.kind = kind;
    }
}

export class TagPhoto {
    async execute(input: TagPhotoInput): Promise<TagPhotoOutput> {
        return { key: "tags/" + input.fileName + "/" + input.size };
    }
}
`

// originalsSenderTS reads the environment, like an http_json adapter, and imports nothing from Node.
const originalsSenderTS = `import type { PhotoSender } from "../domain/PhotoSender.ts";

export class OriginalsSender implements PhotoSender {
    /** environment names the environment variables OriginalsSender reads. */
    static readonly environment: readonly string[] = ["ORIGINALS_SENDER_SIGNER_URL"];

    readonly #env: Readonly<Record<string, string | undefined>>;

    constructor(env: Readonly<Record<string, string | undefined>> = process.env) {
        this.#env = env;
    }

    async send(token: string, fileName: string, _contentType: string, _fileUrl: string): Promise<string | undefined> {
        const response = await fetch(this.#env["ORIGINALS_SENDER_SIGNER_URL"] ?? "", { method: "POST", headers: { authorization: "Bearer " + token } });
        return response.status === 401 ? undefined : "uploads/" + fileName;
    }
}
`

// uploaderSrpTS is a hand-written sign-in adapter that reads no environment.
const uploaderSrpTS = `import { UnimplementedUploaderSignIn } from "../domain/PhotoSender.ts";

export class UploaderSrp extends UnimplementedUploaderSignIn {
}
`

// browserRoots are the composition roots of the browser fixtures: every input with a sign-in, some
// inputs without one, and a use case with no input or output.
var browserRoots = []ir.CompositionRoot{
	{
		Name:     "UploadPage",
		UseCases: []ir.UseCaseWiring{{Name: "UploadPhoto", Bindings: map[string]string{"send": "OriginalsSender"}}},
		Entry: &ir.Entry{Kind: ir.EntryBrowser, UseCase: "UploadPhoto", HasInput: true, HasOutput: true, SignIn: "UploaderSrp",
			Inputs: []string{"token", "fileName", "contentType", "size", "fileUrl"}, Environment: []string{"OriginalsSender"}},
	},
	{
		Name:     "TagPage",
		UseCases: []ir.UseCaseWiring{{Name: "TagPhoto"}},
		Entry:    &ir.Entry{Kind: ir.EntryBrowser, UseCase: "TagPhoto", HasInput: true, HasOutput: true, Inputs: []string{"fileName", "size"}},
	},
	{
		Name:     "PingPage",
		UseCases: []ir.UseCaseWiring{{Name: "Ping"}},
		Entry:    &ir.Entry{Kind: ir.EntryBrowser, UseCase: "Ping"},
	},
}

// esbuild returns the path of the sidecar's esbuild binary, skipping the test when it is missing.
func esbuild(t *testing.T) string {
	t.Helper()
	bin, err := filepath.Abs(filepath.Join("sidecar", "node_modules", ".bin", "esbuild"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Skip("esbuild is not installed in the sidecar")
	}
	return bin
}

// runIn runs name with args in dir, failing the test with its output when it fails.
func runIn(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out.String())
	}
	return out.String()
}

func TestGenerateCompositionRootBrowserEntry(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":                `{"type": "module"}`,
		"tsconfig.json":               strings.Replace(entryTSConfig(t), `"include": ["application/**/*.ts", "app/**/*.ts"]`, `"include": ["domain/**/*.ts", "application/**/*.ts", "adapters/**/*.ts", "app/**/*.ts", "test/**/*.ts"]`, 1),
		"test/globals.ts":             "import { describe, it } from \"node:test\";\nObject.assign(globalThis, { describe, it });\n",
		"test/describe.d.ts":          describeDTS,
		"domain/PhotoSender.ts":       browserPortsTS,
		"application/UploadPhoto.ts":  uploadPhotoTS,
		"application/TagPhoto.ts":     tagPhotoTS,
		"application/Ping.ts":         pingTS,
		"adapters/OriginalsSender.ts": originalsSenderTS,
		"adapters/UploaderSrp.ts":     uploaderSrpTS,
		"app/.keep":                   "",
	})
	for _, cr := range browserRoots {
		if err := ts_ast.GenerateCompositionRoot(filepath.Join(root, "app", cr.Name+".ts"), cr); err != nil {
			t.Fatalf("generate %s: %v", cr.Name, err)
		}
		if err := ts_ast.GenerateCompositionRootTest(filepath.Join(root, "app", cr.Name+".spec.ts"), cr); err != nil {
			t.Fatalf("generate %s's test: %v", cr.Name, err)
		}
	}
	upload := readFile(t, filepath.Join(root, "app", "UploadPage.ts"))
	tag := readFile(t, filepath.Join(root, "app", "TagPage.ts"))

	t.Run("Generates the page", func(t *testing.T) {
		if !strings.HasPrefix(upload, "/// <reference lib=\"dom\" />\n") {
			t.Errorf("expected the DOM reference first:\n%s", upload)
		}
		for _, want := range []string{
			"export function attributes(env: Readonly<Record<string, string | undefined>>): Record<string, string> {",
			"export interface PageState {",
			"export type PageEvent =",
			"export function reduce(state: PageState | undefined, event: PageEvent): PageState {",
			"export async function run(state: PageState, dispatch: (event: PageEvent) => PageState, useCase: Pick<UploadPhoto, \"execute\">): Promise<PageState> {",
			"export function mount(root: HTMLElement | null = document.querySelector<HTMLElement>(\"[data-arch-root=\\\"UploadPage\\\"]\")): void {",
			"const names: readonly string[] = [...OriginalsSender.environment];",
			"const signIn = new UploaderSrp();",
			"const useCase = new UploadPhoto(new OriginalsSender(env));",
			"URL.revokeObjectURL(fileUrl);",
			`import { UploaderSrp } from "../adapters/UploaderSrp.ts";`,
		} {
			if !strings.Contains(upload, want) {
				t.Errorf("missing %q in:\n%s", want, upload)
			}
		}
		for _, want := range []string{"const names: readonly string[] = [];", "const useCase = new TagPhoto();", "fileName: next.file.name,", "size: next.file.size,"} {
			if !strings.Contains(tag, want) {
				t.Errorf("missing %q in:\n%s", want, tag)
			}
		}
		for _, unwanted := range []string{"signIn.signIn", "createObjectURL", "contentType:", "current.token"} {
			if strings.Contains(tag, unwanted) {
				t.Errorf("expected no %q in:\n%s", unwanted, tag)
			}
		}
		if ping := readFile(t, filepath.Join(root, "app", "PingPage.ts")); !strings.Contains(ping, "await useCase.execute();") {
			t.Errorf("expected Ping's run to call execute():\n%s", ping)
		}
	})

	t.Run("Type checks", func(t *testing.T) {
		if diagnostics := typeCheckDiagnostics(t, root); diagnostics != "" {
			t.Errorf("expected no diagnostics, got:\n%s", diagnostics)
		}
	})

	t.Run("Tests pass", func(t *testing.T) {
		out := runIn(t, root, "node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts", "--test-reporter=tap", "--test", "app/*.spec.ts")
		if !strings.Contains(out, "# pass 12") || !strings.Contains(out, "# fail 0") {
			t.Errorf("expected the specs to pass:\n%s", out)
		}
	})

	t.Run("Bundles for browsers", func(t *testing.T) {
		bin := esbuild(t)
		for _, cr := range browserRoots {
			out := filepath.Join("dist", cr.Name, cr.Name+".mjs")
			runIn(t, root, bin, filepath.Join("app", cr.Name+".ts"), "--bundle", "--platform=browser", "--format=esm", "--target=es2022", "--outfile="+out, "--log-level=warning")
			if bundle := readFile(t, filepath.Join(root, out)); strings.Contains(bundle, `"node:`) {
				t.Errorf("expected %s's bundle to import nothing from Node", cr.Name)
			}
		}
		writeTarget(t, root, map[string]string{"dist/attributes.mjs": `import { attributes } from "./UploadPage/UploadPage.mjs";
console.log(JSON.stringify(attributes({ ORIGINALS_SENDER_SIGNER_URL: "https://signer.example", OTHER: "x" })));
`})
		if got := strings.TrimSpace(runIn(t, root, "node", filepath.Join("dist", "attributes.mjs"))); got != `{"data-arch-root":"UploadPage","data-env-originals_sender_signer_url":"https://signer.example"}` {
			t.Errorf("unexpected attributes %s", got)
		}
	})

	t.Run("Another entry drops the page", func(t *testing.T) {
		path := filepath.Join(root, "app", "PingPage.ts")
		for _, symbol := range ir.EntrySymbols(ir.EntryBrowser) {
			if _, _, err := ts_ast.RemoveSymbol(path, symbol); err != nil {
				t.Fatal(err)
			}
		}
		cr := ir.CompositionRoot{Name: "PingPage", UseCases: []ir.UseCaseWiring{{Name: "Ping"}}, Entry: &ir.Entry{Kind: ir.EntryCLI, UseCase: "Ping"}}
		if err := ts_ast.GenerateCompositionRoot(path, cr); err != nil {
			t.Fatal(err)
		}
		src := readFile(t, path)
		for _, gone := range []string{"reference lib", "function mount", "function attributes", "PageState", "PageEvent"} {
			if strings.Contains(src, gone) {
				t.Errorf("expected %q to be gone:\n%s", gone, src)
			}
		}
		if !strings.Contains(src, "export async function main(") {
			t.Errorf("expected main:\n%s", src)
		}
	})
}

func TestGenerateCompositionRootTestNeedsABrowserEntry(t *testing.T) {
	cr := ir.CompositionRoot{Name: "Hello", Entry: &ir.Entry{Kind: ir.EntryCLI, UseCase: "Greet"}}
	err := ts_ast.GenerateCompositionRootTest(filepath.Join(t.TempDir(), "Hello.spec.ts"), cr)
	if err == nil || !strings.Contains(err.Error(), "composition root Hello has no browser entry to test") {
		t.Errorf("expected an error, got %v", err)
	}
}
