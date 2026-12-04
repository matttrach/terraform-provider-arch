// Copyright matttrach 2026

package ts_ast_test

import (
	"encoding/base64"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/matttrach/terraform-provider-arch/internal/ast/ts_ast"
	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// httpResponse is what a generated lambda_http handler returns.
type httpResponse struct {
	StatusCode int               `json:"statusCode"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
}

// driveTS calls the handler of app/<root>.ts with each event in its first argument (a JSON array)
// and prints the responses as a JSON array.
const driveTS = `const [file, events] = process.argv.slice(2);
const { handler } = await import(file);
const responses = [];
for (const event of JSON.parse(events)) {
    responses.push(await handler(event));
}
console.log(JSON.stringify(responses));
`

// invoke runs the handler of app/<file> with events, returning its responses and what it logged.
func invoke(t *testing.T, root, file string, events ...map[string]any) ([]httpResponse, string) {
	t.Helper()
	b, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, code := runEntry(t, root, "drive.mjs", "", "./"+file, string(b))
	if code != 0 {
		t.Fatalf("driving %s: code %d, stderr %s", file, code, errOut)
	}
	// The use case may print to stdout too; the driver prints the responses last.
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var responses []httpResponse
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &responses); err != nil {
		t.Fatalf("decoding %q: %v", out, err)
	}
	return responses, errOut
}

// signTS is shaped like a generated use case whose input and output have maps with keys that are
// not identifiers, such as the fields of a presigned POST.
const signTS = `export class SignInput {
    readonly fileName: string;
    readonly extra: Record<string, string>;

    constructor(init: { fileName: string; extra: Record<string, string> }) {
        this.fileName = init.fileName;
        this.extra = init.extra;
    }
}

export interface SignOutput {
    readonly uploadUrl: string;
    readonly fields: Record<string, string>;
}

export class SignError extends Error {
    readonly kind: string;

    constructor(kind: string, message: string) {
        super(message);
        this.kind = kind;
    }
}

export class Sign {
    async execute(input: SignInput): Promise<SignOutput> {
        return { uploadUrl: "https://u", fields: { ...input.extra, key: input.fileName, "X-Amz-Signature": "sig" } };
    }
}
`

func TestGenerateCompositionRootLambdaHTTPEntry(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":         `{"type": "module"}`,
		"tsconfig.json":        entryTSConfig(t),
		"app/drive.mjs":        driveTS,
		"application/Greet.ts": greetTS,
		"application/Ping.ts":  pingTS,
		"application/Sign.ts":  signTS,
	})
	apiPath := filepath.Join(root, "app", "Api.ts")
	api := ir.CompositionRoot{
		Name:     "Api",
		UseCases: []ir.UseCaseWiring{{Name: "Greet"}},
		Entry:    &ir.Entry{Kind: ir.EntryLambdaHTTP, UseCase: "Greet", HasInput: true, HasOutput: true},
	}
	if err := ts_ast.GenerateCompositionRoot(apiPath, api); err != nil {
		t.Fatal(err)
	}
	pingPath := filepath.Join(root, "app", "PingApi.ts")
	ping := ir.CompositionRoot{
		Name:     "PingApi",
		UseCases: []ir.UseCaseWiring{{Name: "Ping"}},
		Entry:    &ir.Entry{Kind: ir.EntryLambdaHTTP, UseCase: "Ping"},
	}
	if err := ts_ast.GenerateCompositionRoot(pingPath, ping); err != nil {
		t.Fatal(err)
	}
	signPath := filepath.Join(root, "app", "SignApi.ts")
	sign := ir.CompositionRoot{
		Name:     "SignApi",
		UseCases: []ir.UseCaseWiring{{Name: "Sign"}},
		Entry:    &ir.Entry{Kind: ir.EntryLambdaHTTP, UseCase: "Sign", HasInput: true, HasOutput: true},
	}
	if err := ts_ast.GenerateCompositionRoot(signPath, sign); err != nil {
		t.Fatal(err)
	}
	src := readFile(t, apiPath)

	t.Run("Generates handler", func(t *testing.T) {
		for _, want := range []string{
			`import { Greet, GreetInput, GreetError } from "../application/Greet.ts";`,
			"export async function handler(event: {",
			"const output = await app.greet.execute(new GreetInput(init as ConstructorParameters<typeof GreetInput>[0]));",
			"invalid_input: 400, unauthorized: 401, forbidden: 403, not_found: 404, conflict: 409",
		} {
			if !strings.Contains(src, want) {
				t.Errorf("missing %q in:\n%s", want, src)
			}
		}
		if strings.Contains(src, "import.meta.main") || strings.Contains(src, "function main") {
			t.Errorf("expected no cli entry in:\n%s", src)
		}
	})

	t.Run("Type checks", func(t *testing.T) {
		assertTypeChecks(t, root)
	})

	t.Run("Responds to requests", func(t *testing.T) {
		json200 := map[string]string{"content-type": "application/json"}
		hello := func(name, photo string) httpResponse {
			return httpResponse{200, json200, `{"message":"Hello, ` + name + `","photo_id":"` + photo + `","at":"1970-01-01T00:00:00.000Z"}`}
		}
		failure := func(status int, kind, message string) httpResponse {
			return httpResponse{status, json200, `{"kind":"` + kind + `","message":"` + message + `"}`}
		}
		body := func(s string) map[string]any { return map[string]any{"body": s} }
		events := []map[string]any{
			body(`{"name":"Ann","photo_id":"p1"}`),
			{"body": base64.StdEncoding.EncodeToString([]byte(`{"name":"Bo","photo_id":"p2"}`)), "isBase64Encoded": true},
			{"queryStringParameters": map[string]string{"name": "Cy", "photo_id": "p3"}},
			body(`{"name":""}`),
			body(`{"name":"unauthorized"}`),
			body(`{"name":"forbidden"}`),
			body(`{"name":"not_found"}`),
			body(`{"name":"conflict"}`),
			body(`{"name":"boom"}`),
		}
		want := []httpResponse{
			hello("Ann", "p1"),
			hello("Bo", "p2"),
			hello("Cy", "p3"),
			failure(400, "invalid_input", "name is empty"),
			failure(401, "unauthorized", "greeting unauthorized failed"),
			failure(403, "forbidden", "greeting forbidden failed"),
			failure(404, "not_found", "greeting not_found failed"),
			failure(409, "conflict", "greeting conflict failed"),
			failure(500, "internal", "internal error"),
		}
		got, logged := invoke(t, root, "Api.ts", events...)
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("responses mismatch (-want +got):\n%s", diff)
		}
		if !strings.Contains(logged, "boom") {
			t.Errorf("expected the internal error to be logged, got %q", logged)
		}

		got, _ = invoke(t, root, "Api.ts", body("not json"))
		if len(got) != 1 || got[0].StatusCode != 400 || !strings.HasPrefix(got[0].Body, `{"kind":"invalid_input","message":"the request body is not JSON: `) {
			t.Errorf("expected a body that is not JSON to fail with invalid_input, got %+v", got)
		}

		got, logged = invoke(t, root, "PingApi.ts", map[string]any{})
		if diff := cmp.Diff([]httpResponse{{StatusCode: 204, Headers: map[string]string{}}}, got); diff != "" || logged != "" {
			t.Errorf("expected Ping to respond 204 with no body (-want +got):\n%s\nlogged %q", diff, logged)
		}
	})

	t.Run("Keeps keys that are not identifiers", func(t *testing.T) {
		got, _ := invoke(t, root, "SignApi.ts", map[string]any{
			"body": `{"file_name":"a.jpg","extra":{"Content-Type":"image/jpeg","X-Amz-Meta":"m"}}`,
		})
		want := []httpResponse{{200, map[string]string{"content-type": "application/json"},
			`{"upload_url":"https://u","fields":{"Content-Type":"image/jpeg","X-Amz-Meta":"m","key":"a.jpg","X-Amz-Signature":"sig"}}`}}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("responses mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("Changing the kind replaces handler with main", func(t *testing.T) {
		cli := api
		cli.Entry = &ir.Entry{Kind: ir.EntryCLI, UseCase: "Greet", HasInput: true, HasOutput: true}
		for _, symbol := range []string{"Api", "createApi", "main", "handler"} {
			if _, _, err := ts_ast.RemoveSymbol(apiPath, symbol); err != nil {
				t.Fatal(err)
			}
		}
		if err := ts_ast.GenerateCompositionRoot(apiPath, cli); err != nil {
			t.Fatal(err)
		}
		after := readFile(t, apiPath)
		if strings.Contains(after, "function handler") || !strings.Contains(after, "export async function main(") {
			t.Errorf("expected main instead of handler:\n%s", after)
		}
	})
}

// gateTS is shaped like an adapter that verifies tokens, such as one of the aws_cognito_auth kind.
const gateTS = `export class Gate {
    async verify(token: string): Promise<Record<string, string> | undefined> {
        return token === "good" ? { sub: "user-1" } : undefined;
    }
}
`

func TestGenerateCompositionRootLambdaHTTPAuth(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":         `{"type": "module"}`,
		"tsconfig.json":        entryTSConfig(t),
		"app/drive.mjs":        driveTS,
		"application/Greet.ts": greetTS,
		"application/Ping.ts":  pingTS,
		"adapters/Gate.ts":     gateTS,
	})
	apiPath := filepath.Join(root, "app", "GuardedApi.ts")
	api := ir.CompositionRoot{
		Name:     "GuardedApi",
		UseCases: []ir.UseCaseWiring{{Name: "Greet"}},
		Entry:    &ir.Entry{Kind: ir.EntryLambdaHTTP, UseCase: "Greet", HasInput: true, HasOutput: true, Auth: "Gate"},
	}
	if err := ts_ast.GenerateCompositionRoot(apiPath, api); err != nil {
		t.Fatal(err)
	}
	ping := ir.CompositionRoot{
		Name:     "GuardedPing",
		UseCases: []ir.UseCaseWiring{{Name: "Ping"}},
		Entry:    &ir.Entry{Kind: ir.EntryLambdaHTTP, UseCase: "Ping", Auth: "Gate"},
	}
	if err := ts_ast.GenerateCompositionRoot(filepath.Join(root, "app", "GuardedPing.ts"), ping); err != nil {
		t.Fatal(err)
	}
	src := readFile(t, apiPath)

	t.Run("Generates handler", func(t *testing.T) {
		for _, want := range []string{
			`import { Gate } from "../adapters/Gate.ts";`,
			"headers?: Record<string, string | undefined>;",
			"await new Gate().verify(token)",
		} {
			if !strings.Contains(src, want) {
				t.Errorf("missing %q in:\n%s", want, src)
			}
		}
	})

	t.Run("Type checks", func(t *testing.T) {
		assertTypeChecks(t, root)
	})

	t.Run("Requires a valid bearer token", func(t *testing.T) {
		json200 := map[string]string{"content-type": "application/json"}
		unauthorized := httpResponse{401, json200, `{"kind":"unauthorized","message":"the request needs a valid bearer token"}`}
		request := func(authorization string) map[string]any {
			return map[string]any{"body": `{"name":"Ann","photo_id":"p1"}`, "headers": map[string]string{"authorization": authorization}}
		}
		got, _ := invoke(t, root, "GuardedApi.ts",
			map[string]any{"body": `{"name":"Ann","photo_id":"p1"}`},
			request("Bearer bad"),
			request("good"),
			request("Bearer good"),
			request("bearer  good"),
			map[string]any{"body": `{"name":""}`, "headers": map[string]string{"authorization": "Bearer good"}},
		)
		hello := httpResponse{200, json200, `{"message":"Hello, Ann","photo_id":"p1","at":"1970-01-01T00:00:00.000Z"}`}
		want := []httpResponse{unauthorized, unauthorized, unauthorized, hello, hello,
			{400, json200, `{"kind":"invalid_input","message":"name is empty"}`}}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("responses mismatch (-want +got):\n%s", diff)
		}

		got, _ = invoke(t, root, "GuardedPing.ts", map[string]any{}, map[string]any{"headers": map[string]string{"authorization": "Bearer good"}})
		if diff := cmp.Diff([]httpResponse{unauthorized, {StatusCode: 204, Headers: map[string]string{}}}, got); diff != "" {
			t.Errorf("responses mismatch (-want +got):\n%s", diff)
		}
	})
}

// driveS3TS calls the handler of app/<root>.ts with each event in its first argument (a JSON array)
// and prints, for each, "ok" or the message it threw, as a JSON array.
const driveS3TS = `const [file, events] = process.argv.slice(2);
const { handler } = await import(file);
const results = [];
for (const event of JSON.parse(events)) {
    try {
        await handler(event);
        results.push("ok");
    } catch (err) {
        results.push(err.message);
    }
}
console.log(JSON.stringify(results));
`

// ingestTS is shaped like a generated use case run for each uploaded object.
const ingestTS = `export class IngestInput {
    readonly bucket: string;
    readonly key: string;
    readonly size: number;

    constructor(init: { bucket: string; key: string; size: number }) {
        this.bucket = init.bucket;
        this.key = init.key;
        this.size = init.size;
    }
}

export class IngestError extends Error {
    readonly kind: string;

    constructor(kind: string, message: string) {
        super(message);
        this.kind = kind;
    }
}

export class Ingest {
    async execute(input: IngestInput): Promise<void> {
        if (input.key.startsWith("bad")) {
            throw new IngestError("invalid_input", "bad key");
        }
        if (input.key.startsWith("boom")) {
            throw new Error("boom");
        }
        console.log(JSON.stringify({ bucket: input.bucket, key: input.key, size: input.size }));
    }
}
`

func TestGenerateCompositionRootLambdaS3EventEntry(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	root := t.TempDir()
	writeTarget(t, root, map[string]string{
		"package.json":          `{"type": "module"}`,
		"tsconfig.json":         entryTSConfig(t),
		"app/drive.mjs":         driveS3TS,
		"application/Ingest.ts": ingestTS,
		"application/Ping.ts":   pingTS,
	})
	path := filepath.Join(root, "app", "Processor.ts")
	processor := ir.CompositionRoot{
		Name:     "Processor",
		UseCases: []ir.UseCaseWiring{{Name: "Ingest"}},
		Entry:    &ir.Entry{Kind: ir.EntryLambdaS3Event, UseCase: "Ingest", HasInput: true},
	}
	if err := ts_ast.GenerateCompositionRoot(path, processor); err != nil {
		t.Fatal(err)
	}
	pingPath := filepath.Join(root, "app", "Ticker.ts")
	ticker := ir.CompositionRoot{
		Name:     "Ticker",
		UseCases: []ir.UseCaseWiring{{Name: "Ping"}},
		Entry:    &ir.Entry{Kind: ir.EntryLambdaS3Event, UseCase: "Ping"},
	}
	if err := ts_ast.GenerateCompositionRoot(pingPath, ticker); err != nil {
		t.Fatal(err)
	}
	src := readFile(t, path)

	t.Run("Generates handler", func(t *testing.T) {
		for _, want := range []string{
			`import { Ingest, IngestInput, IngestError } from "../application/Ingest.ts";`,
			"export async function handler(event: {",
			`const key = decodeURIComponent(record.s3.object.key.replace(/\+/g, " "));`,
			"await app.ingest.execute(new IngestInput(init as ConstructorParameters<typeof IngestInput>[0]));",
		} {
			if !strings.Contains(src, want) {
				t.Errorf("missing %q in:\n%s", want, src)
			}
		}
		if strings.Contains(src, "import.meta.main") || strings.Contains(src, "statusCode") {
			t.Errorf("expected no cli or http entry in:\n%s", src)
		}
	})

	t.Run("Type checks", func(t *testing.T) {
		assertTypeChecks(t, root)
	})

	record := func(key string, size int) map[string]any {
		return map[string]any{
			"eventTime": "2026-12-04T12:00:00.000Z",
			"s3":        map[string]any{"bucket": map[string]any{"name": "photos"}, "object": map[string]any{"key": key, "size": size, "eTag": "e"}},
		}
	}
	event := func(records ...map[string]any) map[string]any { return map[string]any{"Records": records} }
	drive := func(t *testing.T, file string, events ...map[string]any) ([]string, string, string) {
		t.Helper()
		b, err := json.Marshal(events)
		if err != nil {
			t.Fatal(err)
		}
		out, errOut, code := runEntry(t, root, "drive.mjs", "", "./"+file, string(b))
		if code != 0 {
			t.Fatalf("driving %s: code %d, stderr %s", file, code, errOut)
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		var results []string
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &results); err != nil {
			t.Fatalf("decoding %q: %v", out, err)
		}
		return results, strings.Join(lines[:len(lines)-1], "\n"), errOut
	}

	t.Run("Runs the use case for each record", func(t *testing.T) {
		results, logged, errOut := drive(t, "Processor.ts", event(record("uploads/Horned+lark%231.jpg", 3), record("uploads/b.jpg", 5)), map[string]any{})
		if diff := cmp.Diff([]string{"ok", "ok"}, results); diff != "" {
			t.Errorf("results mismatch (-want +got):\n%s", diff)
		}
		want := `{"bucket":"photos","key":"uploads/Horned lark#1.jpg","size":3}` + "\n" + `{"bucket":"photos","key":"uploads/b.jpg","size":5}`
		if logged != want || errOut != "" {
			t.Errorf("expected the use case to run with\n%s\ngot\n%s\nstderr %q", want, logged, errOut)
		}
	})

	t.Run("Skips a record that fails with the use case's error", func(t *testing.T) {
		results, logged, errOut := drive(t, "Processor.ts", event(record("bad.jpg", 1), record("c.jpg", 1)))
		if diff := cmp.Diff([]string{"ok"}, results); diff != "" {
			t.Errorf("results mismatch (-want +got):\n%s", diff)
		}
		if !strings.Contains(logged, `"key":"c.jpg"`) || !strings.Contains(errOut, `{"key":"bad.jpg","kind":"invalid_input","message":"bad key"}`) {
			t.Errorf("expected c.jpg to run and bad.jpg to be logged, got\n%s\nstderr %s", logged, errOut)
		}
	})

	t.Run("Throws after the last record when another error happened", func(t *testing.T) {
		results, logged, errOut := drive(t, "Processor.ts", event(record("boom.jpg", 1), record("d.jpg", 1)))
		if diff := cmp.Diff([]string{"1 of 2 records failed"}, results); diff != "" {
			t.Errorf("results mismatch (-want +got):\n%s", diff)
		}
		if !strings.Contains(logged, `"key":"d.jpg"`) || !strings.Contains(errOut, `{"key":"boom.jpg","kind":"internal","message":"boom"}`) {
			t.Errorf("expected d.jpg to run and boom.jpg to be logged, got\n%s\nstderr %s", logged, errOut)
		}
	})

	t.Run("Runs a use case without input", func(t *testing.T) {
		if results, _, errOut := drive(t, "Ticker.ts", event(record("a.jpg", 1))); len(results) != 1 || results[0] != "ok" {
			t.Errorf("expected ok, got %v, stderr %s", results, errOut)
		}
	})
}
