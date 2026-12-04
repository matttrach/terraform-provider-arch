// Copyright matttrach 2026

package ts_ast

import (
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// cognitoAudienceClaim is the claim naming the app client in each kind of Cognito token: an ID
// token's audience, or an access token's client_id.
func cognitoAudienceClaim(tokenUse string) string {
	if tokenUse == "access" {
		return "client_id"
	}
	return "aud"
}

func cognitoAuthClass(adapter ir.Adapter, base string, config, env map[string]string) string {
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$BASE", base,
		"$TYPE", adapter.Type,
		"$PORT", adapter.Domain+"."+adapter.Port,
		"$POOL", env["user_pool_id"],
		"$CLIENT", env["client_id"],
		"$TOKEN_USE", config["token_use"],
		"$AUDIENCE", cognitoAudienceClaim(config["token_use"]),
	).Replace(cognitoAuthClassTS)
}

func cognitoAuthSpec(adapter ir.Adapter, config, env map[string]string) string {
	other := "access"
	if config["token_use"] == "access" {
		other = "id"
	}
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$POOL", env["user_pool_id"],
		"$CLIENT", env["client_id"],
		"$TOKEN_USE", config["token_use"],
		"$OTHER_USE", other,
		"$AUDIENCE", cognitoAudienceClaim(config["token_use"]),
	).Replace(cognitoAuthSpecTS)
}

// cognitoAuthClassTS is the aws_cognito_auth adapter. Its placeholders are identifiers and the
// token_use setting, which the kind's settings check limits to id or access.
const cognitoAuthClassTS = `/**
 * $NAME is the $TYPE adapter for $PORT, of the aws_cognito_auth kind. It verifies the $TOKEN_USE
 * tokens that the Amazon Cognito user pool in the $POOL environment variable issues to the app
 * client in the $CLIENT environment variable, against the user pool's public keys, which it
 * fetches and caches.
 */
export class $NAME extends $BASE {
    readonly #env: Readonly<Record<string, string | undefined>>;
    readonly #fetch: typeof fetch;
    readonly #now: () => number;
    readonly #keys = new Map<string, ReturnType<typeof createPublicKey>>();
    #fetchedAt = -Infinity;

    constructor(env: Readonly<Record<string, string | undefined>> = process.env, fetchFn: typeof fetch = fetch, now: () => number = Date.now) {
        super();
        this.#env = env;
        this.#fetch = fetchFn;
        this.#now = now;
    }

    /**
     * verify resolves to the claims of a valid token, each as a string (other values as JSON), or
     * to undefined when the token isn't valid. It rejects when the environment isn't set or the
     * keys can't be fetched.
     */
    override async verify(token: string): Promise<Record<string, string> | undefined> {
        const userPoolId = this.#require("$POOL");
        const clientId = this.#require("$CLIENT");
        const issuer = "https://cognito-idp." + userPoolId.split("_")[0] + ".amazonaws.com/" + userPoolId;
        const parts = token.split(".");
        if (parts.length !== 3) {
            return undefined;
        }
        const [encodedHeader = "", encodedClaims = "", signature = ""] = parts;
        const header = this.#decode(encodedHeader);
        const claims = this.#decode(encodedClaims);
        if (header === undefined || claims === undefined || header["alg"] !== "RS256" || typeof header["kid"] !== "string") {
            return undefined;
        }
        const key = await this.#key(issuer, header["kid"]);
        if (key === undefined) {
            return undefined;
        }
        if (!verify("sha256", Buffer.from(encodedHeader + "." + encodedClaims), key, Buffer.from(signature, "base64url"))) {
            return undefined;
        }
        if (claims["iss"] !== issuer || claims["token_use"] !== "$TOKEN_USE" || claims["$AUDIENCE"] !== clientId) {
            return undefined;
        }
        if (typeof claims["exp"] !== "number" || claims["exp"] * 1000 <= this.#now()) {
            return undefined;
        }
        const result: Record<string, string> = {};
        for (const [name, value] of Object.entries(claims)) {
            result[name] = typeof value === "string" ? value : JSON.stringify(value);
        }
        return result;
    }

    // #key resolves to the user pool's public key with the ID kid. An unknown ID refetches the
    // keys, at most once a minute, so the user pool can rotate them.
    async #key(issuer: string, kid: string): Promise<ReturnType<typeof createPublicKey> | undefined> {
        if (!this.#keys.has(kid) && this.#now() - this.#fetchedAt >= 60000) {
            const response = await this.#fetch(issuer + "/.well-known/jwks.json");
            if (!response.ok) {
                throw new Error("$NAME: fetching the keys of " + issuer + " failed with status " + response.status);
            }
            const body = (await response.json()) as { keys?: unknown };
            this.#fetchedAt = this.#now();
            for (const jwk of (Array.isArray(body.keys) ? body.keys : []) as { kid?: unknown; kty?: unknown }[]) {
                if (typeof jwk === "object" && jwk !== null && typeof jwk.kid === "string" && jwk.kty === "RSA") {
                    this.#keys.set(jwk.kid, createPublicKey({ key: jwk as JsonWebKey, format: "jwk" }));
                }
            }
        }
        return this.#keys.get(kid);
    }

    // #decode parses one base64url-encoded JSON object of a token, or returns undefined.
    #decode(part: string): Record<string, unknown> | undefined {
        try {
            const value: unknown = JSON.parse(Buffer.from(part, "base64url").toString("utf8"));
            return typeof value === "object" && value !== null && !Array.isArray(value) ? (value as Record<string, unknown>) : undefined;
        } catch {
            return undefined;
        }
    }

    #require(variable: string): string {
        const value = this.#env[variable];
        if (value === undefined || value === "") {
            throw new Error("$NAME: the environment variable " + variable + " is not set");
        }
        return value;
    }
}
`

// cognitoAuthSpecTS checks the adapter against tokens it signs with keys it generates, and a fake
// fetch that serves the public key, so it runs offline.
const cognitoAuthSpecTS = `describe("$NAME", () => {
    const userPoolId = "us-west-2_TestPool1";
    const issuer = "https://cognito-idp.us-west-2.amazonaws.com/" + userPoolId;
    const env = { $POOL: userPoolId, $CLIENT: "client-1" };
    const now = 1767225600000;
    const { publicKey, privateKey } = generateKeyPairSync("rsa", { modulusLength: 2048 });
    const other = generateKeyPairSync("rsa", { modulusLength: 2048 });
    const jwks = { keys: [{ ...publicKey.export({ format: "jwk" }), kid: "key-1", alg: "RS256", use: "sig" }] };
    const valid = {
        sub: "user-1",
        email_verified: true,
        iss: issuer,
        token_use: "$TOKEN_USE",
        $AUDIENCE: "client-1",
        exp: now / 1000 + 3600,
    };

    // fake serves the keys with status and records the requests.
    function fake(status = 200) {
        const requests: string[] = [];
        const fetchFn = async (input: string | URL | Request): Promise<Response> => {
            requests.push(String(input));
            return new Response(JSON.stringify(jwks), { status });
        };
        return { requests, fetchFn };
    }

    function encode(value: unknown): string {
        return Buffer.from(JSON.stringify(value)).toString("base64url");
    }

    // token signs claims, by default with the user pool's key.
    function token(claims: Record<string, unknown>, kid = "key-1", key = privateKey): string {
        const data = encode({ alg: "RS256", kid }) + "." + encode(claims);
        return data + "." + sign("sha256", Buffer.from(data), key).toString("base64url");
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

    async function expectInvalid(value: string, fetchFn = fake().fetchFn) {
        const claims = await new $NAME(env, fetchFn, () => now).verify(value);
        if (claims !== undefined) {
            throw new Error("expected an invalid token, got " + JSON.stringify(claims));
        }
    }

    it("verify resolves to the claims of a valid token", async () => {
        const { requests, fetchFn } = fake();
        const claims = await new $NAME(env, fetchFn, () => now).verify(token(valid));
        if (claims?.["sub"] !== "user-1" || claims["email_verified"] !== "true" || claims["exp"] !== String(valid.exp)) {
            throw new Error("unexpected claims " + JSON.stringify(claims));
        }
        if (requests.length !== 1 || requests[0] !== issuer + "/.well-known/jwks.json") {
            throw new Error("unexpected requests " + JSON.stringify(requests));
        }
    });

    it("verify caches the keys", async () => {
        const { requests, fetchFn } = fake();
        const auth = new $NAME(env, fetchFn, () => now);
        await auth.verify(token(valid));
        const claims = await auth.verify(token({ ...valid, sub: "user-2" }));
        if (claims?.["sub"] !== "user-2" || requests.length !== 1) {
            throw new Error("unexpected claims " + JSON.stringify(claims) + " after " + requests.length + " requests");
        }
    });

    it("verify rejects a tampered token", async () => {
        const [header, , signature] = token(valid).split(".");
        await expectInvalid(header + "." + encode({ ...valid, sub: "admin" }) + "." + signature);
    });

    it("verify rejects a token signed with another key", async () => {
        await expectInvalid(token(valid, "key-1", other.privateKey));
    });

    it("verify rejects an expired token", async () => {
        await expectInvalid(token({ ...valid, exp: now / 1000 - 1 }));
    });

    it("verify rejects a token of another user pool", async () => {
        await expectInvalid(token({ ...valid, iss: issuer + "2" }));
    });

    it("verify rejects a token of another app client", async () => {
        await expectInvalid(token({ ...valid, $AUDIENCE: "client-2" }));
    });

    it("verify rejects another kind of token", async () => {
        await expectInvalid(token({ ...valid, token_use: "$OTHER_USE" }));
    });

    it("verify rejects malformed tokens and other algorithms", async () => {
        const claims = encode(valid);
        for (const value of ["", "abc", "a.b.c", encode({ alg: "none", kid: "key-1" }) + "." + claims + ".",
            encode({ alg: "HS256", kid: "key-1" }) + "." + claims + "." + token(valid).split(".")[2]]) {
            await expectInvalid(value);
        }
    });

    it("verify refetches the keys for an unknown key at most once a minute", async () => {
        const { requests, fetchFn } = fake();
        let clock = now;
        const auth = new $NAME(env, fetchFn, () => clock);
        for (const step of [0, 1000, 60000]) {
            clock += step;
            const claims = await auth.verify(token(valid, "key-2"));
            if (claims !== undefined) {
                throw new Error("expected an invalid token, got " + JSON.stringify(claims));
            }
        }
        if (requests.length !== 2) {
            throw new Error("expected 2 requests, got " + requests.length);
        }
    });

    it("verify rejects when the environment isn't set or the keys can't be fetched", async () => {
        const missing = await rejection(new $NAME({}, fake().fetchFn, () => now).verify(token(valid)));
        if (!missing.includes("$POOL")) {
            throw new Error("unexpected message " + missing);
        }
        const failed = await rejection(new $NAME(env, fake(500).fetchFn, () => now).verify(token(valid)));
        if (!failed.includes("status 500")) {
            throw new Error("unexpected message " + failed);
        }
    });
});
`
