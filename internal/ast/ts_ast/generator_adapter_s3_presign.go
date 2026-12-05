// Copyright matttrach 2026

package ts_ast

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
	"github.com/matttrach/terraform-provider-arch/internal/kinds"
)

// presignCredentials are the AWS credentials and region an S3 presigned POST is signed with.
type presignCredentials struct {
	Region, AccessKeyID, SecretAccessKey, SessionToken string
}

// presignPost is a presigned POST's form fields, in the order the generated adapter adds them.
type presignPost struct {
	names  []string
	values map[string]string
}

// presignPostFields signs an S3 POST policy the way the aws_s3_presign adapter does, and the AWS SDK
// for JavaScript's createPresignedPost: the same conditions, in the same order, so the policy has the
// same bytes. It gives the generated spec a known answer computed apart from the code it tests.
func presignPostFields(creds presignCredentials, bucket, key, contentType string, maxBytes, expiresSeconds int64, now time.Time) presignPost {
	now = now.UTC()
	amzDate := now.Format("20060102T150405Z")
	day := amzDate[:8]
	credential := creds.AccessKeyID + "/" + day + "/" + creds.Region + "/s3/aws4_request"
	post := presignPost{values: map[string]string{}}
	add := func(name, value string) {
		post.names = append(post.names, name)
		post.values[name] = value
	}
	add("Content-Type", contentType)
	add("bucket", bucket)
	add("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	add("X-Amz-Credential", credential)
	add("X-Amz-Date", amzDate)
	if creds.SessionToken != "" {
		add("X-Amz-Security-Token", creds.SessionToken)
	}
	add("key", key)

	var policy strings.Builder
	policy.WriteString(`{"expiration":` + jsonString(now.Add(time.Duration(expiresSeconds)*time.Second).Format("2006-01-02T15:04:05Z")))
	policy.WriteString(`,"conditions":[["content-length-range",1,` + strconv.FormatInt(maxBytes, 10) + "]")
	for _, name := range post.names {
		policy.WriteString(",{" + jsonString(name) + ":" + jsonString(post.values[name]) + "}")
	}
	policy.WriteString("]}")
	encoded := base64.StdEncoding.EncodeToString([]byte(policy.String()))

	signingKey := hmacSHA256([]byte("AWS4"+creds.SecretAccessKey), day)
	for _, part := range []string{creds.Region, "s3", "aws4_request"} {
		signingKey = hmacSHA256(signingKey, part)
	}
	add("Policy", encoded)
	add("X-Amz-Signature", hex.EncodeToString(hmacSHA256(signingKey, encoded)))
	return post
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

// jsonString quotes s like JavaScript's JSON.stringify, which doesn't escape <, > and &.
func jsonString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

// tsObject renders the fields as a TypeScript object literal, in order.
func (p presignPost) tsObject(indent string) string {
	var b strings.Builder
	b.WriteString("{\n")
	for _, name := range p.names {
		b.WriteString(indent + "    " + jsonString(name) + ": " + jsonString(p.values[name]) + ",\n")
	}
	b.WriteString(indent + "}")
	return b.String()
}

func s3PresignClass(adapter ir.Adapter, base string, config, env map[string]string) string {
	types, _ := json.Marshal(kinds.ContentTypes(config["content_types"]))
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$BUCKET", env["bucket"],
		"$BASE", base,
		"$TYPE", adapter.Type,
		"$PORT", adapter.Domain+"."+adapter.Port,
		"$CONTENT_TYPES", string(types),
		"$MAX_BYTES", config["max_bytes"],
		"$EXPIRES", config["expires_seconds"],
		"$PREFIX", jsonString(config["key_prefix"]),
	).Replace(s3PresignClassTS)
}

// The generated spec's fixed inputs.
var (
	presignSpecNow   = time.Date(2026, time.December, 4, 12, 0, 0, 0, time.UTC)
	presignSpecCreds = presignCredentials{
		Region:          "us-west-2",
		AccessKeyID:     "AKIDEXAMPLE",
		SecretAccessKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY",
		SessionToken:    "TOKEN",
	}
)

const (
	presignSpecBucket   = "photos-test"
	presignSpecFileName = "My Photos/Horned lark #1.jpg"
	presignSpecKeyName  = "20261204T120000000Z-Horned-lark--1.jpg"
)

func s3PresignSpec(adapter ir.Adapter, config, env map[string]string) string {
	contentType := kinds.ContentTypes(config["content_types"])[0]
	maxBytes, _ := strconv.ParseInt(config["max_bytes"], 10, 64)
	expires, _ := strconv.ParseInt(config["expires_seconds"], 10, 64)
	want := presignPostFields(presignSpecCreds, presignSpecBucket, config["key_prefix"]+presignSpecKeyName, contentType, maxBytes, expires, presignSpecNow)
	// $BUCKET_NAME comes before $BUCKET: at the same position, the earlier pair wins.
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$BUCKET_NAME", jsonString(presignSpecBucket),
		"$BUCKET", env["bucket"],
		"$NOW", jsonString(presignSpecNow.Format("2006-01-02T15:04:05.000Z")),
		"$REGION", jsonString(presignSpecCreds.Region),
		"$ACCESS_KEY_ID", jsonString(presignSpecCreds.AccessKeyID),
		"$SECRET_ACCESS_KEY", jsonString(presignSpecCreds.SecretAccessKey),
		"$SESSION_TOKEN", jsonString(presignSpecCreds.SessionToken),
		"$FILE_NAME", jsonString(presignSpecFileName),
		"$CONTENT_TYPE", jsonString(contentType),
		"$PREFIX", jsonString(config["key_prefix"]),
		"$WANT", want.tsObject("    "),
	).Replace(s3PresignSpecTS)
}

// s3PresignClassTS is the aws_s3_presign adapter. Its placeholders are identifiers, whole numbers and
// JSON literals, which the kind's settings checks guarantee.
const s3PresignClassTS = `/**
 * $NAME is the $TYPE adapter for $PORT, of the aws_s3_presign kind. It signs S3 presigned POSTs for
 * the bucket named in the $BUCKET environment variable, with the AWS credentials and region of the
 * environment (AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY, AWS_SESSION_TOKEN and AWS_REGION, which AWS
 * Lambda sets, or the container credentials endpoint, which CodeBuild and ECS set). A POST uploads
 * one file of at most $MAX_BYTES bytes, with one of the content types $CONTENT_TYPES, and expires
 * after $EXPIRES seconds.
 */
export class $NAME extends $BASE {
    readonly #env: Readonly<Record<string, string | undefined>>;
    readonly #now: () => Date;
    readonly #fetch: typeof fetch;

    constructor(
        env: Readonly<Record<string, string | undefined>> = process.env,
        now: () => Date = () => new Date(),
        fetchFn: typeof fetch = fetch,
    ) {
        super();
        this.#env = env;
        this.#now = now;
        this.#fetch = fetchFn;
    }

    /** postUrl resolves to the URL a browser POSTs the form to. */
    override async postUrl(): Promise<string> {
        return "https://" + this.#require("$BUCKET") + ".s3." + this.#require("AWS_REGION") + ".amazonaws.com/";
    }

    /**
     * presignPost resolves to the fields of a form that uploads one file, with the key
     * <prefix><timestamp>-<file name>. It rejects a content type that isn't allowed.
     */
    override async presignPost(fileName: string, contentType: string): Promise<Record<string, string>> {
        if (!$CONTENT_TYPES.includes(contentType)) {
            throw new Error("$NAME: the content type " + JSON.stringify(contentType) + " is not allowed");
        }
        const bucket = this.#require("$BUCKET");
        const region = this.#require("AWS_REGION");
        const { accessKeyId, secretAccessKey, sessionToken } = await this.#credentials();
        const now = this.#now();
        const iso = now.toISOString();
        const amzDate = iso.slice(0, 19).replace(/[-:]/g, "") + "Z";
        const day = amzDate.slice(0, 8);
        const name = (fileName.split(/[\\/]/).pop() ?? "").replace(/[^A-Za-z0-9._-]/g, "-").slice(-200) || "upload";
        const fields: Record<string, string> = {
            "Content-Type": contentType,
            bucket,
            "X-Amz-Algorithm": "AWS4-HMAC-SHA256",
            "X-Amz-Credential": accessKeyId + "/" + day + "/" + region + "/s3/aws4_request",
            "X-Amz-Date": amzDate,
        };
        if (sessionToken !== undefined && sessionToken !== "") {
            fields["X-Amz-Security-Token"] = sessionToken;
        }
        fields["key"] = $PREFIX + iso.replace(/[-:.]/g, "") + "-" + name;
        const conditions: unknown[] = [["content-length-range", 1, $MAX_BYTES]];
        for (const [field, value] of Object.entries(fields)) {
            conditions.push({ [field]: value });
        }
        const expiration = new Date(now.getTime() + $EXPIRES * 1000).toISOString().slice(0, 19) + "Z";
        const policy = Buffer.from(JSON.stringify({ expiration, conditions })).toString("base64");
        let key = createHmac("sha256", "AWS4" + secretAccessKey).update(day).digest();
        for (const part of [region, "s3", "aws4_request"]) {
            key = createHmac("sha256", key).update(part).digest();
        }
        fields["Policy"] = policy;
        fields["X-Amz-Signature"] = createHmac("sha256", key).update(policy).digest("hex");
        return fields;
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

// s3PresignSpecTS checks the adapter against a POST signed in Go for the same inputs.
const s3PresignSpecTS = `describe("$NAME", () => {
    const env = {
        $BUCKET: $BUCKET_NAME,
        AWS_REGION: $REGION,
        AWS_ACCESS_KEY_ID: $ACCESS_KEY_ID,
        AWS_SECRET_ACCESS_KEY: $SECRET_ACCESS_KEY,
        AWS_SESSION_TOKEN: $SESSION_TOKEN,
    };
    const now = () => new Date($NOW);

    // rejection resolves to the message promise rejects with.
    async function rejection(promise: Promise<unknown>): Promise<string> {
        try {
            await promise;
        } catch (error) {
            return error instanceof Error ? error.message : String(error);
        }
        throw new Error("expected a rejection");
    }

    it("postUrl resolves to the bucket's regional URL", async () => {
        const url = await new $NAME(env, now).postUrl();
        if (url !== "https://" + $BUCKET_NAME + ".s3." + $REGION + ".amazonaws.com/") {
            throw new Error("unexpected URL " + url);
        }
    });

    it("presignPost signs the policy", async () => {
        const fields = await new $NAME(env, now).presignPost($FILE_NAME, $CONTENT_TYPE);
        const want: Record<string, string> = $WANT;
        if (JSON.stringify(fields) !== JSON.stringify(want)) {
            throw new Error("unexpected fields " + JSON.stringify(fields, null, 2) + ", want " + JSON.stringify(want, null, 2));
        }
    });

    it("presignPost leaves out the session token when there is none", async () => {
        const { AWS_SESSION_TOKEN: _, ...permanent } = env;
        const fields = await new $NAME(permanent, now).presignPost($FILE_NAME, $CONTENT_TYPE);
        const policy = Buffer.from(fields["Policy"] ?? "", "base64").toString();
        if ("X-Amz-Security-Token" in fields || policy.includes("X-Amz-Security-Token")) {
            throw new Error("unexpected session token in " + JSON.stringify(fields));
        }
    });

    it("presignPost names a file without a usable name upload", async () => {
        const fields = await new $NAME(env, now).presignPost("photos/", $CONTENT_TYPE);
        if (fields["key"] !== $PREFIX + "20261204T120000000Z-upload") {
            throw new Error("unexpected key " + fields["key"]);
        }
    });

    it("presignPost rejects a content type that isn't allowed", async () => {
        const message = await rejection(new $NAME(env, now).presignPost("a.txt", "application/x-not-allowed"));
        if (message !== "$NAME: the content type \"application/x-not-allowed\" is not allowed") {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("rejects when $BUCKET is not set", async () => {
        const { $BUCKET: _, ...unset } = env;
        const message = await rejection(new $NAME(unset, now).presignPost("a.jpg", $CONTENT_TYPE));
        if (message !== "$NAME: the environment variable $BUCKET is not set") {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("rejects without credentials", async () => {
        const message = await rejection(new $NAME({ $BUCKET: $BUCKET_NAME, AWS_REGION: $REGION }, now).presignPost("a.jpg", $CONTENT_TYPE));
        if (message !== "$NAME: the environment variable AWS_ACCESS_KEY_ID is not set") {
            throw new Error("unexpected rejection " + message);
        }
    });

    function operation(e: Readonly<Record<string, string | undefined>>, fetchFn: typeof fetch): () => Promise<unknown> {
        const adapter = new $NAME(e, now, fetchFn);
        return () => adapter.presignPost("a.jpg", $CONTENT_TYPE);
    }
` + awsCredentialsSpecTS + `});
`
