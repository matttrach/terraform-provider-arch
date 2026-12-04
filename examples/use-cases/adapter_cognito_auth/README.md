# Adapter Cognito Auth Use Case

Scaffolds a TypeScript project with a `TokenVerifier` port, a `MemberAuth` adapter of the `aws_cognito_auth` kind, and a `Members` composition root whose `lambda_http` entry only serves requests with a valid bearer token.

- The kind implements `Verify(token string) -> optional map(string)`, so the port declares it with that signature. A port that declares it differently fails staging with TS2416.
- `verify` resolves to the token's claims, each as a string (other values as JSON), or to `undefined` when the token is malformed, isn't signed (RS256) with one of the user pool's keys, has expired, or isn't an ID token (`token_use = "id"`, the default; `access` accepts access tokens) issued by the user pool to the app client.
- It fetches the user pool's public keys from `https://cognito-idp.<region>.amazonaws.com/<user pool ID>/.well-known/jwks.json` and caches them. A token with an unknown key ID refetches them, at most once a minute. It verifies with `node:crypto` and no AWS SDK, and needs no AWS credentials.
- It reads the user pool ID from `MEMBER_AUTH_USER_POOL_ID` and the app client ID from `MEMBER_AUTH_CLIENT_ID`. The `environment` output maps the kind's keys to them, so the infrastructure can set them.
- `entry.auth = "MemberAuth"` makes the handler in `app/Members.ts` respond 401 with `{"kind":"unauthorized",…}` unless the request's `Authorization` header is `Bearer <token>` with a token `MemberAuth` verifies. It checks before reading the input.
- `adapters/MemberAuth.spec.ts` tests the adapter offline, with keys it generates and a fake `fetch`.

Kinds are TypeScript only, and need the project's dependencies installed (`install = true`): the adapter uses Node's types.

Setting `with_auth = false` serves Greet without checking tokens.

Tested by `test/adapter/cognito_auth` (TypeScript).
