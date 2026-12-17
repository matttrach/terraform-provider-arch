// Copyright matttrach 2026

package ts_ast

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// dynamoDBAuthorization signs a DynamoDB API request (Signature Version 4, with the headers the
// aws_dynamodb_repository adapter sends) and returns its Authorization header. It gives the
// generated spec a known answer computed apart from the code it tests.
func dynamoDBAuthorization(creds presignCredentials, host, target, body string, now time.Time) string {
	return awsJSONAuthorization(creds, "dynamodb", "application/x-amz-json-1.0", host, target, body, now)
}

// awsJSONAuthorization signs a POST to / of an AWS JSON API (Signature Version 4, with the
// content-type, host, x-amz-date, x-amz-target and x-amz-security-token headers) for service and
// returns its Authorization header.
func awsJSONAuthorization(creds presignCredentials, service, contentType, host, target, body string, now time.Time) string {
	amzDate := now.UTC().Format("20060102T150405Z")
	day := amzDate[:8]
	headers := map[string]string{
		"content-type": contentType,
		"host":         host,
		"x-amz-date":   amzDate,
		"x-amz-target": target,
	}
	if creds.SessionToken != "" {
		headers["x-amz-security-token"] = creds.SessionToken
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	var canonicalHeaders strings.Builder
	for _, name := range names {
		canonicalHeaders.WriteString(name + ":" + headers[name] + "\n")
	}
	signedHeaders := strings.Join(names, ";")
	canonical := strings.Join([]string{"POST", "/", "", canonicalHeaders.String(), signedHeaders, sha256Hex(body)}, "\n")
	scope := day + "/" + creds.Region + "/" + service + "/aws4_request"
	stringToSign := strings.Join([]string{"AWS4-HMAC-SHA256", amzDate, scope, sha256Hex(canonical)}, "\n")
	key := hmacSHA256([]byte("AWS4"+creds.SecretAccessKey), day)
	for _, part := range []string{creds.Region, service, "aws4_request"} {
		key = hmacSHA256(key, part)
	}
	return "AWS4-HMAC-SHA256 Credential=" + creds.AccessKeyID + "/" + scope + ", SignedHeaders=" + signedHeaders +
		", Signature=" + hex.EncodeToString(hmacSHA256(key, stringToSign))
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func dynamoDBRepositoryClass(adapter ir.Adapter, base string, config, env map[string]string) string {
	// $KEY_NAME comes before $KEY: at the same position, the earlier pair wins.
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$TABLE", env["table"],
		"$BASE", base,
		"$TYPE", adapter.Type,
		"$PORT", adapter.Domain+"."+adapter.Port,
		"$KEY_NAME", config["key"],
		"$KEY", jsonString(config["key"]),
	).Replace(dynamoDBRepositoryClassTS)
}

const dynamoDBSpecTable = "photos-test"

func dynamoDBRepositorySpec(adapter ir.Adapter, config, env map[string]string) string {
	key := config["key"]
	putBody := `{"TableName":` + jsonString(dynamoDBSpecTable) + `,"Item":{` + jsonString(key) + `:{"S":"p1"},"title":{"S":"Horned lark"}}}`
	host := "dynamodb." + presignSpecCreds.Region + ".amazonaws.com"
	want := dynamoDBAuthorization(presignSpecCreds, host, "DynamoDB_20120810.PutItem", putBody, presignSpecNow)
	// $TABLE_NAME comes before $TABLE, and $KEY_NAME before $KEY: at the same position, the earlier
	// pair wins.
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$TABLE_NAME", jsonString(dynamoDBSpecTable),
		"$TABLE", env["table"],
		"$NOW", jsonString(presignSpecNow.Format("2006-01-02T15:04:05.000Z")),
		"$AMZ_DATE", jsonString(presignSpecNow.Format("20060102T150405Z")),
		"$REGION", jsonString(presignSpecCreds.Region),
		"$ACCESS_KEY_ID", jsonString(presignSpecCreds.AccessKeyID),
		"$SECRET_ACCESS_KEY", jsonString(presignSpecCreds.SecretAccessKey),
		"$SESSION_TOKEN", jsonString(presignSpecCreds.SessionToken),
		"$PUT_BODY", jsonString(putBody),
		"$AUTHORIZATION", jsonString(want),
		"$KEY_NAME", key,
		"$KEY", jsonString(key),
	).Replace(dynamoDBRepositorySpecTS)
}

// dynamoDBRepositoryClassTS is the aws_dynamodb_repository adapter. Its placeholders are
// identifiers, attribute names and JSON literals, which the kind's settings checks guarantee.
const dynamoDBRepositoryClassTS = `/**
 * $NAME is the $TYPE adapter for $PORT, of the aws_dynamodb_repository kind. It stores items, maps
 * of strings, in the DynamoDB table named in the $TABLE environment variable, whose hash key is
 * the string attribute $KEY_NAME. It calls the DynamoDB API with fetch, signed with the AWS
 * credentials and region of the environment (AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY,
 * AWS_SESSION_TOKEN and AWS_REGION, which AWS Lambda sets, or the container credentials endpoint,
 * which CodeBuild and ECS set); AWS_ENDPOINT_URL_DYNAMODB overrides the endpoint.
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

    /** put writes item, replacing any item with the same key. It rejects an item without a key. */
    override async put(item: Record<string, string>): Promise<void> {
        const id = item[$KEY];
        if (id === undefined || id === "") {
            throw new Error("$NAME: the item has no " + $KEY + " attribute");
        }
        const encoded: Record<string, { S: string }> = {};
        for (const [name, value] of Object.entries(item)) {
            encoded[name] = { S: value };
        }
        await this.#call("PutItem", { TableName: this.#require("$TABLE"), Item: encoded });
    }

    /** get resolves to the item whose key is id, or to undefined. */
    override async get(id: string): Promise<Record<string, string> | undefined> {
        const out = await this.#call("GetItem", { TableName: this.#require("$TABLE"), Key: { [$KEY]: { S: id } }, ConsistentRead: true });
        const item = out["Item"];
        return item === undefined ? undefined : this.#decode(item as Record<string, Record<string, unknown>>);
    }

    /**
     * list resolves to every item of the table, scanning it page by page with strongly consistent
     * reads, so it includes every item written before it started.
     */
    override async list(): Promise<Record<string, string>[]> {
        const table = this.#require("$TABLE");
        const items: Record<string, string>[] = [];
        let start: unknown = undefined;
        do {
            const input: Record<string, unknown> = { TableName: table, ConsistentRead: true };
            if (start !== undefined) {
                input["ExclusiveStartKey"] = start;
            }
            const out = await this.#call("Scan", input);
            for (const item of (out["Items"] ?? []) as Record<string, Record<string, unknown>>[]) {
                items.push(this.#decode(item));
            }
            start = out["LastEvaluatedKey"];
        } while (start !== undefined);
        return items;
    }

    /** decode reads strings and numbers as they are, and other attribute values as JSON. */
    #decode(item: Record<string, Record<string, unknown>>): Record<string, string> {
        const decoded: Record<string, string> = {};
        for (const [name, value] of Object.entries(item)) {
            const s = value["S"] ?? value["N"];
            decoded[name] = typeof s === "string" ? s : JSON.stringify(value);
        }
        return decoded;
    }

    /** call sends a signed request for a DynamoDB operation and resolves to its parsed response. */
    async #call(operation: string, input: Record<string, unknown>): Promise<Record<string, unknown>> {
        const region = this.#require("AWS_REGION");
        const { accessKeyId, secretAccessKey, sessionToken } = await this.#credentials();
        const endpoint = this.#env["AWS_ENDPOINT_URL_DYNAMODB"];
        const url = new URL(endpoint !== undefined && endpoint !== "" ? endpoint : "https://dynamodb." + region + ".amazonaws.com/");
        const body = JSON.stringify(input);
        const amzDate = this.#now().toISOString().slice(0, 19).replace(/[-:]/g, "") + "Z";
        const day = amzDate.slice(0, 8);
        const headers: Record<string, string> = {
            "content-type": "application/x-amz-json-1.0",
            host: url.host,
            "x-amz-date": amzDate,
            "x-amz-target": "DynamoDB_20120810." + operation,
        };
        if (sessionToken !== undefined && sessionToken !== "") {
            headers["x-amz-security-token"] = sessionToken;
        }
        const names = Object.keys(headers).sort();
        const signedHeaders = names.join(";");
        const canonicalHeaders = names.map((name) => name + ":" + headers[name] + "\n").join("");
        const canonical = ["POST", url.pathname, "", canonicalHeaders, signedHeaders, createHash("sha256").update(body).digest("hex")].join("\n");
        const scope = day + "/" + region + "/dynamodb/aws4_request";
        const stringToSign = ["AWS4-HMAC-SHA256", amzDate, scope, createHash("sha256").update(canonical).digest("hex")].join("\n");
        let key = createHmac("sha256", "AWS4" + secretAccessKey).update(day).digest();
        for (const part of [region, "dynamodb", "aws4_request"]) {
            key = createHmac("sha256", key).update(part).digest();
        }
        const signature = createHmac("sha256", key).update(stringToSign).digest("hex");
        const sent: Record<string, string> = { ...headers };
        delete sent["host"];
        sent["authorization"] = "AWS4-HMAC-SHA256 Credential=" + accessKeyId + "/" + scope + ", SignedHeaders=" + signedHeaders + ", Signature=" + signature;
        const response = await this.#fetch(url, { method: "POST", headers: sent, body });
        const text = await response.text();
        if (!response.ok) {
            throw new Error("$NAME: DynamoDB " + operation + " failed with " + response.status + ": " + text);
        }
        return (text === "" ? {} : JSON.parse(text)) as Record<string, unknown>;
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

// dynamoDBRepositorySpecTS checks the adapter against a fake fetch, and its signature against one
// computed in Go for the same request.
const dynamoDBRepositorySpecTS = `describe("$NAME", () => {
    const env = {
        $TABLE: $TABLE_NAME,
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

    it("put signs a PutItem request", async () => {
        const { fetchFn, calls } = fake([[200, {}]]);
        await new $NAME(env, fetchFn, now).put({ $KEY: "p1", title: "Horned lark" });
        const call = calls[0];
        if (calls.length !== 1 || call === undefined) {
            throw new Error("expected one request, got " + calls.length);
        }
        if (call.url !== "https://dynamodb." + $REGION + ".amazonaws.com/") {
            throw new Error("unexpected URL " + call.url);
        }
        if (call.raw !== $PUT_BODY) {
            throw new Error("unexpected body " + call.raw);
        }
        const want: Record<string, string> = {
            "content-type": "application/x-amz-json-1.0",
            "x-amz-date": $AMZ_DATE,
            "x-amz-target": "DynamoDB_20120810.PutItem",
            "x-amz-security-token": $SESSION_TOKEN,
            authorization: $AUTHORIZATION,
        };
        for (const [name, value] of Object.entries(want)) {
            if (call.headers[name] !== value) {
                throw new Error("unexpected " + name + " header " + call.headers[name] + ", want " + value);
            }
        }
    });

    it("put rejects an item without a key", async () => {
        const { fetchFn, calls } = fake([]);
        const message = await rejection(new $NAME(env, fetchFn, now).put({ title: "Horned lark" }));
        if (message !== "$NAME: the item has no " + $KEY + " attribute" || calls.length !== 0) {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("get reads the item, with numbers as they are and other values as JSON", async () => {
        const { fetchFn, calls } = fake([[200, { Item: { $KEY: { S: "p1" }, views: { N: "3" }, tags: { SS: ["a"] } } }]]);
        const item = await new $NAME(env, fetchFn, now).get("p1");
        if (JSON.stringify(item) !== JSON.stringify({ $KEY: "p1", views: "3", tags: "{\"SS\":[\"a\"]}" })) {
            throw new Error("unexpected item " + JSON.stringify(item));
        }
        const body = calls[0]?.body;
        if (JSON.stringify(body) !== JSON.stringify({ TableName: $TABLE_NAME, Key: { $KEY: { S: "p1" } }, ConsistentRead: true })) {
            throw new Error("unexpected request " + JSON.stringify(body));
        }
        if (calls[0]?.headers["x-amz-target"] !== "DynamoDB_20120810.GetItem") {
            throw new Error("unexpected target " + calls[0]?.headers["x-amz-target"]);
        }
    });

    it("get resolves to undefined when there is no such item", async () => {
        const { fetchFn } = fake([[200, {}]]);
        const item = await new $NAME(env, fetchFn, now).get("p2");
        if (item !== undefined) {
            throw new Error("unexpected item " + JSON.stringify(item));
        }
    });

    it("list scans every page", async () => {
        const { fetchFn, calls } = fake([
            [200, { Items: [{ $KEY: { S: "a" } }], LastEvaluatedKey: { $KEY: { S: "a" } } }],
            [200, { Items: [{ $KEY: { S: "b" } }] }],
        ]);
        const items = await new $NAME(env, fetchFn, now).list();
        if (JSON.stringify(items) !== JSON.stringify([{ $KEY: "a" }, { $KEY: "b" }])) {
            throw new Error("unexpected items " + JSON.stringify(items));
        }
        if (JSON.stringify(calls.map((c) => c.body)) !== JSON.stringify([{ TableName: $TABLE_NAME, ConsistentRead: true }, { TableName: $TABLE_NAME, ConsistentRead: true, ExclusiveStartKey: { $KEY: { S: "a" } } }])) {
            throw new Error("unexpected requests " + JSON.stringify(calls.map((c) => c.body)));
        }
    });

    it("rejects when DynamoDB responds with an error", async () => {
        const { fetchFn } = fake([[400, { message: "Requested resource not found" }]]);
        const message = await rejection(new $NAME(env, fetchFn, now).get("p1"));
        if (!message.startsWith("$NAME: DynamoDB GetItem failed with 400: ") || !message.includes("Requested resource not found")) {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("calls AWS_ENDPOINT_URL_DYNAMODB when it is set", async () => {
        const { fetchFn, calls } = fake([[200, {}]]);
        await new $NAME({ ...env, AWS_ENDPOINT_URL_DYNAMODB: "http://127.0.0.1:8000" }, fetchFn, now).get("p1");
        if (calls[0]?.url !== "http://127.0.0.1:8000/") {
            throw new Error("unexpected URL " + calls[0]?.url);
        }
    });

    it("rejects when $TABLE is not set", async () => {
        const { $TABLE: _, ...unset } = env;
        const { fetchFn } = fake([]);
        const message = await rejection(new $NAME(unset, fetchFn, now).list());
        if (message !== "$NAME: the environment variable $TABLE is not set") {
            throw new Error("unexpected rejection " + message);
        }
    });

    function operation(e: Readonly<Record<string, string | undefined>>, fetchFn: typeof fetch): () => Promise<unknown> {
        const adapter = new $NAME(e, fetchFn, now);
        return () => adapter.get("p1");
    }
` + awsCredentialsSpecTS + `});
`
