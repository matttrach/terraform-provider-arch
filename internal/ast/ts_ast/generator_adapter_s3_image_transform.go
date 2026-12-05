// Copyright matttrach 2026

package ts_ast

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/kinds"
)

// s3ImageVariants renders a variants setting as a TypeScript array of [name, width] pairs, such
// as [["thumb",400],["full",2400]].
func s3ImageVariants(setting string) string {
	pairs := make([]string, 0, 4)
	for _, v := range kinds.Variants(setting) {
		pairs = append(pairs, "["+jsonString(v.Name)+","+strconv.Itoa(v.Width)+"]")
	}
	return "[" + strings.Join(pairs, ",") + "]"
}

func s3ImageTransformClass(adapter ir.Adapter, base string, config, env map[string]string) string {
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$BASE", base,
		"$TYPE", adapter.Type,
		"$PORT", adapter.Domain+"."+adapter.Port,
		"$DEST_VAR", env["bucket"],
		"$VARIANTS", s3ImageVariants(config["variants"]),
		"$QUALITY", config["quality"],
		"$PREFIX", jsonString(config["key_prefix"]),
		"$FALLBACK", jsonString(config["fallback_slug"]),
	).Replace(s3ImageTransformClassTS)
}

const (
	s3TransformSpecDest    = "images-test"
	s3TransformSpecPhotoID = "a1b2c3d4e5f6"
	s3TransformSpecSlug    = "horned-lark"
)

// s3TransformSpecBody is the WebP the spec's fake resize makes of a width at a quality.
func s3TransformSpecBody(width int, quality string) string {
	return fmt.Sprintf("webp:%d:%s", width, quality)
}

func s3ImageTransformSpec(adapter ir.Adapter, config, env map[string]string) string {
	variants := kinds.Variants(config["variants"])
	first := variants[0]
	sourceHost := s3MetadataSpecBucket + ".s3." + presignSpecCreds.Region + ".amazonaws.com"
	destHost := s3TransformSpecDest + ".s3." + presignSpecCreds.Region + ".amazonaws.com"
	putKey := config["key_prefix"] + s3TransformSpecSlug + "/" + s3TransformSpecPhotoID + "-" + first.Name + ".webp"
	body := s3TransformSpecBody(first.Width, config["quality"])
	sum := sha256.Sum256([]byte(body))
	bodyHash := hex.EncodeToString(sum[:])
	putHeaders := map[string]string{"content-type": "image/webp", "cache-control": "public, max-age=31536000, immutable"}
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$NOW", jsonString(presignSpecNow.Format("2006-01-02T15:04:05.000Z")),
		"$AMZ_DATE", jsonString(presignSpecNow.Format("20060102T150405Z")),
		"$REGION", jsonString(presignSpecCreds.Region),
		"$ACCESS_KEY_ID", jsonString(presignSpecCreds.AccessKeyID),
		"$SECRET_ACCESS_KEY", jsonString(presignSpecCreds.SecretAccessKey),
		"$SESSION_TOKEN", jsonString(presignSpecCreds.SessionToken),
		"$DEST_VAR", env["bucket"],
		"$DEST", jsonString(s3TransformSpecDest),
		"$SOURCE_BUCKET", jsonString(s3MetadataSpecBucket),
		"$SOURCE_KEY", jsonString(s3MetadataSpecKey),
		"$SOURCE_PATH", jsonString(s3MetadataSpecPath),
		"$GET_URL", jsonString("https://"+sourceHost+s3MetadataSpecPath),
		"$GET_AUTHORIZATION", jsonString(s3GetAuthorization(presignSpecCreds, sourceHost, s3MetadataSpecPath, presignSpecNow)),
		"$PUT_URL", jsonString("https://"+destHost+"/"+putKey),
		"$PUT_AUTHORIZATION", jsonString(s3Authorization(presignSpecCreds, "PUT", destHost, "/"+putKey, bodyHash, putHeaders, presignSpecNow)),
		"$PUT_SHA256", jsonString(bodyHash),
		"$KEY_PHOTO_ID", jsonString(photoID(s3MetadataSpecKey)),
		"$PHOTO_ID", jsonString(s3TransformSpecPhotoID),
		"$SLUG", jsonString(s3TransformSpecSlug),
		"$VARIANTS", s3ImageVariants(config["variants"]),
		"$QUALITY", config["quality"],
		"$PREFIX", jsonString(config["key_prefix"]),
		"$FALLBACK", jsonString(config["fallback_slug"]),
	).Replace(s3ImageTransformSpecTS)
}

// s3ImageTransformClassTS is the aws_s3_image_transform adapter. Its placeholders are identifiers,
// whole numbers, JSON string literals and an array of them, which the kind's settings checks
// guarantee.
const s3ImageTransformClassTS = `/**
 * $NAME is the $TYPE adapter for $PORT, of the aws_s3_image_transform kind. It resizes photos in
 * S3 into WebP variants with sharp, which strips their metadata, and puts them in the bucket in
 * the $DEST_VAR environment variable. It calls S3 with fetch, signed with the AWS credentials and
 * region of the environment (AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY, AWS_SESSION_TOKEN and
 * AWS_REGION, which AWS Lambda sets, or the container credentials endpoint, which CodeBuild and ECS
 * set); AWS_ENDPOINT_URL_S3 overrides the endpoint, with path-style URLs. sharp is loaded at run
 * time, so it must be installed beside the bundle.
 */
export class $NAME extends $BASE {
    readonly #env: Readonly<Record<string, string | undefined>>;
    readonly #fetch: typeof fetch;
    readonly #now: () => Date;
    readonly #resize: (input: Uint8Array, width: number, quality: number) => Promise<{ data: Uint8Array; width: number; height: number }>;

    constructor(
        env: Readonly<Record<string, string | undefined>> = process.env,
        fetchFn: typeof fetch = fetch,
        now: () => Date = () => new Date(),
        resize: (input: Uint8Array, width: number, quality: number) => Promise<{ data: Uint8Array; width: number; height: number }> = $NAME.#sharpResize,
    ) {
        super();
        this.#env = env;
        this.#fetch = fetchFn;
        this.#now = now;
        this.#resize = resize;
    }

    /**
     * transform gets the photo at key in bucket, puts a WebP of it for each variant, and resolves to
     * photo with each variant's key, width and height added. The keys use photo's photo_id and
     * species_slug, or fallbacks when they are missing or unsafe in a key.
     */
    override async transform(bucket: string, key: string, photo: Record<string, string>): Promise<Record<string, string>> {
        const destination = this.#require("$DEST_VAR");
        const givenId = photo["photo_id"] ?? "";
        const photoId = /^[A-Za-z0-9_-]{1,64}$/.test(givenId) ? givenId : createHash("sha1").update(key).digest("hex").slice(0, 12);
        const givenSlug = photo["species_slug"] ?? "";
        const slug = /^[a-z0-9]+(-[a-z0-9]+)*$/.test(givenSlug) && givenSlug.length <= 64 ? givenSlug : $FALLBACK;
        const original = await this.#send("GET", bucket, key, undefined);
        const result: Record<string, string> = { ...photo, photo_id: photoId, species_slug: slug };
        const variants: [string, number][] = $VARIANTS;
        for (const [variant, width] of variants) {
            const image = await this.#resize(original, width, $QUALITY);
            const variantKey = $PREFIX + slug + "/" + photoId + "-" + variant + ".webp";
            await this.#send("PUT", destination, variantKey, image.data);
            result[variant + "_key"] = variantKey;
            result[variant + "_width"] = String(image.width);
            result[variant + "_height"] = String(image.height);
        }
        return result;
    }

    /**
     * send sends a signed S3 request for the object at key in bucket, a GetObject without a body or
     * a PutObject of a WebP, and resolves to the response body.
     */
    async #send(method: "GET" | "PUT", bucket: string, key: string, body: Uint8Array | undefined): Promise<Uint8Array> {
        const region = this.#require("AWS_REGION");
        const { accessKeyId, secretAccessKey, sessionToken } = await this.#credentials();
        const endpoint = this.#env["AWS_ENDPOINT_URL_S3"];
        const path = "/" + key.split("/").map((part) => encodeURIComponent(part).replace(/[!'()*]/g, (c) => "%" + c.charCodeAt(0).toString(16).toUpperCase())).join("/");
        const url = endpoint !== undefined && endpoint !== ""
            ? new URL(endpoint.replace(/\/+$/, "") + "/" + bucket + path)
            : new URL("https://" + bucket + ".s3." + region + ".amazonaws.com" + path);
        const payload = new Uint8Array(body ?? []);
        const payloadHash = createHash("sha256").update(payload).digest("hex");
        const amzDate = this.#now().toISOString().slice(0, 19).replace(/[-:]/g, "") + "Z";
        const day = amzDate.slice(0, 8);
        const headers: Record<string, string> = {
            host: url.host,
            "x-amz-content-sha256": payloadHash,
            "x-amz-date": amzDate,
        };
        if (method === "PUT") {
            headers["content-type"] = "image/webp";
            headers["cache-control"] = "public, max-age=31536000, immutable";
        }
        if (sessionToken !== undefined && sessionToken !== "") {
            headers["x-amz-security-token"] = sessionToken;
        }
        const names = Object.keys(headers).sort();
        const signedHeaders = names.join(";");
        const canonicalHeaders = names.map((name) => name + ":" + headers[name] + "\n").join("");
        const canonical = [method, url.pathname, "", canonicalHeaders, signedHeaders, payloadHash].join("\n");
        const scope = day + "/" + region + "/s3/aws4_request";
        const stringToSign = ["AWS4-HMAC-SHA256", amzDate, scope, createHash("sha256").update(canonical).digest("hex")].join("\n");
        let signingKey = createHmac("sha256", "AWS4" + secretAccessKey).update(day).digest();
        for (const part of [region, "s3", "aws4_request"]) {
            signingKey = createHmac("sha256", signingKey).update(part).digest();
        }
        const signature = createHmac("sha256", signingKey).update(stringToSign).digest("hex");
        const sent: Record<string, string> = { ...headers };
        delete sent["host"];
        sent["authorization"] = "AWS4-HMAC-SHA256 Credential=" + accessKeyId + "/" + scope + ", SignedHeaders=" + signedHeaders + ", Signature=" + signature;
        const response = await this.#fetch(url, method === "GET" ? { method, headers: sent } : { method, headers: sent, body: payload });
        if (!response.ok) {
            throw new Error("$NAME: S3 " + (method === "GET" ? "GetObject" : "PutObject") + " of " + key + " failed with " + response.status + ": " + await response.text());
        }
        return new Uint8Array(await response.arrayBuffer());
    }
` + awsCredentialsTS + `
    #require(variable: string): string {
        const value = this.#env[variable];
        if (value === undefined || value === "") {
            throw new Error("$NAME: the environment variable " + variable + " is not set");
        }
        return value;
    }

    /**
     * sharpResize turns input upright from its EXIF orientation, shrinks it to width without
     * enlarging it, and encodes it as WebP at quality, with sharp, which drops its metadata.
     */
    static async #sharpResize(input: Uint8Array, width: number, quality: number): Promise<{ data: Uint8Array; width: number; height: number }> {
        type Pipeline = {
            rotate(): Pipeline;
            resize(options: { width: number; withoutEnlargement: boolean }): Pipeline;
            webp(options: { quality: number }): Pipeline;
            toBuffer(options: { resolveWithObject: true }): Promise<{ data: Uint8Array; info: { width: number; height: number } }>;
        };
        // sharp is named by a variable, so a bundler leaves out its native binaries, which are
        // installed beside the bundle instead.
        const name = "sharp";
        const sharp = ((await import(name)) as { default: (input: Uint8Array) => Pipeline }).default;
        const { data, info } = await sharp(input).rotate().resize({ width, withoutEnlargement: true }).webp({ quality }).toBuffer({ resolveWithObject: true });
        return { data, width: info.width, height: info.height };
    }
}
`

// s3ImageTransformSpecTS checks the adapter against a fake fetch and a fake resize, and its
// signatures against ones computed in Go for the same requests.
const s3ImageTransformSpecTS = `describe("$NAME", () => {
    const env = {
        AWS_REGION: $REGION,
        AWS_ACCESS_KEY_ID: $ACCESS_KEY_ID,
        AWS_SECRET_ACCESS_KEY: $SECRET_ACCESS_KEY,
        AWS_SESSION_TOKEN: $SESSION_TOKEN,
        $DEST_VAR: $DEST,
    };
    const now = () => new Date($NOW);
    const encoder = new TextEncoder();
    const decoder = new TextDecoder();
    const original = encoder.encode("original JPEG");
    const photo = { photo_id: $PHOTO_ID, species_slug: $SLUG, title: "Horned Lark" };
    const variants: [string, number][] = $VARIANTS;

    interface Call {
        url: string;
        method: string;
        headers: Record<string, string>;
        body: string;
    }

    // fake returns a fetch that records each request and responds to it with the original, or
    // with failStatus for the request numbered failAt.
    function fake(failAt = -1, failStatus = 403): { fetchFn: typeof fetch; calls: Call[] } {
        const calls: Call[] = [];
        const fetchFn = (async (url: string | URL | Request, init?: RequestInit) => {
            const body = init?.body instanceof Uint8Array ? decoder.decode(init.body) : "";
            calls.push({ url: String(url), method: String(init?.method), headers: (init?.headers ?? {}) as Record<string, string>, body });
            if (calls.length - 1 === failAt) {
                return new Response("<Error><Code>AccessDenied</Code></Error>", { status: failStatus });
            }
            return new Response(init?.method === "GET" ? original : "");
        }) as typeof fetch;
        return { fetchFn, calls };
    }

    // resizer returns a resize that records its calls and makes a 3000 by 2000 photo no wider than
    // the width asked for.
    function resizer(): { resize: (input: Uint8Array, width: number, quality: number) => Promise<{ data: Uint8Array; width: number; height: number }>; resizes: string[] } {
        const resizes: string[] = [];
        const resize = async (input: Uint8Array, width: number, quality: number) => {
            resizes.push(decoder.decode(input) + " " + width + " " + quality);
            const w = Math.min(width, 3000);
            return { data: encoder.encode("webp:" + width + ":" + quality), width: w, height: Math.round(w * 2 / 3) };
        };
        return { resize, resizes };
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

    it("transform signs the GetObject and PutObject requests", async () => {
        const { fetchFn, calls } = fake();
        await new $NAME(env, fetchFn, now, resizer().resize).transform($SOURCE_BUCKET, $SOURCE_KEY, photo);
        const [get, put] = calls;
        if (get === undefined || put === undefined) {
            throw new Error("expected a GetObject and a PutObject, got " + calls.length + " requests");
        }
        if (get.url !== $GET_URL || get.method !== "GET" || get.headers["authorization"] !== $GET_AUTHORIZATION) {
            throw new Error("unexpected GetObject " + JSON.stringify(get));
        }
        const want: Record<string, string> = {
            "x-amz-content-sha256": $PUT_SHA256,
            "x-amz-date": $AMZ_DATE,
            "x-amz-security-token": $SESSION_TOKEN,
            authorization: $PUT_AUTHORIZATION,
        };
        if (put.url !== $PUT_URL || put.method !== "PUT") {
            throw new Error("unexpected PutObject " + put.method + " " + put.url);
        }
        for (const [name, value] of Object.entries(want)) {
            if (put.headers[name] !== value) {
                throw new Error("unexpected " + name + " header " + put.headers[name] + ", want " + value);
            }
        }
    });

    it("transform puts each variant in the destination bucket as WebP", async () => {
        const { fetchFn, calls } = fake();
        await new $NAME(env, fetchFn, now, resizer().resize).transform($SOURCE_BUCKET, $SOURCE_KEY, photo);
        const puts = calls.slice(1);
        if (puts.length !== variants.length) {
            throw new Error("expected " + variants.length + " PutObject requests, got " + puts.length);
        }
        variants.forEach(([variant, width], i) => {
            const put = puts[i];
            const url = "https://" + $DEST + ".s3." + $REGION + ".amazonaws.com/" + $PREFIX + $SLUG + "/" + $PHOTO_ID + "-" + variant + ".webp";
            if (put === undefined || put.url !== url || put.method !== "PUT" || put.body !== "webp:" + width + ":" + $QUALITY ||
                put.headers["content-type"] !== "image/webp" || put.headers["cache-control"] !== "public, max-age=31536000, immutable") {
                throw new Error("unexpected PutObject " + JSON.stringify(put) + ", want " + url);
            }
        });
    });

    it("transform resizes the original to each variant's width at the quality", async () => {
        const { fetchFn } = fake();
        const { resize, resizes } = resizer();
        await new $NAME(env, fetchFn, now, resize).transform($SOURCE_BUCKET, $SOURCE_KEY, photo);
        const want = variants.map(([, width]) => "original JPEG " + width + " " + $QUALITY);
        if (JSON.stringify(resizes) !== JSON.stringify(want)) {
            throw new Error("unexpected resizes " + JSON.stringify(resizes) + ", want " + JSON.stringify(want));
        }
    });

    it("transform resolves to the photo with each variant's key and size", async () => {
        const { fetchFn } = fake();
        const got = await new $NAME(env, fetchFn, now, resizer().resize).transform($SOURCE_BUCKET, $SOURCE_KEY, photo);
        const want: Record<string, string> = { ...photo };
        for (const [variant, width] of variants) {
            const w = Math.min(width, 3000);
            want[variant + "_key"] = $PREFIX + $SLUG + "/" + $PHOTO_ID + "-" + variant + ".webp";
            want[variant + "_width"] = String(w);
            want[variant + "_height"] = String(Math.round(w * 2 / 3));
        }
        if (JSON.stringify(got) !== JSON.stringify(want)) {
            throw new Error("unexpected result " + JSON.stringify(got) + ", want " + JSON.stringify(want));
        }
    });

    it("transform falls back to a photo_id from the key and the fallback slug", async () => {
        const { fetchFn, calls } = fake();
        const got = await new $NAME(env, fetchFn, now, resizer().resize).transform($SOURCE_BUCKET, $SOURCE_KEY, {});
        const key = $PREFIX + $FALLBACK + "/" + $KEY_PHOTO_ID + "-" + (variants[0]?.[0] ?? "") + ".webp";
        if (got["photo_id"] !== $KEY_PHOTO_ID || got["species_slug"] !== $FALLBACK || !calls[1]?.url.endsWith("/" + key)) {
            throw new Error("unexpected result " + JSON.stringify(got) + " and request " + calls[1]?.url);
        }
    });

    it("transform replaces a species_slug or photo_id that is unsafe in a key", async () => {
        const { fetchFn, calls } = fake();
        const got = await new $NAME(env, fetchFn, now, resizer().resize).transform($SOURCE_BUCKET, $SOURCE_KEY, { photo_id: "../a b", species_slug: "../../Horned Lark" });
        if (got["photo_id"] !== $KEY_PHOTO_ID || got["species_slug"] !== $FALLBACK || calls.some((c) => c.url.includes(".."))) {
            throw new Error("unexpected result " + JSON.stringify(got) + " and requests " + JSON.stringify(calls.map((c) => c.url)));
        }
    });

    it("rejects when S3 GetObject fails", async () => {
        const { fetchFn, calls } = fake(0, 404);
        const message = await rejection(new $NAME(env, fetchFn, now, resizer().resize).transform($SOURCE_BUCKET, $SOURCE_KEY, photo));
        if (!message.startsWith("$NAME: S3 GetObject of " + $SOURCE_KEY + " failed with 404: ") || calls.length !== 1) {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("rejects when S3 PutObject fails", async () => {
        const { fetchFn } = fake(1);
        const message = await rejection(new $NAME(env, fetchFn, now, resizer().resize).transform($SOURCE_BUCKET, $SOURCE_KEY, photo));
        if (!message.startsWith("$NAME: S3 PutObject of " + $PREFIX + $SLUG + "/") || !message.includes("failed with 403: ") || !message.includes("AccessDenied")) {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("rejects when $DEST_VAR is not set", async () => {
        const { $DEST_VAR: _, ...unset } = env;
        const { fetchFn, calls } = fake();
        const message = await rejection(new $NAME(unset, fetchFn, now, resizer().resize).transform($SOURCE_BUCKET, $SOURCE_KEY, photo));
        if (message !== "$NAME: the environment variable $DEST_VAR is not set" || calls.length !== 0) {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("calls AWS_ENDPOINT_URL_S3 with path-style URLs when it is set", async () => {
        const { fetchFn, calls } = fake();
        await new $NAME({ ...env, AWS_ENDPOINT_URL_S3: "http://127.0.0.1:9000/" }, fetchFn, now, resizer().resize).transform($SOURCE_BUCKET, $SOURCE_KEY, photo);
        const put = "http://127.0.0.1:9000/" + $DEST + "/" + $PREFIX + $SLUG + "/" + $PHOTO_ID + "-" + (variants[0]?.[0] ?? "") + ".webp";
        if (calls[0]?.url !== "http://127.0.0.1:9000/" + $SOURCE_BUCKET + $SOURCE_PATH || calls[1]?.url !== put) {
            throw new Error("unexpected URLs " + calls[0]?.url + " and " + calls[1]?.url);
        }
    });

    it("rejects when AWS_REGION is not set", async () => {
        const { AWS_REGION: _, ...unset } = env;
        const { fetchFn, calls } = fake();
        const message = await rejection(new $NAME(unset, fetchFn, now, resizer().resize).transform($SOURCE_BUCKET, $SOURCE_KEY, photo));
        if (message !== "$NAME: the environment variable AWS_REGION is not set" || calls.length !== 0) {
            throw new Error("unexpected rejection " + message);
        }
    });

    function operation(e: Readonly<Record<string, string | undefined>>, fetchFn: typeof fetch): () => Promise<unknown> {
        const adapter = new $NAME(e, fetchFn, now, resizer().resize);
        return () => adapter.transform($SOURCE_BUCKET, $SOURCE_KEY, photo);
    }
` + awsCredentialsSpecTS + `});
`
