// Copyright matttrach 2026

package ts_ast

import (
	"strings"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// cognitoSRPResult is the field of a Cognito AuthenticationResult that holds each kind of token.
func cognitoSRPResult(tokenUse string) string {
	if tokenUse == "access" {
		return "AccessToken"
	}
	return "IdToken"
}

func cognitoSRPClass(adapter ir.Adapter, base string, config, env map[string]string) string {
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$BASE", base,
		"$TYPE", adapter.Type,
		"$PORT", adapter.Domain+"."+adapter.Port,
		"$POOL", env["user_pool_id"],
		"$CLIENT", env["client_id"],
		"$TOKEN_USE", config["token_use"],
		"$RESULT", cognitoSRPResult(config["token_use"]),
	).Replace(cognitoSRPClassTS)
}

func cognitoSRPSpec(adapter ir.Adapter, config, env map[string]string) string {
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$POOL", env["user_pool_id"],
		"$CLIENT", env["client_id"],
		"$EXPECTED", config["token_use"]+"-token",
	).Replace(cognitoSRPSpecTS)
}

// cognitoSRPClassTS is the aws_cognito_srp adapter: SRP-6a the way Amazon Cognito runs it, as
// Amplify's AuthenticationHelper does, with BigInt for the arithmetic and WebCrypto for SHA-256,
// HMAC and HKDF, so it imports nothing and runs in browsers. Its placeholders are identifiers and
// the token_use setting, which the kind's settings check limits to id or access.
const cognitoSRPClassTS = `/**
 * $NAME is the $TYPE adapter for $PORT, of the aws_cognito_srp kind. It signs users in to the
 * Amazon Cognito user pool in the $POOL environment variable, with the app client in the $CLIENT
 * environment variable, by the Secure Remote Password protocol (USER_SRP_AUTH), so the password
 * never leaves the device, and resolves to their $TOKEN_USE token. It runs in browsers, given the
 * environment.
 */
export class $NAME extends $BASE {
    /** environment names the environment variables $NAME reads. */
    static readonly environment: readonly string[] = ["$POOL", "$CLIENT"];

    // N and g are the 3072-bit group of RFC 5054, which Cognito uses.
    static readonly #N = BigInt("0x" +
        "FFFFFFFFFFFFFFFFC90FDAA22168C234C4C6628B80DC1CD129024E088A67CC74020BBEA63B139B22514A08798E3404DD" +
        "EF9519B3CD3A431B302B0A6DF25F14374FE1356D6D51C245E485B576625E7EC6F44C42E9A637ED6B0BFF5CB6F406B7ED" +
        "EE386BFB5A899FA5AE9F24117C4B1FE649286651ECE45B3DC2007CB8A163BF0598DA48361C55D39A69163FA8FD24CF5F" +
        "83655D23DCA3AD961C62F356208552BB9ED529077096966D670C354E4ABC9804F1746C08CA18217C32905E462E36CE3B" +
        "E39E772C180E86039B2783A2EC07A28FB5C55DF06F4C52C9DE2BCBF6955817183995497CEA956AE515D2261898FA0510" +
        "15728E5A8AAAC42DAD33170D04507A33A85521ABDF1CBA64ECFB850458DBEF0A8AEA71575D060C7DB3970F85A6E1E4C7" +
        "ABF5AE8CDB0933D71E8C94E04A25619DCEE3D2261AD2EE6BF12FFA06D98A0864D87602733EC86A64521F2B18177B200C" +
        "BBE117577A615D6C770988C0BAD946E208E24FA074E5AB3143DB5BFCE0FD108E4B82D120A93AD2CAFFFFFFFFFFFFFFFF");
    static readonly #g = 2n;

    readonly #env: Readonly<Record<string, string | undefined>>;
    readonly #fetch: typeof fetch;
    readonly #random: (bytes: Uint8Array<ArrayBuffer>) => Uint8Array<ArrayBuffer>;
    readonly #now: () => number;

    constructor(
        env: Readonly<Record<string, string | undefined>> = process.env,
        fetchFn: typeof fetch = fetch,
        random: (bytes: Uint8Array<ArrayBuffer>) => Uint8Array<ArrayBuffer> = (bytes) => crypto.getRandomValues(bytes),
        now: () => number = () => Date.now(),
    ) {
        super();
        this.#env = env;
        // A browser's fetch throws "Illegal invocation" when called as a method, as this.#fetch(...) is.
        this.#fetch = (...args: Parameters<typeof fetch>) => fetchFn(...args);
        this.#random = random;
        this.#now = now;
    }

    /**
     * signIn resolves to the user's $TOKEN_USE token, or to undefined when the username or
     * password is wrong. It rejects when the user pool asks for another step, such as a new
     * password or MFA, when the environment isn't set, and on any other error.
     */
    override async signIn(username: string, password: string): Promise<string | undefined> {
        const userPoolId = this.#require("$POOL");
        const clientId = this.#require("$CLIENT");
        const [region = "", poolName = ""] = userPoolId.split("_");
        const endpoint = "https://cognito-idp." + region + ".amazonaws.com/";
        const N = $NAME.#N;
        const g = $NAME.#g;
        const a = BigInt("0x" + $NAME.#hex(this.#random(new Uint8Array(128))));
        const A = $NAME.#modPow(g, a, N);
        const started = await this.#call(endpoint, "InitiateAuth", {
            AuthFlow: "USER_SRP_AUTH",
            ClientId: clientId,
            AuthParameters: { USERNAME: username, SRP_A: A.toString(16) },
        });
        if (started === undefined) {
            return undefined;
        }
        if (started["ChallengeName"] !== "PASSWORD_VERIFIER") {
            throw new Error("$NAME: unsupported challenge " + String(started["ChallengeName"]));
        }
        const parameters = (started["ChallengeParameters"] ?? {}) as Record<string, unknown>;
        const serverB = String(parameters["SRP_B"] ?? "");
        const salt = String(parameters["SALT"] ?? "");
        const secretBlock = String(parameters["SECRET_BLOCK"] ?? "");
        const userId = String(parameters["USER_ID_FOR_SRP"] ?? "");
        if (!/^[0-9a-fA-F]+$/.test(serverB) || !/^[0-9a-fA-F]+$/.test(salt) || secretBlock === "" || userId === "") {
            throw new Error("$NAME: the PASSWORD_VERIFIER challenge lacks SRP_B, SALT, SECRET_BLOCK or USER_ID_FOR_SRP");
        }
        const B = BigInt("0x" + serverB);
        if (B % N === 0n) {
            throw new Error("$NAME: the user pool sent an invalid SRP_B");
        }
        const k = BigInt("0x" + (await $NAME.#hash($NAME.#pad(N) + $NAME.#pad(g))));
        const u = BigInt("0x" + (await $NAME.#hash($NAME.#pad(A) + $NAME.#pad(B))));
        if (u === 0n) {
            throw new Error("$NAME: the user pool sent an invalid SRP_B");
        }
        const encoder = new TextEncoder();
        const identity = $NAME.#hex(new Uint8Array(await crypto.subtle.digest("SHA-256", encoder.encode(poolName + userId + ":" + password))));
        const x = BigInt("0x" + (await $NAME.#hash($NAME.#pad(BigInt("0x" + salt)) + identity)));
        const S = $NAME.#modPow($NAME.#mod(B - k * $NAME.#modPow(g, x, N), N), a + u * x, N);
        const key = await crypto.subtle.deriveBits(
            { name: "HKDF", hash: "SHA-256", salt: $NAME.#bytes($NAME.#pad(u)), info: encoder.encode("Caldera Derived Key") },
            await crypto.subtle.importKey("raw", $NAME.#bytes($NAME.#pad(S)), "HKDF", false, ["deriveBits"]),
            128,
        );
        const timestamp = $NAME.#timestamp(new Date(this.#now()));
        const hmac = await crypto.subtle.importKey("raw", key, { name: "HMAC", hash: "SHA-256" }, false, ["sign"]);
        const claim = $NAME.#concat(encoder.encode(poolName), encoder.encode(userId), $NAME.#fromBase64(secretBlock), encoder.encode(timestamp));
        const signature = $NAME.#toBase64(new Uint8Array(await crypto.subtle.sign("HMAC", hmac, claim)));
        const finished = await this.#call(endpoint, "RespondToAuthChallenge", {
            ChallengeName: "PASSWORD_VERIFIER",
            ClientId: clientId,
            Session: started["Session"],
            ChallengeResponses: {
                USERNAME: userId,
                PASSWORD_CLAIM_SECRET_BLOCK: secretBlock,
                TIMESTAMP: timestamp,
                PASSWORD_CLAIM_SIGNATURE: signature,
            },
        });
        if (finished === undefined) {
            return undefined;
        }
        if (finished["ChallengeName"] !== undefined) {
            throw new Error("$NAME: unsupported challenge " + String(finished["ChallengeName"]));
        }
        const result = (finished["AuthenticationResult"] ?? {}) as Record<string, unknown>;
        const token = result["$RESULT"];
        if (typeof token !== "string") {
            throw new Error("$NAME: the user pool returned no $RESULT");
        }
        return token;
    }

    // #call posts body to the user pool's action and resolves to the response, or to undefined
    // when the username or password is wrong. The user pool reports an unknown user the same way
    // when it prevents user existence errors.
    async #call(endpoint: string, action: string, body: Record<string, unknown>): Promise<Record<string, unknown> | undefined> {
        const response = await this.#fetch(endpoint, {
            method: "POST",
            headers: { "content-type": "application/x-amz-json-1.1", "x-amz-target": "AWSCognitoIdentityProviderService." + action },
            body: JSON.stringify(body),
        });
        const text = await response.text();
        let parsed: unknown;
        try {
            parsed = JSON.parse(text);
        } catch {
            parsed = undefined;
        }
        const value = typeof parsed === "object" && parsed !== null && !Array.isArray(parsed) ? (parsed as Record<string, unknown>) : {};
        if (response.ok) {
            return value;
        }
        const type = String(value["__type"] ?? "").split("#").pop() ?? "";
        if (response.status === 400 && (type === "NotAuthorizedException" || type === "UserNotFoundException")) {
            return undefined;
        }
        const message = value["message"] ?? value["Message"];
        throw new Error("$NAME: " + action + " responded " + response.status + (type === "" ? "" : " " + type) +
            (typeof message === "string" ? ": " + message : ""));
    }

    // #pad is Cognito's hex of a positive number: an even number of digits, with a leading zero
    // byte when the first bit is set, like Java's BigInteger.toByteArray.
    static #pad(value: bigint): string {
        const digits = value.toString(16);
        const hex = digits.length % 2 === 1 ? "0" + digits : digits;
        return /^[89a-f]/.test(hex) ? "00" + hex : hex;
    }

    // #hash is the SHA-256, in hex, of the bytes hex encodes.
    static async #hash(hex: string): Promise<string> {
        return $NAME.#hex(new Uint8Array(await crypto.subtle.digest("SHA-256", $NAME.#bytes(hex))));
    }

    static #modPow(base: bigint, exponent: bigint, modulus: bigint): bigint {
        let result = 1n;
        let square = $NAME.#mod(base, modulus);
        for (let rest = exponent; rest > 0n; rest >>= 1n) {
            if ((rest & 1n) === 1n) {
                result = (result * square) % modulus;
            }
            square = (square * square) % modulus;
        }
        return result;
    }

    static #mod(value: bigint, modulus: bigint): bigint {
        return ((value % modulus) + modulus) % modulus;
    }

    // #timestamp formats date the way Cognito expects, such as "Thu Mar 5 04:07:09 UTC 2026",
    // with no leading zero on the day.
    static #timestamp(date: Date): string {
        const two = (value: number): string => String(value).padStart(2, "0");
        const day = date.getUTCDay() * 3;
        const month = date.getUTCMonth() * 3;
        return "SunMonTueWedThuFriSat".slice(day, day + 3) + " " + "JanFebMarAprMayJunJulAugSepOctNovDec".slice(month, month + 3) +
            " " + date.getUTCDate() + " " + two(date.getUTCHours()) + ":" + two(date.getUTCMinutes()) + ":" +
            two(date.getUTCSeconds()) + " UTC " + date.getUTCFullYear();
    }

    static #hex(bytes: Uint8Array): string {
        return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
    }

    static #bytes(hex: string): Uint8Array<ArrayBuffer> {
        return Uint8Array.from(hex.match(/../g) ?? [], (pair) => parseInt(pair, 16));
    }

    static #concat(...parts: Uint8Array[]): Uint8Array<ArrayBuffer> {
        const result = new Uint8Array(parts.reduce((length, part) => length + part.length, 0));
        let offset = 0;
        for (const part of parts) {
            result.set(part, offset);
            offset += part.length;
        }
        return result;
    }

    static #fromBase64(value: string): Uint8Array<ArrayBuffer> {
        const standard = value.replace(/-/g, "+").replace(/_/g, "/");
        return Uint8Array.from(atob(standard.padEnd(Math.ceil(standard.length / 4) * 4, "=")), (char) => char.charCodeAt(0));
    }

    static #toBase64(bytes: Uint8Array): string {
        return btoa(String.fromCharCode(...bytes));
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

// cognitoSRPSpecTS checks the adapter against known answers recorded from Amplify's SRP
// (aws-amplify 6.22.3) with the same random bytes, challenge and clock, and a fake fetch that
// plays the user pool, so it runs offline.
const cognitoSRPSpecTS = `describe("$NAME", () => {
    const env = { $POOL: "us-west-2_TestPool1", $CLIENT: "client-1" };
    const endpoint = "https://cognito-idp.us-west-2.amazonaws.com/";
    // Cognito's secret block is opaque base64; the adapter signs its decoded bytes.
    const secretBlock = btoa("secret-block-from-cognito");
    // The first vector has a leading zero byte in the padded A, B, S, u and salt, and a one-digit
    // day; the second has none of them, and a two-digit day.
    const vectors = [
        {
            name: "with padded values", step: 7, offset: 7, username: "uploader", password: "Correct-Horse-1",
            serverB: "ab".repeat(384), salt: "a1b2c3d4e5f60718", now: 1772683629000,
            srpA: ["afe9f6a4491c4973702d0340", "4d0ced3792e92528b1e0f1d9"],
            timestamp: "Thu Mar 5 04:07:09 UTC 2026", signature: "1yB6R8IDXkfiF9mPX7lkbzxb94X6lYlYsRTzRfCGiM0=",
        },
        {
            name: "without padded values", step: 13, offset: 10, username: "photographer", password: "pw",
            serverB: "5a".repeat(384), salt: "1234abcd", now: 1798156798000,
            srpA: ["7427d690a44019d09f9aa64c", "2597914099b1903286ce6806"],
            timestamp: "Thu Dec 24 23:59:58 UTC 2026", signature: "zPtnnUbAhkhZtO2LuMGE6ye4QzEfqjEu6+ejB9c1O34=",
        },
    ] as const;
    const [first] = vectors;

    // random fills bytes the way the vectors were recorded: byte i is (i * step + offset) & 0xff.
    function random(step: number, offset: number) {
        return (bytes: Uint8Array<ArrayBuffer>): Uint8Array<ArrayBuffer> => {
            for (let i = 0; i < bytes.length; i++) {
                bytes[i] = (i * step + offset) & 0xff;
            }
            return bytes;
        };
    }

    type Call = { url: string; target: string | null; contentType: string | null; body: Record<string, any> };

    // fake answers each call with the next response and records the calls.
    function fake(...responses: Response[]) {
        const calls: Call[] = [];
        const fetchFn = async function (this: unknown, input: string | URL | Request, init?: RequestInit): Promise<Response> {
            if (this !== undefined) {
                throw new Error("fetch was called as a method, which a browser's fetch refuses");
            }
            const headers = new Headers(init?.headers);
            calls.push({ url: String(input), target: headers.get("x-amz-target"), contentType: headers.get("content-type"), body: JSON.parse(String(init?.body)) });
            const response = responses.shift();
            if (response === undefined) {
                throw new Error("unexpected call to " + String(input));
            }
            return response;
        };
        return { calls, fetchFn };
    }

    function json(value: unknown, status = 200): Response {
        return new Response(JSON.stringify(value), { status, headers: { "content-type": "application/x-amz-json-1.1" } });
    }

    function challenge(vector: (typeof vectors)[number], serverB: string = vector.serverB): Response {
        return json({
            ChallengeName: "PASSWORD_VERIFIER",
            Session: "session-1",
            ChallengeParameters: { SRP_B: serverB, SALT: vector.salt, SECRET_BLOCK: secretBlock, USER_ID_FOR_SRP: vector.username, USERNAME: vector.username },
        });
    }

    function tokens(): Response {
        return json({ AuthenticationResult: { IdToken: "id-token", AccessToken: "access-token", RefreshToken: "refresh-token", ExpiresIn: 3600 } });
    }

    function failure(status: number, type: string, message: string): Response {
        return json({ __type: type, message }, status);
    }

    function signIn(fetchFn: typeof fetch, vector: (typeof vectors)[number] = first) {
        return new $NAME(env, fetchFn, random(vector.step, vector.offset), () => vector.now).signIn(vector.username, vector.password);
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

    for (const vector of vectors) {
        it("signIn proves the password with the known answer, " + vector.name, async () => {
            const { calls, fetchFn } = fake(challenge(vector), tokens());
            const token = await signIn(fetchFn, vector);
            if (token !== "$EXPECTED") {
                throw new Error("unexpected token " + token);
            }
            const [initiate, respond] = calls;
            const srpA = String(initiate?.body["AuthParameters"]?.["SRP_A"]);
            if (initiate?.url !== endpoint || initiate.target !== "AWSCognitoIdentityProviderService.InitiateAuth" ||
                initiate.contentType !== "application/x-amz-json-1.1" || initiate.body["AuthFlow"] !== "USER_SRP_AUTH" ||
                initiate.body["ClientId"] !== "client-1" || initiate.body["AuthParameters"]?.["USERNAME"] !== vector.username ||
                srpA.length !== 768 || !srpA.startsWith(vector.srpA[0]) || !srpA.endsWith(vector.srpA[1])) {
                throw new Error("unexpected InitiateAuth " + JSON.stringify(initiate));
            }
            const responses = respond?.body["ChallengeResponses"] ?? {};
            if (respond?.url !== endpoint || respond.target !== "AWSCognitoIdentityProviderService.RespondToAuthChallenge" ||
                respond.body["ChallengeName"] !== "PASSWORD_VERIFIER" || respond.body["Session"] !== "session-1" ||
                respond.body["ClientId"] !== "client-1" || responses["USERNAME"] !== vector.username ||
                responses["PASSWORD_CLAIM_SECRET_BLOCK"] !== secretBlock || responses["TIMESTAMP"] !== vector.timestamp) {
                throw new Error("unexpected RespondToAuthChallenge " + JSON.stringify(respond));
            }
            if (responses["PASSWORD_CLAIM_SIGNATURE"] !== vector.signature) {
                throw new Error("signature " + responses["PASSWORD_CLAIM_SIGNATURE"] + ", want " + vector.signature);
            }
        });
    }

    it("signIn resolves to undefined on a wrong password", async () => {
        const { fetchFn } = fake(challenge(first), failure(400, "NotAuthorizedException", "Incorrect username or password."));
        const token = await signIn(fetchFn);
        if (token !== undefined) {
            throw new Error("expected undefined, got " + token);
        }
    });

    it("signIn resolves to undefined for an unknown user", async () => {
        const { calls, fetchFn } = fake(failure(400, "com.amazonaws.cognito#UserNotFoundException", "User does not exist."));
        const token = await signIn(fetchFn);
        if (token !== undefined || calls.length !== 1) {
            throw new Error("expected undefined after 1 call, got " + token + " after " + calls.length);
        }
    });

    it("signIn rejects an unsupported challenge", async () => {
        const later = await rejection(signIn(fake(challenge(first), json({ ChallengeName: "NEW_PASSWORD_REQUIRED", Session: "session-2" })).fetchFn));
        if (later !== "$NAME: unsupported challenge NEW_PASSWORD_REQUIRED") {
            throw new Error("unexpected rejection " + later);
        }
        const initial = await rejection(signIn(fake(json({ ChallengeName: "CUSTOM_CHALLENGE", Session: "session-1" })).fetchFn));
        if (initial !== "$NAME: unsupported challenge CUSTOM_CHALLENGE") {
            throw new Error("unexpected rejection " + initial);
        }
    });

    it("signIn rejects other errors", async () => {
        const server = await rejection(signIn(fake(failure(500, "InternalErrorException", "boom")).fetchFn));
        if (server !== "$NAME: InitiateAuth responded 500 InternalErrorException: boom") {
            throw new Error("unexpected rejection " + server);
        }
        const throttled = await rejection(signIn(fake(challenge(first), failure(400, "TooManyRequestsException", "Rate exceeded")).fetchFn));
        if (throttled !== "$NAME: RespondToAuthChallenge responded 400 TooManyRequestsException: Rate exceeded") {
            throw new Error("unexpected rejection " + throttled);
        }
    });

    it("signIn rejects an invalid challenge", async () => {
        const N = "FFFFFFFFFFFFFFFFC90FDAA22168C234C4C6628B80DC1CD129024E088A67CC74020BBEA63B139B22514A08798E3404DD" +
            "EF9519B3CD3A431B302B0A6DF25F14374FE1356D6D51C245E485B576625E7EC6F44C42E9A637ED6B0BFF5CB6F406B7ED" +
            "EE386BFB5A899FA5AE9F24117C4B1FE649286651ECE45B3DC2007CB8A163BF0598DA48361C55D39A69163FA8FD24CF5F" +
            "83655D23DCA3AD961C62F356208552BB9ED529077096966D670C354E4ABC9804F1746C08CA18217C32905E462E36CE3B" +
            "E39E772C180E86039B2783A2EC07A28FB5C55DF06F4C52C9DE2BCBF6955817183995497CEA956AE515D2261898FA0510" +
            "15728E5A8AAAC42DAD33170D04507A33A85521ABDF1CBA64ECFB850458DBEF0A8AEA71575D060C7DB3970F85A6E1E4C7" +
            "ABF5AE8CDB0933D71E8C94E04A25619DCEE3D2261AD2EE6BF12FFA06D98A0864D87602733EC86A64521F2B18177B200C" +
            "BBE117577A615D6C770988C0BAD946E208E24FA074E5AB3143DB5BFCE0FD108E4B82D120A93AD2CAFFFFFFFFFFFFFFFF";
        for (const serverB of [N, "0", ""]) {
            const { calls, fetchFn } = fake(challenge(first, serverB));
            const message = await rejection(signIn(fetchFn));
            if (!message.includes("SRP_B") || calls.length !== 1) {
                throw new Error("unexpected rejection " + message + " after " + calls.length + " calls");
            }
        }
    });

    it("signIn sends a new A each time", async () => {
        const { calls, fetchFn } = fake(failure(400, "UserNotFoundException", "x"), failure(400, "UserNotFoundException", "x"));
        const adapter = new $NAME(env, fetchFn);
        await adapter.signIn("uploader", "pw");
        await adapter.signIn("uploader", "pw");
        const [one, two] = calls.map((call) => String(call.body["AuthParameters"]?.["SRP_A"]));
        if (one === undefined || one === two || one.length < 700) {
            throw new Error("expected two different values of A, got " + one + " and " + two);
        }
    });

    it("signIn rejects when the environment isn't set", async () => {
        const { calls, fetchFn } = fake();
        const message = await rejection(new $NAME({}, fetchFn).signIn("uploader", "pw"));
        if (message !== "$NAME: the environment variable $POOL is not set" || calls.length !== 0) {
            throw new Error("unexpected rejection " + message);
        }
    });
});
`
