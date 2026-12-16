# Adapter Cognito SRP Use Case

Scaffolds a TypeScript project with an `UploaderSignIn` port, an `UploaderSrp` adapter of the `aws_cognito_srp` kind, and an `UploadPage` composition root whose `browser` entry signs the uploader in with `UploaderSrp` before it runs `UploadPhoto`.

- The kind implements `SignIn(username string, password string) -> optional string`, so the port declares it with that signature, which is also the one a browser entry's `sign_in` adapter needs. A port that declares it differently fails staging with TS2416.
- `signIn` signs the user in to an Amazon Cognito user pool by the Secure Remote Password protocol (`USER_SRP_AUTH`), so the password never leaves the device. It resolves to the user's ID token (`token_use = "id"`, the default; `access` resolves to the access token), or to `undefined` when Cognito rejects the password or doesn't know the user. Other errors, and challenges other than `PASSWORD_VERIFIER` (such as MFA or a new password), reject.
- It calls Cognito's `InitiateAuth` and `RespondToAuthChallenge` with `fetch`, and computes SRP with `BigInt` and WebCrypto, so it imports nothing, runs in browsers, and needs no AWS SDK and no AWS credentials. The app client must allow `ALLOW_USER_SRP_AUTH` and have no client secret.
- It reads the user pool ID from `UPLOADER_SRP_USER_POOL_ID` and the app client ID from `UPLOADER_SRP_CLIENT_ID`. The `environment` output maps the kind's keys to them, so the infrastructure can set them. The page constructs `UploaderSrp` with the environment it reads from its root element, and `attributes` carries both variables there.
- `adapters/UploaderSrp.spec.ts` tests the adapter offline, with a fake `fetch`, against known answers recorded from Amplify's SRP implementation.

Kinds are TypeScript only, and need the project's dependencies installed (`install = true`).

Setting `token_use = "access"` resolves to access tokens instead.

Tested by `test/adapter/cognito_srp` (TypeScript).
