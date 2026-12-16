// Copyright matttrach 2026

package ts_ast

import (
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

func s3PresignedUploadClass(adapter ir.Adapter, base string, config, env map[string]string) string {
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$BASE", base,
		"$TYPE", adapter.Type,
		"$PORT", adapter.Domain+"."+adapter.Port,
		"$SIGNER_URL", env["signer_url"],
		"$TIMEOUT", config["timeout_ms"],
	).Replace(s3PresignedUploadClassTS)
}

func s3PresignedUploadSpec(adapter ir.Adapter, config, env map[string]string) string {
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$SIGNER_URL", env["signer_url"],
		"$TIMEOUT", config["timeout_ms"],
	).Replace(s3PresignedUploadSpecTS)
}

// s3PresignedUploadClassTS is the aws_s3_presigned_upload adapter. It asks a signer, such as a
// lambda_http entry serving a use case whose outputs are an aws_s3_presign adapter's url and
// fields, for a presigned POST, then posts the file to S3 with it. It imports nothing, so it runs
// in browsers. Its placeholders are identifiers and a whole number, which the kind's settings
// check guarantees.
const s3PresignedUploadClassTS = `/**
 * $NAME is the $TYPE adapter for $PORT, of the aws_s3_presigned_upload kind. It uploads a file
 * to Amazon S3 in two steps: it asks the signer at the URL in the $SIGNER_URL environment variable
 * for a presigned POST, with the caller's bearer token, then posts the file to S3 with the form's
 * fields. The file is read from a URL, such as a blob: URL of a file the user picked. A send
 * aborts after $TIMEOUT ms. It runs in browsers, given the environment.
 */
export class $NAME extends $BASE {
    /** environment names the environment variables $NAME reads. */
    static readonly environment: readonly string[] = ["$SIGNER_URL"];

    readonly #env: Readonly<Record<string, string | undefined>>;
    readonly #fetch: typeof fetch;

    constructor(env: Readonly<Record<string, string | undefined>> = process.env, fetchFn: typeof fetch = fetch) {
        super();
        this.#env = env;
        // A browser's fetch throws "Illegal invocation" when called as a method, as this.#fetch(...) is.
        this.#fetch = (...args: Parameters<typeof fetch>) => fetchFn(...args);
    }

    /**
     * send uploads the file at fileUrl to S3 as fileName, of type contentType, and resolves to its
     * key, or to undefined when the signer refuses the token (401). It rejects when the signer
     * refuses the file, with the signer's message, and when S3 refuses the form, with S3's code and
     * message.
     */
    override async send(token: string, fileName: string, contentType: string, fileUrl: string): Promise<string | undefined> {
        const signerUrl = this.#env["$SIGNER_URL"];
        if (signerUrl === undefined || signerUrl === "") {
            throw new Error("$NAME: the environment variable $SIGNER_URL is not set");
        }
        const signal = AbortSignal.timeout($TIMEOUT);
        try {
            const signed = await this.#sign(signerUrl, token, fileName, contentType, signal);
            if (signed === undefined) {
                return undefined;
            }
            const file = await this.#read(fileUrl, fileName, signal);
            await this.#post(signed.url, signed.fields, file, fileName, signal);
            return signed.fields["key"];
        } catch (error) {
            if (error instanceof Error && error.name === "TimeoutError") {
                throw new Error("$NAME: the upload of " + fileName + " timed out after $TIMEOUT ms");
            }
            throw error;
        }
    }

    // #sign asks the signer for a presigned POST, and resolves to its URL and fields, or to
    // undefined on a 401.
    async #sign(signerUrl: string, token: string, fileName: string, contentType: string, signal: AbortSignal): Promise<{ url: string; fields: Record<string, string> } | undefined> {
        const response = await this.#fetch(signerUrl, {
            method: "POST",
            headers: { authorization: "Bearer " + token, "content-type": "application/json" },
            body: JSON.stringify({ file_name: fileName, content_type: contentType }),
            signal,
        });
        if (response.status === 401) {
            return undefined;
        }
        const value = $NAME.#object(await response.text());
        if (!response.ok) {
            const message = typeof value["message"] === "string" ? value["message"] : "";
            if (response.status === 400) {
                throw new Error("$NAME: the signer refused " + fileName + (message === "" ? "" : ": " + message));
            }
            const kind = typeof value["kind"] === "string" ? " " + value["kind"] : "";
            throw new Error("$NAME: the signer responded " + response.status + kind + (message === "" ? "" : ": " + message));
        }
        const url = value["url"];
        const fields = value["fields"];
        if (typeof url !== "string" || url === "" || typeof fields !== "object" || fields === null || Array.isArray(fields)) {
            throw new Error("$NAME: the signer's answer has no url or fields");
        }
        const strings: Record<string, string> = {};
        for (const [name, field] of Object.entries(fields)) {
            if (typeof field !== "string") {
                throw new Error("$NAME: the signer's field " + name + " is not a string");
            }
            strings[name] = field;
        }
        if (strings["key"] === undefined || strings["key"] === "") {
            throw new Error("$NAME: the signer's fields have no key");
        }
        return { url, fields: strings };
    }

    // #read resolves to the file at fileUrl.
    async #read(fileUrl: string, fileName: string, signal: AbortSignal): Promise<Blob> {
        let response: Response;
        try {
            response = await this.#fetch(fileUrl, { signal });
        } catch (error) {
            if (error instanceof Error && error.name === "TimeoutError") {
                throw error;
            }
            throw new Error("$NAME: can't read " + fileName + ": " + (error instanceof Error ? error.message : String(error)));
        }
        if (!response.ok) {
            throw new Error("$NAME: can't read " + fileName + ": it responded " + response.status);
        }
        return response.blob();
    }

    // #post posts the form to S3: the fields first and the file last, as S3 requires.
    async #post(url: string, fields: Record<string, string>, file: Blob, fileName: string, signal: AbortSignal): Promise<void> {
        const form = new FormData();
        for (const [name, value] of Object.entries(fields)) {
            form.append(name, value);
        }
        form.append("file", file, fileName);
        const response = await this.#fetch(url, { method: "POST", body: form, signal });
        if (response.status === 204 || response.status === 201) {
            return;
        }
        const text = await response.text();
        const code = /<Code>([^<]*)<\/Code>/.exec(text)?.[1] ?? "";
        const message = /<Message>([^<]*)<\/Message>/.exec(text)?.[1] ?? "";
        throw new Error("$NAME: S3 responded " + response.status + (code === "" ? "" : " " + code) + (message === "" ? "" : ": " + message));
    }

    // #object parses text as a JSON object, or answers an empty one.
    static #object(text: string): Record<string, unknown> {
        try {
            const value: unknown = JSON.parse(text);
            if (typeof value === "object" && value !== null && !Array.isArray(value)) {
                return value as Record<string, unknown>;
            }
        } catch {
            // Not JSON.
        }
        return {};
    }
}
`

// s3PresignedUploadSpecTS tests the adapter against a fake fetch that plays the signer and S3. It
// reads real blob: URLs, which Node 24's fetch supports, so the file takes the browser's path.
const s3PresignedUploadSpecTS = `describe("$NAME", () => {
    const env = { $SIGNER_URL: "https://signer.example.test/" };
    const bucket = "https://originals.example.test/";
    const fields = {
        key: "uploads/1700000000000-horned-lark.jpg",
        "Content-Type": "image/jpeg",
        Policy: "cG9saWN5",
        "X-Amz-Signature": "abc123",
    };
    const jpeg = new Uint8Array([0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0xff, 0xd9]);

    type Recorded = { url: string; init: RequestInit | undefined };

    // fake answers each request to the signer or S3 with the next response, reads blob: URLs for
    // real, and records every request.
    function fake(...responses: Response[]) {
        const requests: Recorded[] = [];
        const fetchFn = async function (this: unknown, input: string | URL | Request, init?: RequestInit): Promise<Response> {
            if (this !== undefined) {
                throw new Error("fetch was called as a method, which a browser's fetch refuses");
            }
            const url = String(input);
            requests.push({ url, init });
            if (url.startsWith("blob:")) {
                return fetch(url);
            }
            const response = responses.shift();
            if (response === undefined) {
                throw new Error("unexpected request to " + url);
            }
            return response;
        };
        return { requests, fetchFn };
    }

    function signed(): Response {
        return new Response(JSON.stringify({ url: bucket, fields }), { status: 200, headers: { "content-type": "application/json" } });
    }

    // withFile runs body with a blob: URL of a small JPEG, and revokes it after.
    async function withFile<T>(body: (fileUrl: string) => Promise<T>): Promise<T> {
        const fileUrl = URL.createObjectURL(new Blob([jpeg], { type: "image/jpeg" }));
        try {
            return await body(fileUrl);
        } finally {
            URL.revokeObjectURL(fileUrl);
        }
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

    it("send asks the signer, posts the fields and then the file to S3, and resolves to the key", async () => {
        const { requests, fetchFn } = fake(signed(), new Response(null, { status: 204 }));
        const key = await withFile((fileUrl) => new $NAME(env, fetchFn).send("token-1", "horned-lark.jpg", "image/jpeg", fileUrl));
        if (key !== fields.key) {
            throw new Error("unexpected key " + key);
        }
        const [sign, read, post] = requests;
        const signHeaders = new Headers(sign?.init?.headers);
        if (sign?.url !== env.$SIGNER_URL || sign.init?.method !== "POST" ||
            signHeaders.get("authorization") !== "Bearer token-1" || signHeaders.get("content-type") !== "application/json" ||
            sign.init.body !== JSON.stringify({ file_name: "horned-lark.jpg", content_type: "image/jpeg" })) {
            throw new Error("unexpected signer request " + JSON.stringify(sign));
        }
        if (!read?.url.startsWith("blob:")) {
            throw new Error("expected the file to be read from its blob: URL, got " + JSON.stringify(read));
        }
        if (post?.url !== bucket || post.init?.method !== "POST" || !(post.init.body instanceof FormData)) {
            throw new Error("unexpected S3 request " + JSON.stringify(post));
        }
        if (new Headers(post.init.headers).has("authorization")) {
            throw new Error("expected no authorization header on the S3 request");
        }
        const form = post.init.body;
        const names = [...form.keys()];
        if (JSON.stringify(names) !== JSON.stringify([...Object.keys(fields), "file"])) {
            throw new Error("expected the fields first and the file last, got " + JSON.stringify(names));
        }
        for (const [name, value] of Object.entries(fields)) {
            if (form.get(name) !== value) {
                throw new Error("unexpected field " + name + ": " + String(form.get(name)));
            }
        }
        const file = form.get("file");
        if (!(file instanceof File) || file.name !== "horned-lark.jpg" ||
            JSON.stringify([...new Uint8Array(await file.arrayBuffer())]) !== JSON.stringify([...jpeg])) {
            throw new Error("unexpected file " + String(file));
        }
        for (const request of requests) {
            if (!(request.init?.signal instanceof AbortSignal)) {
                throw new Error("expected every request to abort after the timeout: " + request.url);
            }
        }
    });

    it("send resolves to the key when S3 answers 201", async () => {
        const { fetchFn } = fake(signed(), new Response("<PostResponse><Key>k</Key></PostResponse>", { status: 201 }));
        const key = await withFile((fileUrl) => new $NAME(env, fetchFn).send("t", "horned-lark.jpg", "image/jpeg", fileUrl));
        if (key !== fields.key) {
            throw new Error("unexpected key " + key);
        }
    });

    it("send resolves to undefined when the signer refuses the token", async () => {
        const body = JSON.stringify({ kind: "unauthorized", message: "the request needs a valid bearer token" });
        const { requests, fetchFn } = fake(new Response(body, { status: 401 }));
        const key = await withFile((fileUrl) => new $NAME(env, fetchFn).send("expired", "horned-lark.jpg", "image/jpeg", fileUrl));
        if (key !== undefined || requests.length !== 1) {
            throw new Error("expected undefined and no other request, got " + key + " after " + JSON.stringify(requests));
        }
    });

    it("send rejects with the signer's message when it refuses the file", async () => {
        const body = JSON.stringify({ kind: "invalid_input", message: "jpeg_only: content_type == 'image/jpeg'" });
        const { requests, fetchFn } = fake(new Response(body, { status: 400 }));
        const message = await withFile((fileUrl) => rejection(new $NAME(env, fetchFn).send("t", "horned-lark.png", "image/png", fileUrl)));
        if (message !== "$NAME: the signer refused horned-lark.png: jpeg_only: content_type == 'image/jpeg'" || requests.length !== 1) {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("send rejects on another status from the signer", async () => {
        const { fetchFn } = fake(new Response(JSON.stringify({ kind: "internal", message: "internal error" }), { status: 500 }));
        const message = await withFile((fileUrl) => rejection(new $NAME(env, fetchFn).send("t", "horned-lark.jpg", "image/jpeg", fileUrl)));
        if (message !== "$NAME: the signer responded 500 internal: internal error") {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("send rejects an answer without a key", async () => {
        const { fetchFn } = fake(new Response(JSON.stringify({ url: bucket, fields: { Policy: "p" } })));
        const message = await withFile((fileUrl) => rejection(new $NAME(env, fetchFn).send("t", "horned-lark.jpg", "image/jpeg", fileUrl)));
        if (message !== "$NAME: the signer's fields have no key") {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("send rejects with S3's code and message", async () => {
        const xml = "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<Error><Code>AccessDenied</Code>" +
            "<Message>Invalid according to Policy: Policy Condition failed</Message><RequestId>1</RequestId></Error>";
        const { fetchFn } = fake(signed(), new Response(xml, { status: 403 }));
        const message = await withFile((fileUrl) => rejection(new $NAME(env, fetchFn).send("t", "horned-lark.jpg", "image/jpeg", fileUrl)));
        if (message !== "$NAME: S3 responded 403 AccessDenied: Invalid according to Policy: Policy Condition failed") {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("send rejects when it can't read the file", async () => {
        const { requests, fetchFn } = fake(signed());
        const fileUrl = URL.createObjectURL(new Blob([jpeg]));
        URL.revokeObjectURL(fileUrl);
        const message = await rejection(new $NAME(env, fetchFn).send("t", "horned-lark.jpg", "image/jpeg", fileUrl));
        if (!message.startsWith("$NAME: can't read horned-lark.jpg: ") || requests.length !== 2) {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("send rejects when it times out", async () => {
        const fetchFn = async (_input: string | URL | Request, init?: RequestInit): Promise<Response> => {
            if (!(init?.signal instanceof AbortSignal) || init.signal.aborted) {
                throw new Error("expected a live abort signal");
            }
            throw new DOMException("The operation was aborted due to timeout", "TimeoutError");
        };
        const message = await withFile((fileUrl) => rejection(new $NAME(env, fetchFn).send("t", "horned-lark.jpg", "image/jpeg", fileUrl)));
        if (message !== "$NAME: the upload of horned-lark.jpg timed out after $TIMEOUT ms") {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("send rejects when $SIGNER_URL is not set", async () => {
        const { requests, fetchFn } = fake();
        const message = await withFile((fileUrl) => rejection(new $NAME({}, fetchFn).send("t", "horned-lark.jpg", "image/jpeg", fileUrl)));
        if (message !== "$NAME: the environment variable $SIGNER_URL is not set" || requests.length !== 0) {
            throw new Error("unexpected rejection " + message);
        }
    });
});
`
