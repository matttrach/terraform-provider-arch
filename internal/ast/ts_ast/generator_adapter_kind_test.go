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
			`static readonly environment: readonly string[] = ["WEATHER_API_BASE_URL"];`,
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

	t.Run("The spec catches fetch called as a method", func(t *testing.T) {
		broken := strings.Replace(src, unboundFetch, "this.#fetch = fetchFn;", 1)
		if broken == src {
			t.Fatalf("%q was not found", unboundFetch)
		}
		writeTarget(t, root, map[string]string{"adapters/WeatherAPI.ts": broken})
		defer writeTarget(t, root, map[string]string{"adapters/WeatherAPI.ts": src})
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
			"--test-reporter=tap", "--test", "adapters/WeatherAPI.spec.ts")
		cmd.Dir = root
		if out, _ := cmd.CombinedOutput(); strings.Contains(string(out), "# fail 0") {
			t.Errorf("expected a failing test, got:\n%s", out)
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

// unboundFetch is how the adapters of kinds that run in browsers store fetch, so they don't call
// it as a method, which a browser's fetch refuses with "Illegal invocation".
const unboundFetch = "this.#fetch = (...args: Parameters<typeof fetch>) => fetchFn(...args);"

func TestEveryKindHasARenderer(t *testing.T) {
	for _, name := range kinds.Names() {
		adapter := ir.Adapter{Name: "Thing", Port: "ThingPort", Domain: "things", Type: "x", Kind: name}
		file := writeTS(t, "")
		if err := ts_ast.GenerateAdapter(file, adapter); err != nil {
			t.Errorf("kind %s: %v", name, err)
		}
		// A kind runs in browsers when its adapter imports no node: module and declares the
		// environment variables it reads, which a browser entry passes to its constructor.
		kind, _ := kinds.Get(name)
		src := readFile(t, file)
		if browser := !strings.Contains(src, `"node:`) && strings.Contains(src, "static readonly environment: readonly string[]"); browser != kind.Browser {
			t.Errorf("kind %s: Browser is %t, but its adapter runs in browsers: %t\n%s", name, kind.Browser, browser, src)
		}
		// A browser's fetch throws "Illegal invocation" when called as a method of the adapter.
		if kind.Browser && (!strings.Contains(src, unboundFetch) || strings.Contains(src, "this.#fetch = fetchFn;")) {
			t.Errorf("kind %s: runs in browsers, so it must store fetch as %q:\n%s", name, unboundFetch, src)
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

func TestGenerateAdapterS3Presign(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	port := ir.Port{Name: "UploadSigner", Domain: "uploads", Methods: []ir.Method{
		method(t, "PostUrl", "string", false),
		method(t, "PresignPost", "map(string)", false, [2]string{"file_name", "string"}, [2]string{"content_type", "string"}),
	}}
	adapter := ir.Adapter{Name: "OriginalsUpload", Port: port.Name, Domain: port.Domain, Type: "s3", Kind: kinds.AWSS3Presign,
		Config: map[string]string{"content_types": "image/png, image/jpeg", "max_bytes": "1048576", "key_prefix": "originals/"}}
	root := kindTarget(t, port, adapter)
	src := readFile(t, filepath.Join(root, "adapters", "OriginalsUpload.ts"))

	t.Run("Generates a working adapter", func(t *testing.T) {
		for _, want := range []string{
			`import { createHmac } from "node:crypto";`,
			"export class OriginalsUpload extends UnimplementedUploadSigner {",
			"override async postUrl(): Promise<string> {",
			"override async presignPost(fileName: string, contentType: string): Promise<Record<string, string>> {",
			`this.#require("ORIGINALS_UPLOAD_BUCKET")`,
			`if (!["image/png","image/jpeg"].includes(contentType)) {`,
			`[["content-length-range", 1, 1048576]]`,
			`fields["key"] = "originals/" + `,
			"now.getTime() + 900 * 1000",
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
			"--test-reporter=tap", "--test", "adapters/OriginalsUpload.spec.ts")
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "# pass 12") || !strings.Contains(string(out), "# fail 0") {
			t.Errorf("expected 12 passing tests, got err=%v:\n%s\n%s", err, out, readFile(t, filepath.Join(root, "adapters", "OriginalsUpload.spec.ts")))
		}
	})

	t.Run("The spec's known answer catches a wrong signature", func(t *testing.T) {
		path := filepath.Join(root, "adapters", "OriginalsUpload.ts")
		broken := strings.Replace(src, `"aws4_request"]`, `"aws4_request_"]`, 1)
		if broken == src {
			t.Fatal("the signing key derivation was not found")
		}
		writeTarget(t, root, map[string]string{"adapters/OriginalsUpload.ts": broken})
		defer writeTarget(t, root, map[string]string{"adapters/OriginalsUpload.ts": src})
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
			"--test-reporter=tap", "--test", "adapters/OriginalsUpload.spec.ts")
		cmd.Dir = root
		out, _ := cmd.CombinedOutput()
		if !strings.Contains(string(out), "# fail 1") {
			t.Errorf("expected the signature test to fail, got:\n%s\n%s", out, path)
		}
	})

	for name, mutation := range withCredentialsMutations(nil) {
		t.Run(name, func(t *testing.T) {
			broken := strings.Replace(src, mutation[0], mutation[1], 1)
			if broken == src {
				t.Fatalf("%q was not found", mutation[0])
			}
			writeTarget(t, root, map[string]string{"adapters/OriginalsUpload.ts": broken})
			defer writeTarget(t, root, map[string]string{"adapters/OriginalsUpload.ts": src})
			cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
				"--test-reporter=tap", "--test", "adapters/OriginalsUpload.spec.ts")
			cmd.Dir = root
			if out, _ := cmd.CombinedOutput(); strings.Contains(string(out), "# fail 0") {
				t.Errorf("expected a failing test, got:\n%s", out)
			}
		})
	}

	t.Run("Rejects an invalid config", func(t *testing.T) {
		bad := adapter
		bad.Config = map[string]string{"key_prefix": `x"); evil("`}
		if err := ts_ast.GenerateAdapter(writeTS(t, ""), bad); err == nil || !strings.Contains(err.Error(), "key_prefix") {
			t.Errorf("expected a key_prefix error, got %v", err)
		}
	})

	t.Run("A port that declares a method differently fails the type check", func(t *testing.T) {
		wrong := port
		wrong.Methods = []ir.Method{port.Methods[0], method(t, "PresignPost", "string", false, [2]string{"file_name", "string"}, [2]string{"content_type", "string"})}
		if diagnostics := typeCheckDiagnostics(t, kindTarget(t, wrong, adapter)); !strings.Contains(diagnostics, "TS2416") {
			t.Errorf("expected TS2416, got:\n%s", diagnostics)
		}
	})
}

func TestGenerateAdapterCognitoAuth(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	port := ir.Port{Name: "TokenVerifier", Domain: "uploads", Methods: []ir.Method{
		method(t, "Verify", "map(string)", true, [2]string{"token", "string"}),
	}}
	adapter := ir.Adapter{Name: "UploaderAuth", Port: port.Name, Domain: port.Domain, Type: "cognito", Kind: kinds.AWSCognitoAuth}
	root := kindTarget(t, port, adapter)
	src := readFile(t, filepath.Join(root, "adapters", "UploaderAuth.ts"))
	spec := func(t *testing.T) string {
		t.Helper()
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
			"--test-reporter=tap", "--test", "adapters/UploaderAuth.spec.ts")
		cmd.Dir = root
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	t.Run("Generates a working adapter", func(t *testing.T) {
		for _, want := range []string{
			`import { createPublicKey, verify } from "node:crypto";`,
			"export class UploaderAuth extends UnimplementedTokenVerifier {",
			"override async verify(token: string): Promise<Record<string, string> | undefined> {",
			`this.#require("UPLOADER_AUTH_USER_POOL_ID")`,
			`this.#require("UPLOADER_AUTH_CLIENT_ID")`,
			`claims["token_use"] !== "id"`,
			`claims["aud"]`,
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
		if out := spec(t); !strings.Contains(out, "# pass 11") || !strings.Contains(out, "# fail 0") {
			t.Errorf("expected 11 passing tests, got:\n%s\n%s", out, readFile(t, filepath.Join(root, "adapters", "UploaderAuth.spec.ts")))
		}
	})

	for name, mutation := range map[string][2]string{
		"The spec catches a missing signature check": {"if (!verify(", "if (false && !verify("},
		"The spec catches a missing expiry check":    {"claims[\"exp\"] * 1000 <= this.#now()", "false"},
		"The spec catches a missing issuer check":    {"claims[\"iss\"] !== issuer", "false"},
	} {
		t.Run(name, func(t *testing.T) {
			broken := strings.Replace(src, mutation[0], mutation[1], 1)
			if broken == src {
				t.Fatalf("%q was not found", mutation[0])
			}
			writeTarget(t, root, map[string]string{"adapters/UploaderAuth.ts": broken})
			defer writeTarget(t, root, map[string]string{"adapters/UploaderAuth.ts": src})
			if out := spec(t); strings.Contains(out, "# fail 0") {
				t.Errorf("expected a failing test, got:\n%s", out)
			}
		})
	}

	t.Run("Access tokens check the client_id claim", func(t *testing.T) {
		access := adapter
		access.Config = map[string]string{"token_use": "access"}
		accessRoot := kindTarget(t, port, access)
		got := readFile(t, filepath.Join(accessRoot, "adapters", "UploaderAuth.ts"))
		if !strings.Contains(got, `claims["token_use"] !== "access"`) || !strings.Contains(got, `claims["client_id"]`) {
			t.Errorf("expected an access token check in:\n%s", got)
		}
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
			"--test-reporter=tap", "--test", "adapters/UploaderAuth.spec.ts")
		cmd.Dir = accessRoot
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "# fail 0") {
			t.Errorf("expected the spec to pass, got err=%v:\n%s", err, out)
		}
	})

	t.Run("Rejects an invalid config", func(t *testing.T) {
		bad := adapter
		bad.Config = map[string]string{"token_use": `id"); evil("`}
		if err := ts_ast.GenerateAdapter(writeTS(t, ""), bad); err == nil || !strings.Contains(err.Error(), "token_use") {
			t.Errorf("expected a token_use error, got %v", err)
		}
	})
}

func TestGenerateAdapterCognitoSRP(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	port := ir.Port{Name: "SignIn", Domain: "uploads", Methods: []ir.Method{
		method(t, "SignIn", "string", true, [2]string{"username", "string"}, [2]string{"password", "string"}),
	}}
	adapter := ir.Adapter{Name: "UploaderSrp", Port: port.Name, Domain: port.Domain, Type: "cognito", Kind: kinds.AWSCognitoSRP}
	root := kindTarget(t, port, adapter)
	src := readFile(t, filepath.Join(root, "adapters", "UploaderSrp.ts"))
	spec := func(t *testing.T, dir string) string {
		t.Helper()
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
			"--test-reporter=tap", "--test", "adapters/UploaderSrp.spec.ts")
		cmd.Dir = dir
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	t.Run("Generates a working adapter", func(t *testing.T) {
		for _, want := range []string{
			"export class UploaderSrp extends UnimplementedSignIn {",
			`static readonly environment: readonly string[] = ["UPLOADER_SRP_USER_POOL_ID", "UPLOADER_SRP_CLIENT_ID"];`,
			"override async signIn(username: string, password: string): Promise<string | undefined> {",
			`this.#require("UPLOADER_SRP_USER_POOL_ID")`,
			`this.#require("UPLOADER_SRP_CLIENT_ID")`,
			`AuthFlow: "USER_SRP_AUTH"`,
			`"AWSCognitoIdentityProviderService." + action`,
			`result["IdToken"]`,
		} {
			if !strings.Contains(src, want) {
				t.Errorf("missing %q in:\n%s", want, src)
			}
		}
		if strings.Contains(src, `"node:`) || strings.Contains(src, "Buffer.") {
			t.Errorf("expected an adapter that runs in browsers:\n%s", src)
		}
	})

	t.Run("Type checks", func(t *testing.T) {
		if diagnostics := typeCheckDiagnostics(t, root); diagnostics != "" {
			t.Errorf("expected no diagnostics, got:\n%s\n%s", diagnostics, src)
		}
	})

	t.Run("The generated spec passes", func(t *testing.T) {
		if out := spec(t, root); !strings.Contains(out, "# pass 9") || !strings.Contains(out, "# fail 0") {
			t.Errorf("expected 9 passing tests, got:\n%s\n%s", out, readFile(t, filepath.Join(root, "adapters", "UploaderSrp.spec.ts")))
		}
	})

	// Each mutation is a mistake an SRP implementation makes; the known answers catch it.
	for name, mutation := range map[string][2]string{
		"The spec catches a missing leading zero":   {`/^[89a-f]/.test(hex) ? "00" + hex : hex`, "hex"},
		"The spec catches a zero-padded day":        {`" " + date.getUTCDate() + " "`, `" " + String(date.getUTCDate()).padStart(2, "0") + " "`},
		"The spec catches a wrong HKDF info":        {`"Caldera Derived Key"`, `"Caldera Derived Keys"`},
		"The spec catches an unpadded salt":         {`$NAME.#pad(BigInt("0x" + salt))`, `salt`},
		"The spec catches a missing pool name":      {`poolName + userId + ":" + password`, `userId + ":" + password`},
		"The spec catches a wrong multiplier":       {`const k = `, `const k = 1n + `},
		"The spec catches a missing wrong password": {`type === "NotAuthorizedException"`, `type === "NotAuthorized"`},
		"The spec catches fetch called as a method": {unboundFetch, "this.#fetch = fetchFn;"},
	} {
		t.Run(name, func(t *testing.T) {
			from := strings.ReplaceAll(mutation[0], "$NAME", adapter.Name)
			broken := strings.Replace(src, from, mutation[1], 1)
			if broken == src {
				t.Fatalf("%q was not found", from)
			}
			writeTarget(t, root, map[string]string{"adapters/UploaderSrp.ts": broken})
			defer writeTarget(t, root, map[string]string{"adapters/UploaderSrp.ts": src})
			if out := spec(t, root); strings.Contains(out, "# fail 0") {
				t.Errorf("expected a failing test, got:\n%s", out)
			}
		})
	}

	t.Run("Access tokens resolve to the access token", func(t *testing.T) {
		access := adapter
		access.Config = map[string]string{"token_use": "access"}
		accessRoot := kindTarget(t, port, access)
		got := readFile(t, filepath.Join(accessRoot, "adapters", "UploaderSrp.ts"))
		if !strings.Contains(got, `result["AccessToken"]`) {
			t.Errorf("expected the access token in:\n%s", got)
		}
		if out := spec(t, accessRoot); !strings.Contains(out, "# pass 9") || !strings.Contains(out, "# fail 0") {
			t.Errorf("expected the spec to pass, got:\n%s", out)
		}
	})

	t.Run("Rejects an invalid config", func(t *testing.T) {
		bad := adapter
		bad.Config = map[string]string{"token_use": "refresh"}
		if err := ts_ast.GenerateAdapter(writeTS(t, ""), bad); err == nil || !strings.Contains(err.Error(), "token_use") {
			t.Errorf("expected a token_use error, got %v", err)
		}
	})

	t.Run("A port that declares a method differently fails the type check", func(t *testing.T) {
		wrong := port
		wrong.Methods = []ir.Method{method(t, "SignIn", "string", false, [2]string{"username", "string"}, [2]string{"password", "string"})}
		if diagnostics := typeCheckDiagnostics(t, kindTarget(t, wrong, adapter)); !strings.Contains(diagnostics, "TS2416") {
			t.Errorf("expected TS2416, got:\n%s", diagnostics)
		}
	})
}

func TestGenerateAdapterS3PresignedUpload(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	port := ir.Port{Name: "PhotoSender", Domain: "uploads", Methods: []ir.Method{
		method(t, "Send", "string", true, [2]string{"token", "string"}, [2]string{"file_name", "string"},
			[2]string{"content_type", "string"}, [2]string{"file_url", "string"}),
	}}
	adapter := ir.Adapter{Name: "OriginalsSender", Port: port.Name, Domain: port.Domain, Type: "s3", Kind: kinds.AWSS3PresignedUpload}
	root := kindTarget(t, port, adapter)
	src := readFile(t, filepath.Join(root, "adapters", "OriginalsSender.ts"))
	spec := func(t *testing.T, dir string) string {
		t.Helper()
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
			"--test-reporter=tap", "--test", "adapters/OriginalsSender.spec.ts")
		cmd.Dir = dir
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	t.Run("Generates a working adapter", func(t *testing.T) {
		for _, want := range []string{
			"export class OriginalsSender extends UnimplementedPhotoSender {",
			`static readonly environment: readonly string[] = ["ORIGINALS_SENDER_SIGNER_URL"];`,
			"override async send(token: string, fileName: string, contentType: string, fileUrl: string): Promise<string | undefined> {",
			"AbortSignal.timeout(120000)",
			`form.append("file", file, fileName);`,
		} {
			if !strings.Contains(src, want) {
				t.Errorf("missing %q in:\n%s", want, src)
			}
		}
		if strings.Contains(src, `"node:`) || strings.Contains(src, "Buffer.") || strings.Contains(src, "process.env[") {
			t.Errorf("expected an adapter that runs in browsers:\n%s", src)
		}
	})

	t.Run("Type checks", func(t *testing.T) {
		if diagnostics := typeCheckDiagnostics(t, root); diagnostics != "" {
			t.Errorf("expected no diagnostics, got:\n%s\n%s", diagnostics, src)
		}
	})

	t.Run("The generated spec passes", func(t *testing.T) {
		if out := spec(t, root); !strings.Contains(out, "# pass 10") || !strings.Contains(out, "# fail 0") {
			t.Errorf("expected 10 passing tests, got:\n%s\n%s", out, readFile(t, filepath.Join(root, "adapters", "OriginalsSender.spec.ts")))
		}
	})

	// Each mutation is a mistake an upload makes; the spec catches it.
	for name, mutation := range map[string][2]string{
		"The spec catches the file before the fields": {
			"        for (const [name, value] of Object.entries(fields)) {\n            form.append(name, value);\n        }\n        form.append(\"file\", file, fileName);",
			"        form.append(\"file\", file, fileName);\n        for (const [name, value] of Object.entries(fields)) {\n            form.append(name, value);\n        }",
		},
		"The spec catches a rejected 401":           {"if (response.status === 401) {\n            return undefined;", "if (response.status === 401) {\n            throw new Error(\"401\");"},
		"The spec catches a missing bearer token":   {`authorization: "Bearer " + token`, `authorization: token`},
		"The spec catches an ignored S3 error":      {"if (response.status === 204 || response.status === 201) {", "if (response.status !== 0) {"},
		"The spec catches an unmapped timeout":      {`error.name === "TimeoutError") {` + "\n                throw new Error", `error.name === "Timeout") {` + "\n                throw new Error"},
		"The spec catches a missing signal":         {"{ method: \"POST\", body: form, signal }", "{ method: \"POST\", body: form }"},
		"The spec catches the wrong key":            {`return signed.fields["key"];`, `return fileName;`},
		"The spec catches fetch called as a method": {unboundFetch, "this.#fetch = fetchFn;"},
	} {
		t.Run(name, func(t *testing.T) {
			broken := strings.Replace(src, mutation[0], mutation[1], 1)
			if broken == src {
				t.Fatalf("%q was not found", mutation[0])
			}
			writeTarget(t, root, map[string]string{"adapters/OriginalsSender.ts": broken})
			defer writeTarget(t, root, map[string]string{"adapters/OriginalsSender.ts": src})
			if out := spec(t, root); strings.Contains(out, "# fail 0") {
				t.Errorf("expected a failing test, got:\n%s", out)
			}
		})
	}

	t.Run("Uses the configured timeout", func(t *testing.T) {
		quick := adapter
		quick.Config = map[string]string{"timeout_ms": "5000"}
		quickRoot := kindTarget(t, port, quick)
		got := readFile(t, filepath.Join(quickRoot, "adapters", "OriginalsSender.ts"))
		if !strings.Contains(got, "AbortSignal.timeout(5000)") || !strings.Contains(got, "timed out after 5000 ms") {
			t.Errorf("expected a 5000 ms timeout in:\n%s", got)
		}
		if out := spec(t, quickRoot); !strings.Contains(out, "# pass 10") || !strings.Contains(out, "# fail 0") {
			t.Errorf("expected the spec to pass, got:\n%s", out)
		}
	})

	t.Run("Rejects an invalid config", func(t *testing.T) {
		bad := adapter
		bad.Config = map[string]string{"timeout_ms": "0"}
		if err := ts_ast.GenerateAdapter(writeTS(t, ""), bad); err == nil || !strings.Contains(err.Error(), "timeout_ms") {
			t.Errorf("expected a timeout_ms error, got %v", err)
		}
	})

	t.Run("A port that declares a method differently fails the type check", func(t *testing.T) {
		wrong := port
		wrong.Methods = []ir.Method{method(t, "Send", "string", false, [2]string{"token", "string"}, [2]string{"file_name", "string"},
			[2]string{"content_type", "string"}, [2]string{"file_url", "string"})}
		if diagnostics := typeCheckDiagnostics(t, kindTarget(t, wrong, adapter)); !strings.Contains(diagnostics, "TS2416") {
			t.Errorf("expected TS2416, got:\n%s", diagnostics)
		}
	})
}

func TestGenerateAdapterDynamoDBRepository(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	port := ir.Port{Name: "PhotoTable", Domain: "catalog", Methods: []ir.Method{
		method(t, "Put", "", false, [2]string{"item", "map(string)"}),
		method(t, "Get", "map(string)", true, [2]string{"id", "string"}),
		method(t, "List", "list(map(string))", false),
	}}
	adapter := ir.Adapter{Name: "Photos", Port: port.Name, Domain: port.Domain, Type: "dynamodb", Kind: kinds.AWSDynamoDBRepository,
		Config: map[string]string{"key": "photo_id"}}
	root := kindTarget(t, port, adapter)
	src := readFile(t, filepath.Join(root, "adapters", "Photos.ts"))
	spec := func(t *testing.T) string {
		t.Helper()
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
			"--test-reporter=tap", "--test", "adapters/Photos.spec.ts")
		cmd.Dir = root
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	t.Run("Generates a working adapter", func(t *testing.T) {
		for _, want := range []string{
			`import { createHash, createHmac } from "node:crypto";`,
			"export class Photos extends UnimplementedPhotoTable {",
			"override async put(item: Record<string, string>): Promise<void> {",
			"override async get(id: string): Promise<Record<string, string> | undefined> {",
			"override async list(): Promise<Record<string, string>[]> {",
			`this.#require("PHOTOS_TABLE")`,
			`const id = item["photo_id"];`,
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
		if out := spec(t); !strings.Contains(out, "# pass 13") || !strings.Contains(out, "# fail 0") {
			t.Errorf("expected 13 passing tests, got:\n%s\n%s", out, readFile(t, filepath.Join(root, "adapters", "Photos.spec.ts")))
		}
	})

	for name, mutation := range withCredentialsMutations(map[string][2]string{
		"The spec catches a wrong signing key":           {`"dynamodb", "aws4_request"]`, `"dynamodb", "aws4_request_"]`},
		"The spec catches unsigned headers":              {`const signedHeaders = names.join(";");`, `const signedHeaders = "host";`},
		"The spec catches a scan that stops early":       {"} while (start !== undefined);", "} while (false);"},
		"The spec catches an eventually consistent scan": {"{ TableName: table, ConsistentRead: true }", "{ TableName: table }"},
	}) {
		t.Run(name, func(t *testing.T) {
			broken := strings.Replace(src, mutation[0], mutation[1], 1)
			if broken == src {
				t.Fatalf("%q was not found", mutation[0])
			}
			writeTarget(t, root, map[string]string{"adapters/Photos.ts": broken})
			defer writeTarget(t, root, map[string]string{"adapters/Photos.ts": src})
			if out := spec(t); strings.Contains(out, "# fail 0") {
				t.Errorf("expected a failing test, got:\n%s", out)
			}
		})
	}

	t.Run("Rejects an invalid config", func(t *testing.T) {
		bad := adapter
		bad.Config = map[string]string{"key": `id"]; evil(); ["`}
		if err := ts_ast.GenerateAdapter(writeTS(t, ""), bad); err == nil || !strings.Contains(err.Error(), "key") {
			t.Errorf("expected a key error, got %v", err)
		}
	})

	t.Run("A port that declares a method differently fails the type check", func(t *testing.T) {
		wrong := port
		wrong.Methods = []ir.Method{port.Methods[0], port.Methods[1], method(t, "List", "list(string)", false)}
		if diagnostics := typeCheckDiagnostics(t, kindTarget(t, wrong, adapter)); !strings.Contains(diagnostics, "TS2416") {
			t.Errorf("expected TS2416, got:\n%s", diagnostics)
		}
	})
}

func TestGenerateAdapterS3ImageMetadata(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	port := ir.Port{Name: "ImageMetadata", Domain: "catalog", Methods: []ir.Method{
		method(t, "Describe", "map(string)", false, [2]string{"bucket", "string"}, [2]string{"key", "string"}),
	}}
	adapter := ir.Adapter{Name: "PhotoMetadata", Port: port.Name, Domain: port.Domain, Type: "s3", Kind: kinds.AWSS3ImageMetadata,
		Config: map[string]string{"fallback_slug": "bird"}}
	root := kindTarget(t, port, adapter)
	src := readFile(t, filepath.Join(root, "adapters", "PhotoMetadata.ts"))
	spec := func(t *testing.T) string {
		t.Helper()
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
			"--test-reporter=tap", "--test", "adapters/PhotoMetadata.spec.ts")
		cmd.Dir = root
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	t.Run("Generates a working adapter", func(t *testing.T) {
		for _, want := range []string{
			`import { createHash, createHmac } from "node:crypto";`,
			"export class PhotoMetadata extends UnimplementedImageMetadata {",
			"override async describe(bucket: string, key: string): Promise<Record<string, string>> {",
			`species_slug: slug === "" ? "bird" : slug,`,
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
		if out := spec(t); !strings.Contains(out, "# pass 15") || !strings.Contains(out, "# fail 0") {
			t.Errorf("expected 15 passing tests, got:\n%s\n%s", out, readFile(t, filepath.Join(root, "adapters", "PhotoMetadata.spec.ts")))
		}
	})

	for name, mutation := range withCredentialsMutations(map[string][2]string{
		"The spec catches a wrong signing key":       {`"s3", "aws4_request"]`, `"s3", "aws4_request_"]`},
		"The spec catches XMP read before IPTC":      {`PhotoMetadata.#clean(iptc.get(5)?.[0]) ?? PhotoMetadata.#xmpText(xmp, "dc:title")`, `PhotoMetadata.#xmpText(xmp, "dc:title") ?? PhotoMetadata.#clean(iptc.get(5)?.[0])`},
		"The spec catches duplicate keywords":        {`[...new Set([species, ...found.keywords])]`, `[species, ...found.keywords]`},
		"The spec catches a missing slug fallback":   {`slug === "" ? "bird" : slug`, `slug`},
		"The spec catches an unencoded key":          {`encodeURIComponent(part).replace(`, `part.replace(`},
		"The spec catches a title kept with its ext": {`dot > 0 ? file.slice(0, dot) : file`, `file`},
	}) {
		t.Run(name, func(t *testing.T) {
			broken := strings.Replace(src, mutation[0], mutation[1], 1)
			if broken == src {
				t.Fatalf("%q was not found", mutation[0])
			}
			writeTarget(t, root, map[string]string{"adapters/PhotoMetadata.ts": broken})
			defer writeTarget(t, root, map[string]string{"adapters/PhotoMetadata.ts": src})
			if out := spec(t); strings.Contains(out, "# fail 0") {
				t.Errorf("expected a failing test, got:\n%s", out)
			}
		})
	}

	t.Run("Rejects an invalid config", func(t *testing.T) {
		bad := adapter
		bad.Config = map[string]string{"fallback_slug": `bird"; evil(); "`}
		if err := ts_ast.GenerateAdapter(writeTS(t, ""), bad); err == nil || !strings.Contains(err.Error(), "fallback_slug") {
			t.Errorf("expected a fallback_slug error, got %v", err)
		}
	})

	t.Run("A port that declares a method differently fails the type check", func(t *testing.T) {
		wrong := port
		wrong.Methods = []ir.Method{method(t, "Describe", "string", false, [2]string{"bucket", "string"}, [2]string{"key", "string"})}
		if diagnostics := typeCheckDiagnostics(t, kindTarget(t, wrong, adapter)); !strings.Contains(diagnostics, "TS2416") {
			t.Errorf("expected TS2416, got:\n%s", diagnostics)
		}
	})
}

func TestGenerateAdapterS3ImageTransform(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	port := ir.Port{Name: "ImageResizer", Domain: "catalog", Methods: []ir.Method{
		method(t, "Transform", "map(string)", false, [2]string{"bucket", "string"}, [2]string{"key", "string"}, [2]string{"photo", "map(string)"}),
	}}
	adapter := ir.Adapter{Name: "PhotoImages", Port: port.Name, Domain: port.Domain, Type: "s3", Kind: kinds.AWSS3ImageTransform,
		Config: map[string]string{"variants": "thumb:400,full:2400", "quality": "75", "key_prefix": "img/"}}
	root := kindTarget(t, port, adapter)
	src := readFile(t, filepath.Join(root, "adapters", "PhotoImages.ts"))
	spec := func(t *testing.T) string {
		t.Helper()
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
			"--test-reporter=tap", "--test", "adapters/PhotoImages.spec.ts")
		cmd.Dir = root
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	t.Run("Generates a working adapter", func(t *testing.T) {
		for _, want := range []string{
			`import { createHash, createHmac } from "node:crypto";`,
			"export class PhotoImages extends UnimplementedImageResizer {",
			"override async transform(bucket: string, key: string, photo: Record<string, string>): Promise<Record<string, string>> {",
			`this.#require("PHOTO_IMAGES_BUCKET")`,
			`const variants: [string, number][] = [["thumb",400],["full",2400]];`,
			"await this.#resize(original, width, 75)",
			`const variantKey = "img/" + slug + "/" + photoId + "-" + variant + ".webp";`,
			`: "bird";`,
			`const name = "sharp";`,
		} {
			if !strings.Contains(src, want) {
				t.Errorf("missing %q in:\n%s", want, src)
			}
		}
		if strings.Contains(src, `import("sharp")`) || strings.Contains(src, `from "sharp"`) {
			t.Errorf("sharp must be imported by a variable, so bundlers leave it out:\n%s", src)
		}
	})

	t.Run("Type checks", func(t *testing.T) {
		if diagnostics := typeCheckDiagnostics(t, root); diagnostics != "" {
			t.Errorf("expected no diagnostics, got:\n%s\n%s", diagnostics, src)
		}
	})

	t.Run("The generated spec passes", func(t *testing.T) {
		if out := spec(t); !strings.Contains(out, "# pass 16") || !strings.Contains(out, "# fail 0") {
			t.Errorf("expected 16 passing tests, got:\n%s\n%s", out, readFile(t, filepath.Join(root, "adapters", "PhotoImages.spec.ts")))
		}
	})

	for name, mutation := range withCredentialsMutations(map[string][2]string{
		"The spec catches a wrong signing key":        {`"s3", "aws4_request"]`, `"s3", "aws4_request_"]`},
		"The spec catches an unsigned payload":        {`createHash("sha256").update(payload)`, `createHash("sha256").update("")`},
		"The spec catches an unchecked slug":          {`/^[a-z0-9]+(-[a-z0-9]+)*$/.test(givenSlug)`, `true`},
		"The spec catches an unchecked photo ID":      {`/^[A-Za-z0-9_-]{1,64}$/.test(givenId)`, `givenId !== ""`},
		"The spec catches a missing cache header":     {`headers["cache-control"] = "public, max-age=31536000, immutable";`, ``},
		"The spec catches a missing variant height":   {`result[variant + "_height"] = String(image.height);`, ``},
		"The spec catches an enlarging resize":        {"await this.#resize(original, width, 75)", "await this.#resize(original, width * 2, 75)"},
		"The spec catches the original's bucket used": {`await this.#send("PUT", destination, variantKey, image.data);`, `await this.#send("PUT", bucket, variantKey, image.data);`},
	}) {
		t.Run(name, func(t *testing.T) {
			broken := strings.Replace(src, mutation[0], mutation[1], 1)
			if broken == src {
				t.Fatalf("%q was not found", mutation[0])
			}
			writeTarget(t, root, map[string]string{"adapters/PhotoImages.ts": broken})
			defer writeTarget(t, root, map[string]string{"adapters/PhotoImages.ts": src})
			if out := spec(t); strings.Contains(out, "# fail 0") {
				t.Errorf("expected a failing test, got:\n%s", out)
			}
		})
	}

	t.Run("The defaults make three variants", func(t *testing.T) {
		bare := adapter
		bare.Config = nil
		path := writeTS(t, "")
		if err := ts_ast.GenerateAdapter(path, bare); err != nil {
			t.Fatal(err)
		}
		got := readFile(t, path)
		for _, want := range []string{`[["thumb",400],["medium",1200],["full",2400]]`, "width, 80)", `"images/" + slug`} {
			if !strings.Contains(got, want) {
				t.Errorf("missing %q in:\n%s", want, got)
			}
		}
	})

	t.Run("Rejects an invalid config", func(t *testing.T) {
		bad := adapter
		bad.Config = map[string]string{"variants": `thumb:400]; evil(); [["x",1`}
		if err := ts_ast.GenerateAdapter(writeTS(t, ""), bad); err == nil || !strings.Contains(err.Error(), "variants") {
			t.Errorf("expected a variants error, got %v", err)
		}
	})

	t.Run("A port that declares a method differently fails the type check", func(t *testing.T) {
		wrong := port
		wrong.Methods = []ir.Method{method(t, "Transform", "map(string)", false, [2]string{"bucket", "string"}, [2]string{"key", "string"})}
		if diagnostics := typeCheckDiagnostics(t, kindTarget(t, wrong, adapter)); diagnostics == "" {
			t.Errorf("expected a type error for a Transform without photo")
		}
	})
}

func TestGenerateAdapterCodeBuildTrigger(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	port := ir.Port{Name: "SiteBuilder", Domain: "catalog", Methods: []ir.Method{
		method(t, "Start", "map(string)", false),
	}}
	adapter := ir.Adapter{Name: "SiteBuild", Port: port.Name, Domain: port.Domain, Type: "codebuild", Kind: kinds.AWSCodeBuildTrigger,
		Config: map[string]string{"check_builds": "3"}}
	root := kindTarget(t, port, adapter)
	src := readFile(t, filepath.Join(root, "adapters", "SiteBuild.ts"))
	spec := func(t *testing.T) string {
		t.Helper()
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
			"--test-reporter=tap", "--test", "adapters/SiteBuild.spec.ts")
		cmd.Dir = root
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	t.Run("Generates a working adapter", func(t *testing.T) {
		for _, want := range []string{
			`import { createHash, createHmac } from "node:crypto";`,
			"export class SiteBuild extends UnimplementedSiteBuilder {",
			"override async start(): Promise<Record<string, string>> {",
			`this.#require("SITE_BUILD_PROJECT")`,
			`"CodeBuild_20161006." + operation`,
			"ids.slice(0, 3)",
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
		if out := spec(t); !strings.Contains(out, "# pass 15") || !strings.Contains(out, "# fail 0") {
			t.Errorf("expected 15 passing tests, got:\n%s\n%s", out, readFile(t, filepath.Join(root, "adapters", "SiteBuild.spec.ts")))
		}
	})

	for name, mutation := range withCredentialsMutations(map[string][2]string{
		"The spec catches a wrong signing key":          {`"codebuild", "aws4_request"]`, `"codebuild", "aws4_request_"]`},
		"The spec catches a build started while busy":   {`if (busy !== undefined && wait === 0) {`, `if (false) {`},
		"The spec catches checking too many builds":     {"ids.slice(0, 3)", "ids"},
		"The spec catches a refused build that rejects": {`if (wait === 0) {`, `if (false) {`},
	}) {
		t.Run(name, func(t *testing.T) {
			broken := strings.Replace(src, mutation[0], mutation[1], 1)
			if broken == src {
				t.Fatalf("%q was not found", mutation[0])
			}
			writeTarget(t, root, map[string]string{"adapters/SiteBuild.ts": broken})
			defer writeTarget(t, root, map[string]string{"adapters/SiteBuild.ts": src})
			if out := spec(t); strings.Contains(out, "# fail 0") {
				t.Errorf("expected a failing test, got:\n%s", out)
			}
		})
	}

	t.Run("Rejects an invalid config", func(t *testing.T) {
		bad := adapter
		bad.Config = map[string]string{"check_builds": "3); evil("}
		if err := ts_ast.GenerateAdapter(writeTS(t, ""), bad); err == nil || !strings.Contains(err.Error(), "check_builds") {
			t.Errorf("expected a check_builds error, got %v", err)
		}
	})

	t.Run("A port that declares a method differently fails the type check", func(t *testing.T) {
		wrong := port
		wrong.Methods = []ir.Method{method(t, "Start", "string", false)}
		if diagnostics := typeCheckDiagnostics(t, kindTarget(t, wrong, adapter)); !strings.Contains(diagnostics, "TS2416") {
			t.Errorf("expected TS2416, got:\n%s", diagnostics)
		}
	})
}

func TestGenerateAdapterCodeBuildTriggerWaits(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	port := ir.Port{Name: "SiteBuilder", Domain: "catalog", Methods: []ir.Method{
		method(t, "Start", "map(string)", false),
	}}
	adapter := ir.Adapter{Name: "SiteBuild", Port: port.Name, Domain: port.Domain, Type: "codebuild", Kind: kinds.AWSCodeBuildTrigger,
		Config: map[string]string{"check_builds": "3", "read_phase": "BUILD", "wait_seconds": "30"}}
	root := kindTarget(t, port, adapter)
	src := readFile(t, filepath.Join(root, "adapters", "SiteBuild.ts"))
	spec := func(t *testing.T) string {
		t.Helper()
		cmd := exec.Command("node", "--experimental-transform-types", "--no-warnings", "--import", "./test/globals.ts",
			"--test-reporter=tap", "--test", "adapters/SiteBuild.spec.ts")
		cmd.Dir = root
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	t.Run("Generates a waiting adapter", func(t *testing.T) {
		for _, want := range []string{
			"const wait: number = 30 * 1000;",
			`order.indexOf("BUILD")`,
			"ids.slice(0, 3)",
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
		if out := spec(t); !strings.Contains(out, "# pass 19") || !strings.Contains(out, "# fail 0") {
			t.Errorf("expected 19 passing tests, got:\n%s\n%s", out, readFile(t, filepath.Join(root, "adapters", "SiteBuild.spec.ts")))
		}
	})

	for name, mutation := range map[string][2]string{
		"The spec catches a build in the read phase counted as before it": {
			`at < order.indexOf("BUILD")`, `at <= order.indexOf("BUILD")`},
		"The spec catches a failed phase ignored":       {"&& !failed;", ";"},
		"The spec catches not waiting":                  {`if (busy !== undefined && wait === 0) {`, `if (busy !== undefined) {`},
		"The spec catches a refused build not checked":  {`if (wait === 0) {`, `if (true) {`},
		"The spec catches waiting too long":             {"getTime() + wait;", "getTime() + 2 * wait;"},
		"The spec catches a build before it read ended": {`if (unread !== undefined) {`, `if (false) {`},
	} {
		t.Run(name, func(t *testing.T) {
			broken := strings.Replace(src, mutation[0], mutation[1], 1)
			if broken == src {
				t.Fatalf("%q was not found", mutation[0])
			}
			writeTarget(t, root, map[string]string{"adapters/SiteBuild.ts": broken})
			defer writeTarget(t, root, map[string]string{"adapters/SiteBuild.ts": src})
			if out := spec(t); strings.Contains(out, "# fail 0") {
				t.Errorf("expected a failing test, got:\n%s", out)
			}
		})
	}

	t.Run("Rejects an invalid config", func(t *testing.T) {
		for setting, value := range map[string]string{"read_phase": "QUEUED", "wait_seconds": "901"} {
			bad := adapter
			bad.Config = map[string]string{setting: value}
			if err := ts_ast.GenerateAdapter(writeTS(t, ""), bad); err == nil || !strings.Contains(err.Error(), setting) {
				t.Errorf("expected a %s error, got %v", setting, err)
			}
		}
	})
}

// withCredentialsMutations adds to the mutations of an AWS kind's adapter those of the
// credentials method the AWS kinds share, which the shared container credentials spec must catch.
func withCredentialsMutations(mutations map[string][2]string) map[string][2]string {
	shared := map[string][2]string{
		"The spec catches ignored container credentials": {
			`if ((accessKeyId !== undefined && accessKeyId !== "") || (relative === "" && full === "")) {`, `if (true) {`},
		"The spec catches credentials kept past their expiry": {
			`cached.expires - 5 * 60 * 1000 > this.#now().getTime()`, `cached.expires + 5 * 60 * 1000 > this.#now().getTime()`},
		"The spec catches credentials fetched every time": {
			`this.#containerCredentials = credentials;`, `this.#containerCredentials = undefined;`},
		"The spec catches a full URI that isn't HTTPS or local": {
			`if (url.protocol !== "https:" && !local.includes(url.hostname)) {`, `if (false) {`},
		"The spec catches a missing authorization token": {
			`headers: token !== "" ? { authorization: token } : {}`, `headers: {}`},
	}
	for name, mutation := range mutations {
		shared[name] = mutation
	}
	return shared
}
