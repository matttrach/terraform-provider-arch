// Copyright matttrach 2026

package ts_ast

// awsCredentialsImport is the value import the credentials method needs.
var awsCredentialsImport = valueImport{Name: "readFile", ModuleSpecifier: "node:fs/promises"}

// awsCredentialsTS is the credentials method the AWS adapter kinds share, which their class
// templates include. The class must have #env, #fetch, #now and #require, and import readFile
// from node:fs/promises. Its only placeholder is $NAME.
//
// Lambda sets the role's credentials in the environment. CodeBuild and ECS set none, but serve
// them from the container credentials endpoint, at AWS_CONTAINER_CREDENTIALS_RELATIVE_URI on
// 169.254.170.2, or at AWS_CONTAINER_CREDENTIALS_FULL_URI (EKS Pod Identity) with an
// authorization token. Like the AWS SDKs, a full URI must use HTTPS or a local host.
const awsCredentialsTS = `
    #containerCredentials: { accessKeyId: string; secretAccessKey: string; sessionToken: string | undefined; expires: number } | undefined;

    /**
     * credentials resolves to the AWS credentials of the environment (AWS_ACCESS_KEY_ID,
     * AWS_SECRET_ACCESS_KEY and AWS_SESSION_TOKEN, which AWS Lambda sets). Without them, it
     * resolves to those of the container credentials endpoint (AWS_CONTAINER_CREDENTIALS_RELATIVE_URI
     * or AWS_CONTAINER_CREDENTIALS_FULL_URI, which CodeBuild and ECS set), which it keeps until
     * 5 minutes before they expire.
     */
    async #credentials(): Promise<{ accessKeyId: string; secretAccessKey: string; sessionToken: string | undefined }> {
        const accessKeyId = this.#env["AWS_ACCESS_KEY_ID"];
        const relative = this.#env["AWS_CONTAINER_CREDENTIALS_RELATIVE_URI"] ?? "";
        const full = this.#env["AWS_CONTAINER_CREDENTIALS_FULL_URI"] ?? "";
        if ((accessKeyId !== undefined && accessKeyId !== "") || (relative === "" && full === "")) {
            return {
                accessKeyId: this.#require("AWS_ACCESS_KEY_ID"),
                secretAccessKey: this.#require("AWS_SECRET_ACCESS_KEY"),
                sessionToken: this.#env["AWS_SESSION_TOKEN"],
            };
        }
        const cached = this.#containerCredentials;
        if (cached !== undefined && cached.expires - 5 * 60 * 1000 > this.#now().getTime()) {
            return cached;
        }
        const url = new URL(relative !== "" ? "http://169.254.170.2" + relative : full);
        const local = ["127.0.0.1", "[::1]", "localhost", "169.254.170.2", "169.254.170.23", "[fd00:ec2::23]"];
        if (url.protocol !== "https:" && !local.includes(url.hostname)) {
            throw new Error("$NAME: the container credentials endpoint must use HTTPS or a local host, not " + url.host);
        }
        const tokenFile = this.#env["AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE"] ?? "";
        const token = tokenFile !== "" ? (await readFile(tokenFile, "utf8")).trim() : (this.#env["AWS_CONTAINER_AUTHORIZATION_TOKEN"] ?? "");
        const response = await this.#fetch(url, { headers: token !== "" ? { authorization: token } : {} });
        const text = await response.text();
        if (!response.ok) {
            throw new Error("$NAME: the container credentials endpoint responded with " + response.status + ": " + text);
        }
        const body = JSON.parse(text) as Record<string, unknown>;
        if (typeof body["AccessKeyId"] !== "string" || typeof body["SecretAccessKey"] !== "string") {
            throw new Error("$NAME: the container credentials endpoint responded without credentials");
        }
        const expires = typeof body["Expiration"] === "string" ? Date.parse(body["Expiration"]) : Number.NaN;
        const credentials = {
            accessKeyId: body["AccessKeyId"],
            secretAccessKey: body["SecretAccessKey"],
            sessionToken: typeof body["Token"] === "string" ? body["Token"] : undefined,
            expires: Number.isNaN(expires) ? 0 : expires,
        };
        this.#containerCredentials = credentials;
        return credentials;
    }
`

// awsCredentialsSpecTS is the describe block the AWS adapter kinds' specs share, which checks
// that the adapter signs with the container credentials endpoint's credentials. The spec must
// define env (with the AWS_* keys), now, and operation, a function that makes an adapter with the
// given environment and fetch and returns a function running one of its operations. The block
// checks that the result, or a request after the endpoint's, carries the endpoint's credentials.
// It has no placeholders.
const awsCredentialsSpecTS = `
    describe("container credentials", () => {
        const { AWS_ACCESS_KEY_ID: _id, AWS_SECRET_ACCESS_KEY: _secret, AWS_SESSION_TOKEN: _token, ...keyless } = env;
        const relative = { ...keyless, AWS_CONTAINER_CREDENTIALS_RELATIVE_URI: "/v2/credentials/build" };

        // endpoint returns a fetch that serves credentials expiring at expiration from the
        // container credentials endpoints (or responds with status), and 500 to anything else.
        function endpoint(expiration: string, status = 200): { fetchFn: typeof fetch; calls: { url: string; headers: Record<string, string> }[] } {
            const calls: { url: string; headers: Record<string, string> }[] = [];
            const fetchFn = (async (url: string | URL | Request, init?: RequestInit) => {
                calls.push({ url: String(url), headers: (init?.headers ?? {}) as Record<string, string> });
                if (String(url).startsWith("http://169.254.170.2/") || String(url).startsWith("http://127.0.0.1:8080/")) {
                    const body = { AccessKeyId: "ASIACONTAINER", SecretAccessKey: "container-secret", Token: "container-token", Expiration: expiration };
                    return new Response(status === 200 ? JSON.stringify(body) : "denied", { status });
                }
                return new Response(JSON.stringify({ message: "not served" }), { status: 500 });
            }) as typeof fetch;
            return { fetchFn, calls };
        }

        // signed reports whether the result, or a request after the endpoint's, carries the
        // endpoint's access key and token.
        function signed(result: unknown, calls: { url: string; headers: Record<string, string> }[]): boolean {
            const sent = JSON.stringify(result ?? null) + JSON.stringify(calls.slice(1));
            return sent.includes("ASIACONTAINER/") && sent.includes("container-token");
        }

        async function settle(promise: Promise<unknown>): Promise<unknown> {
            try {
                return await promise;
            } catch (error) {
                return error instanceof Error ? error.message : String(error);
            }
        }

        const later = new Date(now().getTime() + 60 * 60 * 1000).toISOString();

        it("signs with the endpoint's credentials when the environment has none", async () => {
            const { fetchFn, calls } = endpoint(later);
            const result = await settle(operation(relative, fetchFn)());
            if (calls[0]?.url !== "http://169.254.170.2/v2/credentials/build" || !signed(result, calls)) {
                throw new Error("expected a request signed with the endpoint's credentials, got " + JSON.stringify({ result, calls }));
            }
        });

        it("keeps the endpoint's credentials until shortly before they expire", async () => {
            const fresh = endpoint(later);
            const adapter = operation(relative, fresh.fetchFn);
            await settle(adapter());
            await settle(adapter());
            const fetched = fresh.calls.filter((c) => c.url.startsWith("http://169.254.170.2/")).length;
            const expiring = endpoint(new Date(now().getTime() + 60 * 1000).toISOString());
            const again = operation(relative, expiring.fetchFn);
            await settle(again());
            await settle(again());
            const refetched = expiring.calls.filter((c) => c.url.startsWith("http://169.254.170.2/")).length;
            if (fetched !== 1 || refetched !== 2) {
                throw new Error("expected 1 fetch of fresh credentials and 2 of expiring ones, got " + fetched + " and " + refetched);
            }
        });

        it("sends the authorization token to a full URI", async () => {
            const { fetchFn, calls } = endpoint(later);
            const full = { ...keyless, AWS_CONTAINER_CREDENTIALS_FULL_URI: "http://127.0.0.1:8080/credentials", AWS_CONTAINER_AUTHORIZATION_TOKEN: "pod-token" };
            const result = await settle(operation(full, fetchFn)());
            if (calls[0]?.url !== "http://127.0.0.1:8080/credentials" || calls[0]?.headers["authorization"] !== "pod-token" || !signed(result, calls)) {
                throw new Error("expected the token sent to the full URI, got " + JSON.stringify({ result, calls }));
            }
        });

        it("rejects a full URI that is neither HTTPS nor local", async () => {
            const { fetchFn, calls } = endpoint(later);
            const result = await settle(operation({ ...keyless, AWS_CONTAINER_CREDENTIALS_FULL_URI: "http://example.com/credentials" }, fetchFn)());
            if (calls.length !== 0 || !String(result).includes("must use HTTPS or a local host")) {
                throw new Error("expected a rejection without a request, got " + JSON.stringify({ result, calls }));
            }
        });

        it("rejects when the endpoint fails", async () => {
            const { fetchFn, calls } = endpoint(later, 403);
            const result = await settle(operation(relative, fetchFn)());
            if (calls.length !== 1 || !String(result).includes("the container credentials endpoint responded with 403")) {
                throw new Error("expected a rejection after the endpoint's response, got " + JSON.stringify({ result, calls }));
            }
        });
    });
`
