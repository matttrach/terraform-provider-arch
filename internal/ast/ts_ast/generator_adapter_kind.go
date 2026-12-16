// Copyright matttrach 2026

package ts_ast

import (
	"fmt"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/kinds"
)

// kindRenderer renders the TypeScript of one adapter kind: the adapter class and the describe
// block of its spec. Both get the adapter, its config with the kind's defaults applied, and the
// environment variable read for each of the kind's env keys. imports are the value imports the
// class needs besides its base class, and specImports those the spec needs besides the adapter.
type kindRenderer struct {
	class       func(adapter ir.Adapter, base string, config, env map[string]string) string
	spec        func(adapter ir.Adapter, config, env map[string]string) string
	imports     []valueImport
	specImports []valueImport
}

// kindRenderers has a renderer for every kind in internal/kinds.
var kindRenderers = map[string]kindRenderer{
	kinds.HTTPJSON: {class: httpJSONClass, spec: httpJSONSpec},
	kinds.AWSS3Presign: {class: s3PresignClass, spec: s3PresignSpec,
		imports: []valueImport{{Name: "createHmac", ModuleSpecifier: "node:crypto"}, awsCredentialsImport}},
	kinds.AWSCognitoAuth: {class: cognitoAuthClass, spec: cognitoAuthSpec,
		imports:     []valueImport{{Name: "createPublicKey", ModuleSpecifier: "node:crypto"}, {Name: "verify", ModuleSpecifier: "node:crypto"}},
		specImports: []valueImport{{Name: "generateKeyPairSync", ModuleSpecifier: "node:crypto"}, {Name: "sign", ModuleSpecifier: "node:crypto"}}},
	kinds.AWSCognitoSRP:        {class: cognitoSRPClass, spec: cognitoSRPSpec},
	kinds.AWSS3PresignedUpload: {class: s3PresignedUploadClass, spec: s3PresignedUploadSpec},
	kinds.AWSDynamoDBRepository: {class: dynamoDBRepositoryClass, spec: dynamoDBRepositorySpec,
		imports: append([]valueImport{{Name: "createHash", ModuleSpecifier: "node:crypto"}, {Name: "createHmac", ModuleSpecifier: "node:crypto"}}, awsCredentialsImport)},
	kinds.AWSS3ImageMetadata: {class: s3ImageMetadataClass, spec: s3ImageMetadataSpec,
		imports: append([]valueImport{{Name: "createHash", ModuleSpecifier: "node:crypto"}, {Name: "createHmac", ModuleSpecifier: "node:crypto"}}, awsCredentialsImport)},
	kinds.AWSS3ImageTransform: {class: s3ImageTransformClass, spec: s3ImageTransformSpec,
		imports: append([]valueImport{{Name: "createHash", ModuleSpecifier: "node:crypto"}, {Name: "createHmac", ModuleSpecifier: "node:crypto"}}, awsCredentialsImport)},
	kinds.AWSCodeBuildTrigger: {class: codeBuildTriggerClass, spec: codeBuildTriggerSpec,
		imports: append([]valueImport{{Name: "createHash", ModuleSpecifier: "node:crypto"}, {Name: "createHmac", ModuleSpecifier: "node:crypto"}}, awsCredentialsImport)},
}

// resolveKind looks up the adapter's kind and renderer, checks its config, and returns the config
// with the kind's defaults applied and the adapter's environment variables.
func resolveKind(adapter ir.Adapter) (kindRenderer, map[string]string, map[string]string, error) {
	kind, ok := kinds.Get(adapter.Kind)
	if !ok {
		return kindRenderer{}, nil, nil, fmt.Errorf("unknown adapter kind %q; the kinds are: %s", adapter.Kind, strings.Join(kinds.Names(), ", "))
	}
	renderer, ok := kindRenderers[adapter.Kind]
	if !ok {
		return kindRenderer{}, nil, nil, fmt.Errorf("the adapter kind %q has no TypeScript renderer", adapter.Kind)
	}
	if err := kind.Validate(adapter.Config); err != nil {
		return kindRenderer{}, nil, nil, fmt.Errorf("adapter %s: %w", adapter.Name, err)
	}
	return renderer, kind.Resolve(adapter.Config), kind.Environment(adapter.Name), nil
}

// generateKindAdapter adds the class of an adapter with a kind, which extends base and overrides
// the kind's methods, so the port must declare each of them, with the same signature.
func generateKindAdapter(filepath string, adapter ir.Adapter, base string, imports []valueImport) error {
	renderer, config, env, err := resolveKind(adapter)
	if err != nil {
		return err
	}
	return appendWithImports(filepath, renderer.class(adapter, base, config, env), append(imports, renderer.imports...), nil)
}

// GenerateAdapterTest adds a describe block named after an adapter with a kind, which tests the
// generated adapter against fakes of what it calls (fetch, the environment), so it runs offline.
// The adapter is imported from ./<Name>.ts. The block is added without checking for an existing
// one, so callers remove the symbol first.
func GenerateAdapterTest(filepath string, adapter ir.Adapter) error {
	if adapter.Kind == "" {
		return fmt.Errorf("adapter %s has no kind to test", adapter.Name)
	}
	renderer, config, env, err := resolveKind(adapter)
	if err != nil {
		return err
	}
	imports := append([]valueImport{{Name: adapter.Name, ModuleSpecifier: "./" + adapter.Name + ".ts"}}, renderer.specImports...)
	return appendWithImports(filepath, renderer.spec(adapter, config, env), imports, nil)
}

func httpJSONClass(adapter ir.Adapter, base string, config, env map[string]string) string {
	// $BASE_URL comes before $BASE: at the same position, the earlier pair wins.
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$BASE_URL", env["base_url"],
		"$BASE", base,
		"$TYPE", adapter.Type,
		"$PORT", adapter.Domain+"."+adapter.Port,
		"$TIMEOUT", config["timeout_ms"],
	).Replace(httpJSONClassTS)
}

func httpJSONSpec(adapter ir.Adapter, _ map[string]string, env map[string]string) string {
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$BASE_URL", env["base_url"],
	).Replace(httpJSONSpecTS)
}

// httpJSONClassTS is the http_json adapter. Its placeholders are identifiers and a whole number,
// which the kind's settings checks guarantee, so they need no quoting.
const httpJSONClassTS = `/**
 * $NAME is the $TYPE adapter for $PORT, of the http_json kind. It calls the JSON API at the
 * URL in the $BASE_URL environment variable with fetch, and aborts a request after $TIMEOUT ms.
 * Requests that respond with a status that isn't 2xx reject, except a 404 from get. It runs in
 * browsers, given the environment.
 */
export class $NAME extends $BASE {
    /** environment names the environment variables $NAME reads. */
    static readonly environment: readonly string[] = ["$BASE_URL"];

    readonly #env: Readonly<Record<string, string | undefined>>;
    readonly #fetch: typeof fetch;

    constructor(env: Readonly<Record<string, string | undefined>> = process.env, fetchFn: typeof fetch = fetch) {
        super();
        this.#env = env;
        // A browser's fetch throws "Illegal invocation" when called as a method, as this.#fetch(...) is.
        this.#fetch = (...args: Parameters<typeof fetch>) => fetchFn(...args);
    }

    /** get resolves to the body of GET path, or to undefined on a 404. */
    override async get(path: string): Promise<string | undefined> {
        const response = await this.#request("GET", path, undefined);
        if (response.status === 404) {
            return undefined;
        }
        return this.#body("GET", path, response);
    }

    /** post sends body to path as JSON and resolves to the response body. */
    override async post(path: string, body: string): Promise<string> {
        const response = await this.#request("POST", path, body);
        return this.#body("POST", path, response);
    }

    async #request(method: string, path: string, body: string | undefined): Promise<Response> {
        const baseUrl = this.#env["$BASE_URL"];
        if (baseUrl === undefined || baseUrl === "") {
            throw new Error("$NAME: the environment variable $BASE_URL is not set");
        }
        const init: { method: string; headers: Record<string, string>; signal: AbortSignal; body?: string } = {
            method,
            headers: { accept: "application/json" },
            signal: AbortSignal.timeout($TIMEOUT),
        };
        if (body !== undefined) {
            init.body = body;
            init.headers["content-type"] = "application/json";
        }
        const url = baseUrl.replace(/\/+$/, "") + (path.startsWith("/") ? path : "/" + path);
        return this.#fetch(url, init);
    }

    async #body(method: string, path: string, response: Response): Promise<string> {
        if (!response.ok) {
            throw new Error("$NAME: " + method + " " + path + " responded " + response.status);
        }
        return response.text();
    }
}
`

const httpJSONSpecTS = `describe("$NAME", () => {
    const env = { $BASE_URL: "https://api.example.test/v1/" };

    // fake answers each request with the next response and records the requests.
    function fake(...responses: Response[]) {
        const requests: { url: string; init: RequestInit | undefined }[] = [];
        const fetchFn = async function (this: unknown, input: string | URL | Request, init?: RequestInit): Promise<Response> {
            if (this !== undefined) {
                throw new Error("fetch was called as a method, which a browser's fetch refuses");
            }
            requests.push({ url: String(input), init });
            const response = responses.shift();
            if (response === undefined) {
                throw new Error("unexpected request to " + String(input));
            }
            return response;
        };
        return { requests, fetchFn };
    }

    // rejection resolves to the message promise rejects with.
    async function rejection(promise: Promise<unknown>): Promise<string> {
        try {
            await promise;
        } catch (error) {
            return error instanceof Error ? error.message : String(error);
        }
        throw new Error("expected a rejection");
    }

    it("get resolves to the response body", async () => {
        const { requests, fetchFn } = fake(new Response("{\"ok\":true}"));
        const body = await new $NAME(env, fetchFn).get("/items/1");
        if (body !== "{\"ok\":true}") {
            throw new Error("unexpected body " + body);
        }
        if (requests[0]?.url !== "https://api.example.test/v1/items/1" || requests[0]?.init?.method !== "GET") {
            throw new Error("unexpected request " + JSON.stringify(requests));
        }
    });

    it("get resolves to undefined on a 404", async () => {
        const { requests, fetchFn } = fake(new Response("missing", { status: 404 }));
        const body = await new $NAME(env, fetchFn).get("items/2");
        if (body !== undefined) {
            throw new Error("expected undefined, got " + body);
        }
        if (requests[0]?.url !== "https://api.example.test/v1/items/2") {
            throw new Error("unexpected request " + JSON.stringify(requests));
        }
    });

    it("post sends the body as JSON", async () => {
        const { requests, fetchFn } = fake(new Response("{\"id\":\"1\"}", { status: 201 }));
        const body = await new $NAME(env, fetchFn).post("/items", "{\"name\":\"heron\"}");
        if (body !== "{\"id\":\"1\"}") {
            throw new Error("unexpected body " + body);
        }
        const init = requests[0]?.init;
        if (init?.method !== "POST" || init.body !== "{\"name\":\"heron\"}" ||
            new Headers(init.headers).get("content-type") !== "application/json") {
            throw new Error("unexpected request " + JSON.stringify(requests));
        }
    });

    it("post rejects on a 404", async () => {
        const { fetchFn } = fake(new Response("missing", { status: 404 }));
        const message = await rejection(new $NAME(env, fetchFn).post("/items", "{}"));
        if (message !== "$NAME: POST /items responded 404") {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("rejects a status that isn't 2xx", async () => {
        const { fetchFn } = fake(new Response("boom", { status: 500 }));
        const message = await rejection(new $NAME(env, fetchFn).get("/items/1"));
        if (message !== "$NAME: GET /items/1 responded 500") {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("rejects when $BASE_URL is not set", async () => {
        const { requests, fetchFn } = fake();
        const message = await rejection(new $NAME({}, fetchFn).get("/items/1"));
        if (message !== "$NAME: the environment variable $BASE_URL is not set" || requests.length !== 0) {
            throw new Error("unexpected rejection " + message);
        }
    });
});
`
