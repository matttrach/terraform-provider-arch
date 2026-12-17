// Copyright matttrach 2026

package ts_ast

import (
	"slices"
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
		"$READ_PHASE", config["read_phase"],
		"$WAIT", config["wait_seconds"],
	).Replace(codeBuildTriggerClassTS)
}

const codeBuildSpecProject = "site-test"

// codeBuildPhases are a CodeBuild build's phases, in order.
var codeBuildPhases = []string{"SUBMITTED", "QUEUED", "PROVISIONING", "DOWNLOAD_SOURCE", "INSTALL", "PRE_BUILD",
	"BUILD", "POST_BUILD", "UPLOAD_ARTIFACTS", "FINALIZING", "COMPLETED"}

func codeBuildTriggerSpec(adapter ir.Adapter, config, env map[string]string) string {
	listBody := `{"projectName":` + jsonString(codeBuildSpecProject) + `,"sortOrder":"DESCENDING"}`
	host := "codebuild." + presignSpecCreds.Region + ".amazonaws.com"
	want := awsJSONAuthorization(presignSpecCreds, "codebuild", "application/x-amz-json-1.1", host,
		"CodeBuild_20161006.ListBuildsForProject", listBody, presignSpecNow)
	// The waiting tests apply only when the adapter waits; the read phase is never the first.
	mode := codeBuildTriggerNoWaitSpecTS
	if config["wait_seconds"] != "0" {
		mode = codeBuildTriggerWaitSpecTS
	}
	before := ""
	if i := slices.Index(codeBuildPhases, config["read_phase"]); i > 0 {
		before = codeBuildPhases[i-1]
	}
	// $PROJECT_NAME comes before $PROJECT: at the same position, the earlier pair wins.
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$PROJECT_NAME", jsonString(codeBuildSpecProject),
		"$PROJECT", env["project"],
		"$CHECK", config["check_builds"],
		"$READ_PHASE", config["read_phase"],
		"$BEFORE_READ", before,
		"$WAIT", config["wait_seconds"],
		"$NOW", jsonString(presignSpecNow.Format("2006-01-02T15:04:05.000Z")),
		"$AMZ_DATE", jsonString(presignSpecNow.Format("20060102T150405Z")),
		"$REGION", jsonString(presignSpecCreds.Region),
		"$ACCESS_KEY_ID", jsonString(presignSpecCreds.AccessKeyID),
		"$SECRET_ACCESS_KEY", jsonString(presignSpecCreds.SecretAccessKey),
		"$SESSION_TOKEN", jsonString(presignSpecCreds.SessionToken),
		"$LIST_BODY", jsonString(listBody),
		"$AUTHORIZATION", jsonString(want),
	).Replace(strings.Replace(codeBuildTriggerSpecTS, "$MODE_TESTS", mode, 1))
}

// codeBuildTriggerClassTS is the aws_codebuild_trigger adapter. Its placeholders are identifiers,
// whole numbers and a phase name, which the kind's settings checks guarantee.
const codeBuildTriggerClassTS = `/**
 * $NAME is the $TYPE adapter for $PORT, of the aws_codebuild_trigger kind. It starts a build of the
 * CodeBuild project named in the $PROJECT environment variable, unless one of the project's $CHECK
 * newest builds is in progress. With wait_seconds set, it makes sure a build reads the data after
 * start was called: a build in progress that hasn't reached the $READ_PHASE phase will, and
 * otherwise it waits up to $WAIT seconds for the build in progress to end and starts another. It
 * calls the CodeBuild API with fetch, signed with the AWS credentials and region of the environment
 * (AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY, AWS_SESSION_TOKEN and AWS_REGION, which AWS Lambda
 * sets, or the container credentials endpoint, which CodeBuild and ECS set);
 * AWS_ENDPOINT_URL_CODEBUILD overrides the endpoint.
 */
export class $NAME extends $BASE {
    readonly #env: Readonly<Record<string, string | undefined>>;
    readonly #fetch: typeof fetch;
    readonly #now: () => Date;
    readonly #sleep: (ms: number) => Promise<void>;

    constructor(
        env: Readonly<Record<string, string | undefined>> = process.env,
        fetchFn: typeof fetch = fetch,
        now: () => Date = () => new Date(),
        sleep: (ms: number) => Promise<void> = (ms) => new Promise((resolve) => setTimeout(resolve, ms)),
    ) {
        super();
        this.#env = env;
        this.#fetch = fetchFn;
        this.#now = now;
        this.#sleep = sleep;
    }

    /**
     * start starts a build unless one is in progress (queued or running), and resolves to started
     * ("true" or "false") and build_id: the build it started, or the one in progress. When the
     * project's concurrent build limit refuses the build, it resolves to started "false" with an
     * empty build_id.
     *
     * With wait_seconds above 0, a build in progress counts only if it hasn't reached the
     * $READ_PHASE phase (where the buildspec reads the data) and none of its phases failed, as it
     * will read data written before start was called. A build at or past $READ_PHASE may have read
     * the data already, so start waits for it to end, checking every 10 seconds, and decides again:
     * the first caller to see it end starts the next build, and the others find that build before
     * $READ_PHASE. A build the concurrent build limit refuses means another caller started one, so it
     * checks again too. It rejects after waiting $WAIT seconds, so the caller's timeout must be
     * longer, and the event that called it is retried.
     */
    override async start(): Promise<Record<string, string>> {
        const project = this.#require("$PROJECT");
        const wait: number = $WAIT * 1000;
        const deadline = this.#now().getTime() + wait;
        for (;;) {
            const listed = await this.#call("ListBuildsForProject", { projectName: project, sortOrder: "DESCENDING" });
            const ids = (listed["ids"] ?? []) as string[];
            const latest = ids.slice(0, $CHECK);
            let running: { id?: string; buildStatus?: string; currentPhase?: string; phases?: { phaseStatus?: string }[] }[] = [];
            if (latest.length > 0) {
                const got = await this.#call("BatchGetBuilds", { ids: latest });
                const builds = (got["builds"] ?? []) as typeof running;
                running = builds.filter((build) => build.buildStatus === "IN_PROGRESS");
            }
            const unread = running.find((build) => this.#beforeRead(build.currentPhase, build.phases));
            if (unread !== undefined) {
                return { started: "false", build_id: unread.id ?? "" };
            }
            const busy = running[0];
            if (busy !== undefined && wait === 0) {
                return { started: "false", build_id: busy.id ?? "" };
            }
            let waiting: string;
            if (busy === undefined) {
                const sent = await this.#send("StartBuild", { projectName: project });
                const limited = sent.status === 400 && sent.type === "AccountLimitExceededException";
                if (!limited) {
                    const build = this.#parse("StartBuild", sent)["build"] as { id?: string } | undefined;
                    return { started: "true", build_id: build?.id ?? "" };
                }
                if (wait === 0) {
                    return { started: "false", build_id: "" };
                }
                waiting = "the concurrent build limit refused a build of " + project;
            } else {
                waiting = "build " + (busy.id ?? "") + " is in phase " + (busy.currentPhase ?? "unknown") + ", at or past $READ_PHASE";
            }
            const left = deadline - this.#now().getTime();
            if (left <= 0) {
                throw new Error("$NAME: no build of " + project + " is sure to read the data after waiting $WAIT seconds: " + waiting);
            }
            console.log("$NAME: " + waiting + "; checking again in 10 seconds");
            await this.#sleep(Math.min(10000, left));
        }
    }

    /**
     * beforeRead reports whether a build in phase hasn't reached the $READ_PHASE phase and none of
     * its phases failed, so it will read the data later. An unknown phase counts as past it.
     */
    #beforeRead(phase: string | undefined, phases: { phaseStatus?: string }[] | undefined): boolean {
        const order = ["SUBMITTED", "QUEUED", "PROVISIONING", "DOWNLOAD_SOURCE", "INSTALL", "PRE_BUILD", "BUILD", "POST_BUILD", "UPLOAD_ARTIFACTS", "FINALIZING", "COMPLETED"];
        const at = order.indexOf(phase ?? "");
        const failed = (phases ?? []).some((p) => p.phaseStatus !== undefined && p.phaseStatus !== "SUCCEEDED");
        return at >= 0 && at < order.indexOf("$READ_PHASE") && !failed;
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
$MODE_TESTS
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

// codeBuildTriggerNoWaitSpecTS holds the spec's tests for an adapter whose wait_seconds is 0.
const codeBuildTriggerNoWaitSpecTS = `
    it("start doesn't start a build the concurrent build limit refuses", async () => {
        const { fetchFn, calls } = fake([
            [200, { ids: [] }],
            [400, { __type: "com.amazonaws.codebuild#AccountLimitExceededException", message: "Cannot have more than 1 builds in queue" }],
        ]);
        expect("result", await new $NAME(env, fetchFn, now).start(), { started: "false", build_id: "" });
        expect("number of requests", calls.length, 2);
    });

    it("start doesn't wait for a build past $READ_PHASE", async () => {
        const sleeps: number[] = [];
        const { fetchFn, calls } = fake([
            [200, { ids: ["site:2"] }],
            [200, { builds: [{ id: "site:2", buildStatus: "IN_PROGRESS", currentPhase: "COMPLETED" }] }],
        ]);
        const sleep = async (ms: number) => {
            sleeps.push(ms);
        };
        expect("result", await new $NAME(env, fetchFn, now, sleep).start(), { started: "false", build_id: "site:2" });
        expect("number of requests", calls.length, 2);
        expect("sleeps", sleeps, []);
    });
`

// codeBuildTriggerWaitSpecTS holds the spec's tests for an adapter that waits. Each test's clock
// moves on only when the adapter sleeps.
const codeBuildTriggerWaitSpecTS = `
    // clock returns a now and a sleep that moves it on, recording each sleep.
    function clock(): { now: () => Date; sleep: (ms: number) => Promise<void>; sleeps: number[] } {
        let at = new Date($NOW).getTime();
        const sleeps: number[] = [];
        return {
            now: () => new Date(at),
            sleep: async (ms: number) => {
                sleeps.push(ms);
                at += ms;
            },
            sleeps,
        };
    }

    it("start resolves to a build in progress before $READ_PHASE", async () => {
        const c = clock();
        const { fetchFn, calls } = fake([
            [200, { ids: ["site:2"] }],
            [200, { builds: [{ id: "site:2", buildStatus: "IN_PROGRESS", currentPhase: "$BEFORE_READ", phases: [{ phaseStatus: "SUCCEEDED" }, {}] }] }],
        ]);
        expect("result", await new $NAME(env, fetchFn, c.now, c.sleep).start(), { started: "false", build_id: "site:2" });
        expect("number of requests", calls.length, 2);
        expect("sleeps", c.sleeps, []);
    });

    it("start waits for a build in $READ_PHASE to end, then starts one", async () => {
        const c = clock();
        const { fetchFn, calls } = fake([
            [200, { ids: ["site:2"] }],
            [200, { builds: [{ id: "site:2", buildStatus: "IN_PROGRESS", currentPhase: "$READ_PHASE" }] }],
            [200, { ids: ["site:2"] }],
            [200, { builds: [{ id: "site:2", buildStatus: "SUCCEEDED", currentPhase: "COMPLETED" }] }],
            [200, { build: { id: "site:3", buildStatus: "IN_PROGRESS" } }],
        ]);
        expect("result", await new $NAME(env, fetchFn, c.now, c.sleep).start(), { started: "true", build_id: "site:3" });
        expect("targets", calls.map((call) => call.headers["x-amz-target"]), [
            "CodeBuild_20161006.ListBuildsForProject",
            "CodeBuild_20161006.BatchGetBuilds",
            "CodeBuild_20161006.ListBuildsForProject",
            "CodeBuild_20161006.BatchGetBuilds",
            "CodeBuild_20161006.StartBuild",
        ]);
        expect("sleeps", c.sleeps, [10000]);
    });

    it("start resolves to a build another caller started while it waited", async () => {
        const c = clock();
        const { fetchFn, calls } = fake([
            [200, { ids: ["site:2"] }],
            [200, { builds: [{ id: "site:2", buildStatus: "IN_PROGRESS", currentPhase: "FINALIZING" }] }],
            [200, { ids: ["site:3", "site:2"] }],
            [200, { builds: [{ id: "site:3", buildStatus: "IN_PROGRESS", currentPhase: "QUEUED" }, { id: "site:2", buildStatus: "SUCCEEDED" }] }],
        ]);
        expect("result", await new $NAME(env, fetchFn, c.now, c.sleep).start(), { started: "false", build_id: "site:3" });
        expect("number of requests", calls.length, 4);
        expect("sleeps", c.sleeps, [10000]);
    });

    it("start checks again when the concurrent build limit refuses a build", async () => {
        const c = clock();
        const { fetchFn, calls } = fake([
            [200, { ids: [] }],
            [400, { __type: "com.amazonaws.codebuild#AccountLimitExceededException", message: "Cannot have more than 1 builds in queue" }],
            [200, { ids: ["site:1"] }],
            [200, { builds: [{ id: "site:1", buildStatus: "IN_PROGRESS", currentPhase: "PROVISIONING" }] }],
        ]);
        expect("result", await new $NAME(env, fetchFn, c.now, c.sleep).start(), { started: "false", build_id: "site:1" });
        expect("number of requests", calls.length, 4);
        expect("sleeps", c.sleeps, [10000]);
    });

    it("start waits for a build with a failed phase, as it won't read the data", async () => {
        const c = clock();
        const failed = { id: "site:2", buildStatus: "IN_PROGRESS", currentPhase: "QUEUED", phases: [{ phaseStatus: "SUCCEEDED" }, { phaseStatus: "CLIENT_ERROR" }] };
        const { fetchFn } = fake([
            [200, { ids: ["site:2"] }],
            [200, { builds: [failed] }],
            [200, { ids: ["site:2"] }],
            [200, { builds: [{ ...failed, buildStatus: "FAILED" }] }],
            [200, { build: { id: "site:3" } }],
        ]);
        expect("result", await new $NAME(env, fetchFn, c.now, c.sleep).start(), { started: "true", build_id: "site:3" });
        expect("sleeps", c.sleeps, [10000]);
    });

    it("start rejects after waiting $WAIT seconds", async () => {
        const c = clock();
        let requests = 0;
        const fetchFn = (async (_url: string | URL | Request, init?: RequestInit) => {
            requests++;
            const target = ((init?.headers ?? {}) as Record<string, string>)["x-amz-target"];
            const body = target === "CodeBuild_20161006.ListBuildsForProject" ? { ids: ["site:2"] } : { builds: [{ id: "site:2", buildStatus: "IN_PROGRESS", currentPhase: "FINALIZING" }] };
            return new Response(JSON.stringify(body), { status: 200 });
        }) as typeof fetch;
        const message = await rejection(new $NAME(env, fetchFn, c.now, c.sleep).start());
        expect("rejection", message, "$NAME: no build of " + $PROJECT_NAME + " is sure to read the data after waiting $WAIT seconds: build site:2 is in phase FINALIZING, at or past $READ_PHASE");
        expect("time slept", c.sleeps.reduce((sum, ms) => sum + ms, 0), $WAIT * 1000);
        expect("number of requests", requests, 2 * (c.sleeps.length + 1));
    });
`
