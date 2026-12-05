// Copyright matttrach 2026

package ts_ast

import (
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

func codeBuildTriggerClass(adapter ir.Adapter, base string, config, env map[string]string) string {
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$PROJECT", env["project"],
		"$BASE", base,
		"$TYPE", adapter.Type,
		"$PORT", adapter.Domain+"."+adapter.Port,
		"$CHECK", config["check_builds"],
	).Replace(codeBuildTriggerClassTS)
}

const codeBuildSpecProject = "site-test"

func codeBuildTriggerSpec(adapter ir.Adapter, config, env map[string]string) string {
	listBody := `{"projectName":` + jsonString(codeBuildSpecProject) + `,"sortOrder":"DESCENDING"}`
	host := "codebuild." + presignSpecCreds.Region + ".amazonaws.com"
	want := awsJSONAuthorization(presignSpecCreds, "codebuild", "application/x-amz-json-1.1", host,
		"CodeBuild_20161006.ListBuildsForProject", listBody, presignSpecNow)
	// $PROJECT_NAME comes before $PROJECT: at the same position, the earlier pair wins.
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$PROJECT_NAME", jsonString(codeBuildSpecProject),
		"$PROJECT", env["project"],
		"$CHECK", config["check_builds"],
		"$NOW", jsonString(presignSpecNow.Format("2006-01-02T15:04:05.000Z")),
		"$AMZ_DATE", jsonString(presignSpecNow.Format("20060102T150405Z")),
		"$REGION", jsonString(presignSpecCreds.Region),
		"$ACCESS_KEY_ID", jsonString(presignSpecCreds.AccessKeyID),
		"$SECRET_ACCESS_KEY", jsonString(presignSpecCreds.SecretAccessKey),
		"$SESSION_TOKEN", jsonString(presignSpecCreds.SessionToken),
		"$LIST_BODY", jsonString(listBody),
		"$AUTHORIZATION", jsonString(want),
	).Replace(codeBuildTriggerSpecTS)
}

// codeBuildTriggerClassTS is the aws_codebuild_trigger adapter. Its placeholders are identifiers
// and a whole number, which the kind's settings checks guarantee.
const codeBuildTriggerClassTS = `/**
 * $NAME is the $TYPE adapter for $PORT, of the aws_codebuild_trigger kind. It starts a build of the
 * CodeBuild project named in the $PROJECT environment variable, unless one of the project's $CHECK
 * newest builds is in progress. It calls the CodeBuild API with fetch, signed with the AWS
 * credentials and region of the environment (AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY,
 * AWS_SESSION_TOKEN and AWS_REGION, which AWS Lambda sets, or the container credentials endpoint,
 * which CodeBuild and ECS set); AWS_ENDPOINT_URL_CODEBUILD overrides the endpoint.
 */
export class $NAME extends $BASE {
    readonly #env: Readonly<Record<string, string | undefined>>;
    readonly #fetch: typeof fetch;
    readonly #now: () => Date;

    constructor(
        env: Readonly<Record<string, string | undefined>> = process.env,
        fetchFn: typeof fetch = fetch,
        now: () => Date = () => new Date(),
    ) {
        super();
        this.#env = env;
        this.#fetch = fetchFn;
        this.#now = now;
    }

    /**
     * start starts a build unless one is in progress (queued or running), and resolves to started
     * ("true" or "false") and build_id: the build it started, or the one in progress. When the
     * project's concurrent build limit refuses the build, it resolves to started "false" with an
     * empty build_id.
     */
    override async start(): Promise<Record<string, string>> {
        const project = this.#require("$PROJECT");
        const listed = await this.#call("ListBuildsForProject", { projectName: project, sortOrder: "DESCENDING" });
        const ids = (listed["ids"] ?? []) as string[];
        const latest = ids.slice(0, $CHECK);
        if (latest.length > 0) {
            const got = await this.#call("BatchGetBuilds", { ids: latest });
            const builds = (got["builds"] ?? []) as { id?: string; buildStatus?: string }[];
            const busy = builds.find((build) => build.buildStatus === "IN_PROGRESS");
            if (busy !== undefined) {
                return { started: "false", build_id: busy.id ?? "" };
            }
        }
        const sent = await this.#send("StartBuild", { projectName: project });
        const limited = sent.status === 400 && sent.type === "AccountLimitExceededException";
        if (limited) {
            return { started: "false", build_id: "" };
        }
        const build = this.#parse("StartBuild", sent)["build"] as { id?: string } | undefined;
        return { started: "true", build_id: build?.id ?? "" };
    }

    /** call sends a signed request for a CodeBuild operation and resolves to its parsed response. */
    async #call(operation: string, input: Record<string, unknown>): Promise<Record<string, unknown>> {
        return this.#parse(operation, await this.#send(operation, input));
    }

    /** parse resolves to the parsed response, and rejects a status that isn't 2xx. */
    #parse(operation: string, sent: { status: number; text: string }): Record<string, unknown> {
        if (sent.status < 200 || sent.status > 299) {
            throw new Error("$NAME: CodeBuild " + operation + " failed with " + sent.status + ": " + sent.text);
        }
        return (sent.text === "" ? {} : JSON.parse(sent.text)) as Record<string, unknown>;
    }

    /**
     * send sends a signed request for a CodeBuild operation, and resolves to the response's status,
     * its body and, for an error, its type without a namespace.
     */
    async #send(operation: string, input: Record<string, unknown>): Promise<{ status: number; text: string; type: string }> {
        const region = this.#require("AWS_REGION");
        const { accessKeyId, secretAccessKey, sessionToken } = await this.#credentials();
        const endpoint = this.#env["AWS_ENDPOINT_URL_CODEBUILD"];
        const url = new URL(endpoint !== undefined && endpoint !== "" ? endpoint : "https://codebuild." + region + ".amazonaws.com/");
        const body = JSON.stringify(input);
        const amzDate = this.#now().toISOString().slice(0, 19).replace(/[-:]/g, "") + "Z";
        const day = amzDate.slice(0, 8);
        const headers: Record<string, string> = {
            "content-type": "application/x-amz-json-1.1",
            host: url.host,
            "x-amz-date": amzDate,
            "x-amz-target": "CodeBuild_20161006." + operation,
        };
        if (sessionToken !== undefined && sessionToken !== "") {
            headers["x-amz-security-token"] = sessionToken;
        }
        const names = Object.keys(headers).sort();
        const signedHeaders = names.join(";");
        const canonicalHeaders = names.map((name) => name + ":" + headers[name] + "\n").join("");
        const canonical = ["POST", url.pathname, "", canonicalHeaders, signedHeaders, createHash("sha256").update(body).digest("hex")].join("\n");
        const scope = day + "/" + region + "/codebuild/aws4_request";
        const stringToSign = ["AWS4-HMAC-SHA256", amzDate, scope, createHash("sha256").update(canonical).digest("hex")].join("\n");
        let key = createHmac("sha256", "AWS4" + secretAccessKey).update(day).digest();
        for (const part of [region, "codebuild", "aws4_request"]) {
            key = createHmac("sha256", key).update(part).digest();
        }
        const signature = createHmac("sha256", key).update(stringToSign).digest("hex");
        const sent: Record<string, string> = { ...headers };
        delete sent["host"];
        sent["authorization"] = "AWS4-HMAC-SHA256 Credential=" + accessKeyId + "/" + scope + ", SignedHeaders=" + signedHeaders + ", Signature=" + signature;
        const response = await this.#fetch(url, { method: "POST", headers: sent, body });
        const text = await response.text();
        let type = "";
        if (!response.ok) {
            try {
                const parsed = JSON.parse(text) as { __type?: unknown };
                type = typeof parsed.__type === "string" ? parsed.__type : "";
            } catch {
                type = "";
            }
            if (type === "") {
                type = (response.headers.get("x-amzn-errortype") ?? "").split(":")[0] ?? "";
            }
            type = type.slice(type.lastIndexOf("#") + 1);
        }
        return { status: response.status, text, type };
    }
` + awsCredentialsTS + `
    #require(variable: string): string {
        const value = this.#env[variable];
        if (value === undefined || value === "") {
            throw new Error("$NAME: the environment variable " + variable + " is not set");
        }
        return value;
    }
}
`

// codeBuildTriggerSpecTS checks the adapter against a fake fetch, and its signature against one
// computed in Go for the same request.
const codeBuildTriggerSpecTS = `describe("$NAME", () => {
    const env = {
        $PROJECT: $PROJECT_NAME,
        AWS_REGION: $REGION,
        AWS_ACCESS_KEY_ID: $ACCESS_KEY_ID,
        AWS_SECRET_ACCESS_KEY: $SECRET_ACCESS_KEY,
        AWS_SESSION_TOKEN: $SESSION_TOKEN,
    };
    const now = () => new Date($NOW);

    interface Call {
        url: string;
        headers: Record<string, string>;
        body: Record<string, unknown>;
        raw: string;
    }

    // fake returns a fetch that records each request and responds with the next of responses.
    function fake(responses: [number, unknown][]): { fetchFn: typeof fetch; calls: Call[] } {
        const calls: Call[] = [];
        const fetchFn = (async (url: string | URL | Request, init?: RequestInit) => {
            const raw = String(init?.body ?? "");
            calls.push({ url: String(url), headers: (init?.headers ?? {}) as Record<string, string>, body: JSON.parse(raw) as Record<string, unknown>, raw });
            const [status, body] = responses[calls.length - 1] ?? [500, { message: "unexpected request" }];
            return new Response(JSON.stringify(body), { status });
        }) as typeof fetch;
        return { fetchFn, calls };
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

    // expect throws unless got and want are the same as JSON.
    function expect(what: string, got: unknown, want: unknown): void {
        if (JSON.stringify(got) !== JSON.stringify(want)) {
            throw new Error("unexpected " + what + " " + JSON.stringify(got) + ", want " + JSON.stringify(want));
        }
    }

    it("start starts a build when none is in progress", async () => {
        const { fetchFn, calls } = fake([
            [200, { ids: ["site:2", "site:1"] }],
            [200, { builds: [{ id: "site:2", buildStatus: "SUCCEEDED" }, { id: "site:1", buildStatus: "FAILED" }] }],
            [200, { build: { id: "site:3", buildStatus: "IN_PROGRESS" } }],
        ]);
        expect("result", await new $NAME(env, fetchFn, now).start(), { started: "true", build_id: "site:3" });
        expect("targets", calls.map((c) => c.headers["x-amz-target"]), [
            "CodeBuild_20161006.ListBuildsForProject",
            "CodeBuild_20161006.BatchGetBuilds",
            "CodeBuild_20161006.StartBuild",
        ]);
        expect("requests", calls.map((c) => c.body), [
            { projectName: $PROJECT_NAME, sortOrder: "DESCENDING" },
            { ids: ["site:2", "site:1"] },
            { projectName: $PROJECT_NAME },
        ]);
    });

    it("start signs its requests", async () => {
        const { fetchFn, calls } = fake([[200, { ids: [] }], [200, { build: { id: "site:1" } }]]);
        await new $NAME(env, fetchFn, now).start();
        const call = calls[0];
        if (call === undefined) {
            throw new Error("expected a request");
        }
        expect("URL", call.url, "https://codebuild." + $REGION + ".amazonaws.com/");
        expect("body", call.raw, $LIST_BODY);
        const want: Record<string, string> = {
            "content-type": "application/x-amz-json-1.1",
            "x-amz-date": $AMZ_DATE,
            "x-amz-target": "CodeBuild_20161006.ListBuildsForProject",
            "x-amz-security-token": $SESSION_TOKEN,
            authorization: $AUTHORIZATION,
        };
        for (const [name, value] of Object.entries(want)) {
            expect(name + " header", call.headers[name], value);
        }
    });

    it("start doesn't start a build while one is in progress", async () => {
        const { fetchFn, calls } = fake([
            [200, { ids: ["site:2", "site:1"] }],
            [200, { builds: [{ id: "site:2", buildStatus: "IN_PROGRESS", currentPhase: "QUEUED" }, { id: "site:1", buildStatus: "SUCCEEDED" }] }],
        ]);
        expect("result", await new $NAME(env, fetchFn, now).start(), { started: "false", build_id: "site:2" });
        expect("number of requests", calls.length, 2);
    });

    it("start starts the first build of a project", async () => {
        const { fetchFn, calls } = fake([[200, { ids: [] }], [200, { build: { id: "site:1" } }]]);
        expect("result", await new $NAME(env, fetchFn, now).start(), { started: "true", build_id: "site:1" });
        expect("targets", calls.map((c) => c.headers["x-amz-target"]), ["CodeBuild_20161006.ListBuildsForProject", "CodeBuild_20161006.StartBuild"]);
    });

    it("start checks only the $CHECK newest builds", async () => {
        const ids = Array.from({ length: $CHECK + 2 }, (_, i) => "site:" + ($CHECK + 2 - i));
        const { fetchFn, calls } = fake([[200, { ids }], [200, { builds: [] }], [200, { build: { id: "site:0" } }]]);
        await new $NAME(env, fetchFn, now).start();
        expect("builds checked", calls[1]?.body, { ids: ids.slice(0, $CHECK) });
    });

    it("start doesn't start a build the concurrent build limit refuses", async () => {
        const { fetchFn, calls } = fake([
            [200, { ids: [] }],
            [400, { __type: "com.amazonaws.codebuild#AccountLimitExceededException", message: "Cannot have more than 1 builds in queue" }],
        ]);
        expect("result", await new $NAME(env, fetchFn, now).start(), { started: "false", build_id: "" });
        expect("number of requests", calls.length, 2);
    });

    it("rejects when CodeBuild responds with another error", async () => {
        const { fetchFn } = fake([[400, { __type: "ResourceNotFoundException", message: "project not found" }]]);
        const message = await rejection(new $NAME(env, fetchFn, now).start());
        if (!message.startsWith("$NAME: CodeBuild ListBuildsForProject failed with 400: ") || !message.includes("project not found")) {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("calls AWS_ENDPOINT_URL_CODEBUILD when it is set", async () => {
        const { fetchFn, calls } = fake([[200, { ids: [] }], [200, { build: { id: "site:1" } }]]);
        await new $NAME({ ...env, AWS_ENDPOINT_URL_CODEBUILD: "http://127.0.0.1:4566" }, fetchFn, now).start();
        expect("URLs", calls.map((c) => c.url), ["http://127.0.0.1:4566/", "http://127.0.0.1:4566/"]);
    });

    it("rejects when $PROJECT is not set", async () => {
        const { $PROJECT: _, ...unset } = env;
        const { fetchFn, calls } = fake([]);
        const message = await rejection(new $NAME(unset, fetchFn, now).start());
        if (message !== "$NAME: the environment variable $PROJECT is not set" || calls.length !== 0) {
            throw new Error("unexpected rejection " + message);
        }
    });

    function operation(e: Readonly<Record<string, string | undefined>>, fetchFn: typeof fetch): () => Promise<unknown> {
        const adapter = new $NAME(e, fetchFn, now);
        return () => adapter.start();
    }
` + awsCredentialsSpecTS + `});
`
