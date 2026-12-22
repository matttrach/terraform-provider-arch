# terraform-provider-arch: Roadmap to v1.0.0

## North Star

**v1.0.0 ships when a gated e2e workflow builds the Bird Photography website from an empty directory and deploys it to a real AWS account, with zero hand-written application code.**

- `examples/use-cases/bird_photography/` is the root module, with two inner modules:
  - `modules/infrastructure` holds the `hashicorp/aws` resources and the `terraform_data` build/zip/sync scripts.
  - `modules/application` holds `arch_*` resources only. It generates the TypeScript Lambdas, the Astro + Pagefind frontend, the buildspec and all tests.
- The full loop works on the custom domain:
  1. Log in on the upload page.
  2. Drop a JPEG with IPTC "Horned Lark".
  3. It shows up at `/birds/horned-lark/`.
  4. Search finds "lark", and the sitemap lists the photo.
- Running `apply` a second time shows no diff. `destroy` leaves nothing behind.

## Ground rules

| Topic              | Decision                                                                                                                                                                                                                                                                                                                                                                                                                         |
| ------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Versioning         | **SemVer within 0.x until 1.0.0.** A new feature or a breaking change means a **minor** bump (0.N.0). A bug fix means a **patch** (0.N.M). Every breaking change is called out in CHANGELOG with upgrade notes. From M7 on, schema changes come with state upgraders.                                                                                                                                                            |
| Releases           | Merging the release-please pull request (see `RELEASING.md`) tags `v*` and creates a **GitHub release** with zipped binaries, SHA256SUMS and the manifest. There's **no GPG signing and no Terraform Registry publishing** for now. Milestones that only touch examples or CI don't cut a release.                                                                                                                               |
| Language parity    | Core-model features cover **Go and TypeScript**. Adapter kinds and entry-point kinds are **TypeScript-only** for 1.0.                                                                                                                                                                                                                                                                                                            |
| Network            | `apply` may need network access (npm/go module downloads in staging).                                                                                                                                                                                                                                                                                                                                                            |
| E2E                | Runs in an AWS account **with a Route53 hosted zone**, shared with other workloads, so everything is scoped by name, path and tag. Auth is GitHub OIDC. Triggers are manual, every other night and every update of the release pull request, which is merged automatically when the run and its checks pass. `destroy` always runs, and a tag-based sweeper cleans up leftovers. Every PR still runs the local acceptance tests. |
| Every milestone    | Includes tests first, acceptance tests, examples, `make generate` docs, a CHANGELOG entry, and green CI. It ends with a `plans/roadmap.md` status update.                                                                                                                                                                                                                                                                        |
| License            | Unchanged until a possible move to the rancher namespace.                                                                                                                                                                                                                                                                                                                                                                        |
| Templates are thin | Every decision a page makes (sorting, grouping, paths, image attributes, structured data, XML) lives in generated TypeScript. A template only imports a view model, loops over it and prints its fields.                                                                                                                                                                                                                         |

```mermaid
flowchart LR
  A["Phase A<br/>Foundation<br/>M5-M8"] --> B["Phase B<br/>Behavioral core<br/>M9-M14"]
  B --> C["Phase C<br/>Cloud skeleton<br/>M15-M17"]
  C --> D["Phase D<br/>Upload<br/>M18-M19"]
  D --> E["Phase E<br/>Processing<br/>M20-M23"]
  E --> F["Phase F<br/>Frontend<br/>M24-M27"]
  F --> G["Phase G<br/>1.0<br/>M28-M29"]
```

---

## Phase A: Foundation

### M5: Release pipeline and housekeeping → `v0.1.0`

- Release workflow:
  - Build the sidecar (Node + `make sidecar`) before goreleaser.
  - Drop the GPG import step and the `signs` block.
  - Keep checksums and the manifest.
- Delete `technical_blueprint.pdf`, and remove references to it in the README and `tools/pdftext`.
- Commit `plans/roadmap.md` and `plans/use-cases/bird-photography.md`. `plans/current.md` and the old hand-off notes stay local.
- BDD generator fixes:
  - Use sorted map keys so output is deterministic.
  - Use `strconv.Quote`/JSON escaping, in both Go and the TS sidecar.
- Write the CHANGELOG for 0.1.0, and update README status to "experimental".
- **Done when:** tagging `v0.1.0` produces a GitHub release with every platform zip.

### M6: Drift detection and integrity → `v0.2.0`

- Record a SHA for each generated file/symbol in state. `Read` detects hand edits, so the plan shows a diff instead of a silent overwrite.
- ~~Re-verify `spec_lock_id` on `arch_use_case`.~~ Deferred to M28: the use case doesn't receive the security policy that `spec_lock_id` hashes.
- Plan-time validation on every resource (names, domains).
- **Done when:** in an acceptance test, editing a generated file shows drift in the plan, and the next apply restores the file.

### M7: Import, schema versioning, determinism → `v0.3.0`

- `ImportState` for all resources.
- Every schema starts at `Version: 1`, with the upgrader scaffolding in place.
- An acceptance-test helper asserts that **apply twice gives an empty plan**. It is enabled for every existing test.
- **Done when:** import round-trips and determinism checks pass for every resource.

### M8: Project scaffolding (`arch_project`) → `v0.4.0`

- A new resource creates a project from an **empty directory**:
  - Go: `go.mod`
  - TS: `package.json`, `tsconfig.json`, the test runner and npm workspaces
- It uses a pinned dependency **version catalog**. Dependencies install in staging.
- Other resources may depend on `arch_project` instead of a pre-existing project.
- **Done when:** in acceptance tests, an empty dir plus `arch_project` plus one entity passes verification in both languages.

## Phase B: Behavioral core (Go + TS)

### M9: Entity fields → `v0.5.0`

- Typed fields (string, number, bool, time, list, map, entity ref), generated constructors and serialization tags.

### M10: Entity constraints and value objects → `v0.6.0`

- CEL constraints compile to validators.
- Typed domain errors.
- Value-object entities.

### M11: Typed port methods and fakes → `v0.7.0`

- Ports declare method signatures.
- The provider generates **in-memory fakes** for each port.
- Design change: adapters do not declare their own method stubs. Each port gets an `Unimplemented<Port>` beside it (gRPC style), which adapters embed (Go) or extend (TypeScript). Staging compiles the whole target, so stubs that had to match the port would make a port change fail before its adapters could follow. With `Unimplemented<Port>`, adding or removing a port method never breaks an adapter.

### M12: Use case execution (`steps` DSL) → `v0.8.0`

- Input and output types, plus a generated `execute`.
- Steps call port methods. CEL maps values and expresses conditions.
- Error-handling steps.
- Reuses the existing CEL→TS/Go compiler.
- Design (as built):
  - `ports = { PhotoStore = arch_port.photo_store.methods }` passes each called port's methods, so every call, argument and result is type-checked at plan time.
  - `steps` is an ordered list. A call step (`call`, `args`, `if_missing`) calls `deps[call].Method` and binds its result to the step name. A fail step (`when`, `fail`) fails when its CEL condition holds.
  - `result` maps every contract output to an expression; `<Name>Output` holds them.
  - Failures are `<Name>Error{Kind, Message}` with kinds `invalid_input`, `unauthorized`, `forbidden`, `not_found` and `conflict`; dependency errors pass through unchanged.
  - Not supported: conditional calls, loops and selecting entity fields.

### M13: Executable BDD → `v0.9.0`

- `arch_behavior_spec` and `arch_edge_scenarios` produce **real tests** that drive the use case against the fakes. No placeholder asserts remain.
- ~~`arch_use_case` re-verifies `spec_lock_id` against the spec it receives (moved from M6).~~ Deferred to M28: the use case still doesn't receive the security policy that `spec_lock_id` hashes.
- **Done when:** a deliberately wrong spec makes `apply` fail closed.
- Design (as built):
  - With steps, each scenario's test runs `Execute` against a `Fake<Port>` for each dependency a step calls; the others are nil (`undefined` in TypeScript).
  - `when` holds the input; its keys must be contract inputs.
  - `given` stubs what each call step's dependency returns, by step name: `present`, `absent` (optional results only), `error`, or a scalar literal. Calls of the same dependency are stubbed in order.
  - `then` holds `expect_success = "true"`, or `expect_error` (a failure kind, a broken invariant mapping to `invalid_input`, or a step given `error`), plus the expected scalar outputs on success. A scenario breaking an invariant must expect it.
  - TypeScript use cases whose ports come from another package keep placeholder tests: Node can't import a dependency's `.ts` fakes.

### M14: Composition root wiring → `v0.10.0`

- The root builds adapters, injects them into use cases and exposes a `cli` entry kind.
- **Done when:** a generated "hello" app runs locally ~~in both languages (`go run`, `node`)~~ with `node`. Entry kinds are TypeScript only, as the application is deployed as TypeScript.
- Design (as built):
  - `arch_composition_root` takes an optional `entry = { kind = "cli", use_case = "<UseCase>" }`. The use case must be wired in `use_cases` and have a generated `execute`; a Go provider rejects `entry`.
  - `app/<Name>.ts` gets `export async function main(args): Promise<number>` plus an `if (import.meta.main)` guard that sets `process.exitCode`, so importing the root (as `test/load.spec.ts` does) doesn't run it. Both are owned by the `main` symbol, so removing the entry removes them.
  - `main` reads JSON from `args[0]`, or stdin when it isn't a TTY; keys are snake_case on the wire and converted to camelCase for `<UseCase>Input` (and back for the output). It prints the output and returns 0, or prints `{"kind","message"}` to stderr and returns 1 (`internal` for errors other than `<UseCase>Error`, `invalid_input` for input that isn't JSON).
  - Whether the use case takes an input or returns an output is read from `application/<UseCase>.ts` by the sidecar (`DescribeExecute`), so the root follows the generated use case.
  - Scaffolded `tsconfig.json` files list `"types": ["node"]`, as TypeScript 7 loads no `@types` packages by default; the type check ignores the package until it is installed.

## Phase C: Cloud walking skeleton

### M15: Lambda HTTP entry point → `v0.11.0`

- `lambda_http` entry kind (Function URL event → use case → HTTP response, error→status mapping).
- Generated esbuild bundling config.
- **Done when:** the handler's unit tests pass locally.
- Design (as built):
  - One composition root is one Lambda function, serving one use case: `entry = { kind = "lambda_http", use_case = "<UseCase>" }` adds `export async function handler(event)` to `app/<Name>.ts`, with the event and response types inline so the project needs no `@types/aws-lambda`. Changing the kind replaces `handler` with `main` (each kind owns its symbol).
  - The input is the JSON body (base64 decoded when `isBase64Encoded`), or the query string without a body; snake_case keys as for `cli`. 200 with the JSON output, or 204 without an output. A `<UseCase>Error` responds `{"kind","message"}` with `ir.HTTPStatus` (400/401/403/404/409); anything else is logged with `console.error` and responds 500 `internal` with a generic message.
  - esbuild 0.28.2 is in the catalog's dev dependencies. The computed `bundle` attribute (set in `ModifyPlan`, so it is known at plan time; null unless `lambda_http`) gives `entry_point`, `out_file` (`dist/<Name>/index.mjs`), `handler` (`index.handler`) and the `npx --no esbuild … --platform=node --target=node24 --format=esm --main-fields=module,main` command. M16's `terraform_data` runs it and zips `out_file`.
  - The acceptance test drives the handler from source and from the bundle with plain node.

### M16: E2E harness _(no release: examples/CI only)_

- Bootstrap doc for the test account: OIDC role, permissions boundary, budget alarm.
- Gated `e2e.yml` workflow (`destroy` always runs, a sweeper by `arch-e2e` tag).
- Skeleton of `examples/use-cases/bird_photography` with both inner modules.
  - Infra: Lambda + Function URL + IAM.
  - `terraform_data` does the build/zip.
- **Done when:** e2e `GET /health` returns 200, and the workflow destroys everything afterwards.
- **As built:**
  - `docs/e2e-bootstrap.md` and `infra/bootstrap/` (Terraform, or the equivalent AWS CLI commands): GitHub OIDC provider, the `/arch-e2e-ci/arch-e2e-github` role, which only the `e2e` and `e2e-nightly` environments can assume, the permissions boundary it shares with every role a run creates, a budget alarm and account-wide S3 Block Public Access. State for the runs stays local on the runner.
  - `.github/workflows/e2e.yml`: nightly, manual and each release pull request update, one run at a time; builds before getting credentials, runs `make teste2e`, retries the destroy from leftover state, then `e2e-sweep.sh` deletes `arch-e2e=true` resources older than six hours.
  - `test/e2e` (`//go:build e2e`): `TestBirdPhotography` writes `terraform.tfvars.json` (name, region, tags, IAM path, boundary), applies, checks `/health` and an empty plan, and keeps its state when the destroy fails.
  - `bird_photography`: the application module (arch only, plus `terraform_data` and `archive_file`) generates a `Health` use case with no inputs and an `Api` composition root with a `lambda_http` entry, bundles it when a fragment's SHA-256 changes, removes `dist/` on destroy and zips the bundle. The infrastructure module deploys it: IAM role with the boundary, log group, `nodejs24.x` arm64 Lambda, function URL with both public permissions.
  - Verified locally without AWS: the application module applies, its zip's handler answers `200 {"status":"ok"}`, the second plan is empty and destroy leaves the target empty. The AWS half runs on the first E2E dispatch after merge.

### M17: Adapter-kind framework → `v0.12.0`

- A kind registry, with each kind's config schema validated at plan time.
- Kinds take their config from environment variables, add their SDK dependency to the catalog and get mock-based unit tests.
- Ships with one simple kind as the proof (e.g. `memory` or `http_json`).
- **As built:**
  - `internal/kinds`: the registry. A kind has settings (with defaults and bounds, checked at plan time by `ValidateConfig`), the environment variables it reads (`<NAME>_<KEY>`) and the port methods it implements, with their signatures.
  - `arch_adapter`: optional `kind` and `config`, computed `environment`. TypeScript only; a Go provider rejects `kind`. The kind's methods are generated as `override`s of `Unimplemented<Port>`, so the compiler checks the port declares them with the kind's signatures.
  - `http_json`: `Get(path)` (a 404 returns nothing) and `Post(path, body)` with `fetch`, `<NAME>_BASE_URL` and `timeout_ms` (default 10000). Its generated spec, `adapters/<Name>.spec.ts`, tests it against a fake `fetch`.
  - Example `adapter_http_json` and acceptance test `TestAdapterHTTPJSON`.
  - The catalog SDK dependencies move to M18, with the first kind that needs one (`@aws-sdk/client-s3`), so esbuild can treat `@aws-sdk/*` as external. (M18 needed none; see M18.)

## Phase D: Upload slice

### M18: S3 presign kind → `v0.13.0`

- `aws_s3_presign` kind and the `RequestUpload` use case.
- Infra: originals bucket + CORS.
- **E2E:** get a presigned POST, upload the fixture, the object exists.
- **As built:**
  - `aws_s3_presign`: `PostUrl()` and `PresignPost(file_name, content_type) -> map(string)`, an SDK-identical presigned POST signed with SigV4 using `node:crypto`. No AWS SDK, so no catalog dependency and no esbuild externals; the dependency mechanism moves to M21 (exifr), as `arch_project` declaring the kinds whose packages it installs. Settings `content_types`, `max_bytes`, `expires_seconds` and `key_prefix`; environment `<NAME>_BUCKET`, plus the `AWS_*` credentials Lambda sets. The generated spec includes a known-answer signature computed in Go, which a unit test checks against a vector from `@aws-sdk/s3-presigned-post`.
  - Entry key conversion now only touches identifier-like keys, so presigned fields (`Content-Type`, `X-Amz-Signature`) survive a `map(string)` output.
  - Example `adapter_s3_presign` and acceptance test `TestAdapterS3Presign`.
  - bird_photography: `UploadSigner` port, `OriginalsUpload` adapter, `RequestUpload` use case (JPEG-only invariants, core and edge scenarios) and a second composition root `Uploads` with its own Lambda function and URL, since an entry serves one use case. The bundles and functions are `for_each` maps. Infra: the private `<name>-originals` bucket with CORS for POST, and `s3:PutObject` on `uploads/*` for the uploads role.
  - E2E: get a presigned POST, upload a generated JPEG (S3 answers 204), the signer rejects a PNG with 400, and S3 rejects a tampered content type with 403. The object's processing is checked from M20 on.

### M19: Cognito auth kind → `v0.14.0`

- `aws_cognito_auth` kind (JWT verify) and auth on `lambda_http`.
- Infra: user pool + client, and a test user created via `terraform_data`.
- **E2E:** without a token → 401; with a token → upload succeeds.
- **As built:**
  - `aws_cognito_auth`: `Verify(token) -> optional map(string)`, RS256 JWT verification with `node:crypto` against the pool's JWKS (cached; an unknown `kid` refetches at most once a minute). Checks issuer, `token_use`, audience (`aud` for ID tokens, `client_id` for access tokens) and expiry. Setting `token_use` (`id` or `access`); environment `<NAME>_USER_POOL_ID` and `<NAME>_CLIENT_ID`. The generated spec signs tokens with keys it generates, offline.
  - `entry.auth` on `lambda_http`: the handler reads `Authorization: Bearer <token>`, calls the adapter's `verify`, and responds 401 `unauthorized` without valid claims. The sidecar imports the adapter into the composition root. The validator rejects `auth` on other entry kinds.
  - Example `adapter_cognito_auth` and acceptance test `TestAdapterCognitoAuth`.
  - bird_photography: `TokenVerifier` port and `UploaderAuth` adapter guard the `Uploads` entry; `RequestUpload`'s spec says `jwt_bearer`. Infra: the `<name>-uploaders` user pool (admin-created users, Lite tier), a public client with the password and SRP flows, and the optional `uploader` user, created by `aws_cognito_user` rather than `terraform_data`. Function URL CORS allows `authorization`.
  - Bootstrap: the permissions boundary allows `cognito-idp` on user pools tagged `arch-e2e=true`, so infra/bootstrap must be re-applied.
  - E2E: no token → 401, a forged token → 401 (after a real JWKS fetch), then sign in with `InitiateAuth` (`USER_PASSWORD_AUTH`) and upload with the ID token.

## Phase E: Processing slice

### M20: S3 events and DynamoDB → `v0.15.0`

- `lambda_s3_event` entry kind and the `aws_dynamodb_repository` kind.
- Infra: table + bucket notification.
- **E2E:** an upload creates a record.
- **As built:**
  - Step expressions accept string map literals (`{'key': value}`), so a use case can build a record from its inputs.
  - `aws_dynamodb_repository`: `Put(item)`, `Get(key) -> optional map(string)` and `List() -> list(map(string))` on a table of string attributes, with the hash key from the `key` setting (default `id`). It signs DynamoDB JSON requests with SigV4 via `node:crypto`, honours `AWS_ENDPOINT_URL_DYNAMODB`, and reads the table from `<NAME>_TABLE`. The generated spec runs against a fake endpoint.
  - `lambda_s3_event` entry: runs the use case once per record with `bucket` and the URL-decoded `key`. A `UseCaseError` is logged and the record skipped; other errors are collected and the handler throws `N of M records failed`, so Lambda retries the event. Its inputs aren't validated against the use case yet.
  - Example `composition_root_lambda_s3_event` and acceptance test `TestCompositionRootLambdaS3Event` (fake DynamoDB, signed `PutItem`, a skipped record, a failed record).
  - bird_photography: `PhotoTable` port, `PhotoRecords` adapter, `ProcessPhoto` use case and the `Processor` composition root. Infra: the `<name>-photos` table, the processor function (not public), and a bucket notification for `uploads/*.jpg|jpeg`.
  - E2E: after the upload, the photo's record appears in the table (polled for up to 150 seconds).

### M21: Image metadata → `v0.16.0`

- `image_metadata` kind (exifr): IPTC/XMP/EXIF extraction with fallbacks, species slug, `photoId = sha1(key)[0:12]`.
- **E2E:** the record has `species = "Horned Lark"`.
- **As built:**
  - The kind is `aws_s3_image_metadata`, and it reads the metadata itself instead of with exifr: like the other kinds, it uses only `node:crypto`. That moves the npm runtime dependency mechanism to M22 (sharp).
  - `Describe(bucket, key) -> map(string)`: a signed S3 GetObject (honours `AWS_ENDPOINT_URL_S3`), then the IPTC (Photoshop APP13), XMP and EXIF segments and the SOF size of the JPEG. The record has `photo_id` (`sha1(key)[0:12]`), `source_key`, `title`, `description`, `species` (the first keyword), `species_slug`, `keywords` (JSON), `taken_at` and, when present, `camera`, `lens`, `width` and `height`. Each value falls back IPTC → XMP → EXIF → the file name. Malformed metadata keeps what was read before it. Setting `fallback_slug` (default `bird`); no environment variables, since the bucket is a parameter.
  - The helpers are private static methods of the adapter class, because turning the kind off only regenerates the class.
  - Example `adapter_s3_image_metadata` and acceptance test `TestAdapterS3ImageMetadata`.
  - bird_photography: the `ImageMetadata` port and `PhotoMetadata` adapter. `ProcessPhoto` describes the photo and puts the whole description (step expressions can't select map keys), and returns it as `photo`.
  - E2E: the uploaded JPEG carries an IPTC title and keywords; the record under `sha1(key)[0:12]` has the title, `species = "Horned Lark"`, `species_slug = "horned-lark"`, the keywords and the size.

### M22: Image transforms → `v0.17.0`

- `image_transform` kind (sharp): 3 WebP variants (thumb, medium, full), rotate, keep ICC, strip GPS.
- arm64 native packaging.
- Infra: public bucket.
- **E2E:** 3 variants exist under `images/horned-lark/`, with no GPS data.
- **As built:**
  - The kind is `aws_s3_image_transform`. `Transform(bucket, key, photo) -> map(string)` gets the original with a signed S3 GetObject, and for each variant rotates it upright, shrinks it without enlarging, encodes WebP with no metadata (sharp's default, so no EXIF, GPS or XMP; sharp converts to sRGB rather than keeping the ICC profile) and puts it at `<key_prefix><species_slug>/<photo_id>-<variant>.webp` with an immutable `Cache-Control`. It returns `photo` plus `<variant>_key`, `_width` and `_height`. Settings `variants` (default `thumb:400,medium:1200,full:2400`), `quality` (80), `key_prefix` (`images/`), `fallback_slug` (`bird`); environment `<NAME>_BUCKET` for the destination.
  - sharp is loaded with `await import(name)`, so esbuild leaves it out, and the spec injects a fake resize, so the target project doesn't need sharp.
  - The npm runtime dependency mechanism: kinds declare `Dependencies` (sharp 0.35.6, from the catalog), shown in `arch_adapter`'s computed `dependencies`. `arch_composition_root` takes an optional `dependencies` map (checked as npm names and exact versions), and for a Lambda entry its `bundle` ends with an `npm install --prefix dist/<Name> --omit=dev --os=linux --cpu=arm64 --libc=glibc`, so the zip has the arm64 binaries whatever the build host is.
  - Example `adapter_s3_image_transform` and acceptance test `TestAdapterS3ImageTransform`.
  - bird_photography: the `ImageResizer` port and `PhotoImages` adapter. `ProcessPhoto` describes, transforms, then records the transformed photo; new scenario `core_unresizable`. Infra: the `<name>-images` bucket (private for now; CloudFront serves it in M25), `s3:PutObject` on `images/*`, and the processor gets 2048 MB and 60 seconds.
  - E2E: the test JPEG is 1600x1200 with an EXIF GPS position. The record has each variant's key and size (thumb 400, medium 1200, full 1600, as it isn't enlarged), and each WebP in the images bucket has the right content type and cache control, the right width, and no EXIF or XMP chunk.

### M23: Static-site build trigger → `v0.18.0`

- `aws_codebuild_trigger` kind (start a build only if idle).
- Infra: CodeBuild project with an **S3 zip source** (uploaded by `terraform_data`).
- **E2E:** one upload → exactly one successful build.
- **As built:**
  - The kind is `aws_codebuild_trigger`. `Start() -> map(string)` lists the project's builds (newest first), gets the `check_builds` most recent (default 5, at most 100) and, if one is `IN_PROGRESS` (which includes queued builds), returns `{started: "false", build_id}` without starting one. Otherwise it calls StartBuild and returns `{started: "true", build_id}`. An `AccountLimitExceededException` returns `started: "false"` with an empty `build_id` instead of failing the batch. It uses the CodeBuild JSON 1.1 API with `fetch` and SigV4 from `node:crypto` (sharing the signing code with `aws_dynamodb_repository`), and `AWS_ENDPOINT_URL_CODEBUILD` overrides the endpoint. Environment `<NAME>_PROJECT`.
  - Example `adapter_codebuild_trigger` and acceptance test `TestAdapterCodeBuildTrigger`.
  - bird_photography: the `SiteBuilder` port and `SiteBuild` adapter. `ProcessPhoto` starts a build after it records the photo; new scenario `core_unbuildable`. The application module zips the site source with `archive_file` into `dist/site-source.zip`, and the infrastructure module uploads it with `aws_s3_object` (keyed on its SHA-256) instead of a CLI call in `terraform_data`, so destroy and drift are Terraform's. For now the source is a placeholder `buildspec.yml` that counts the photo table's items; M24 replaces it with a `file_local` buildspec that runs the generated `Catalog`.
  - Infra: the private `<name>-sources` bucket, the `<name>-site` CodeBuild project (S3 source, no artifacts, `standard:7.0` small Linux, one build at a time, 10 minute timeout, `TABLE_NAME`), its role and log group, and the processor may list, describe and start its builds.
  - E2E: the `build` subtest waits until the project has a build and none is in progress, then expects exactly one build, which succeeded.

## Phase F: Frontend slice

### M24: Site data → `v0.19.0`

- Originally "whole-file templates": the provider would own non-AST files (`.astro`, `buildspec.yml`, CSS, config) with SHA drift detection. **Dropped:** those files aren't code, and arch isn't an omni provider. The example writes them with the [`rancher/file`](https://registry.terraform.io/providers/rancher/file) provider (`file_local`, `file_local_directory`), which rewrites a file edited by hand. CSS may become a supported language later.
- Instead: the site's build reads its data with generated code. A generated `ListPhotos` use case and a `Catalog` composition root with a `cli` entry, bundled into one file that plain node runs in CodeBuild.
- **E2E:** the build succeeds only if `Catalog` lists the uploaded photo.
- **As built:**
  - `arch_composition_root`'s `bundle` is now set for a `cli` entry too: the same esbuild command, with a null `handler` and no `dependencies` installed (they're for Lambda). `TestCompositionRootCLI` bundles the program and runs it alone with plain node; `TestCompositionRootLambdaHTTP` expects a cli bundle without a handler.
  - bird_photography: `ListPhotos` (PhotoTable `List`, scenarios `core_listed` and `core_unreadable`) and `Catalog`, bound to `PhotoRecords`. `terraform_data.catalog` bundles it and copies it into `site/`, made by `file_local_directory`, beside a `file_local` `buildspec.yml`. The site source zip is that directory. The buildspec (Node 24 on `standard:8.0`) exports the role's credentials with `aws configure export-credentials`, since the generated adapters only read credentials from the environment (until M28, which reads the container credentials endpoint and drops the export), runs `node catalog.mjs '{}'` and fails unless the list is non-empty. The project's environment comes from the `PhotoRecords` environment output.
  - Fix: staging skips target entries removed while it copies them. Terraform destroys resources concurrently, so a `terraform_data` provisioner deleting `dist/` made an arch resource fail with "failed to copy repository to staging".

### M25: Astro site + CloudFront → `v0.20.0`

- Astro site: species and photo pages, with data from `Catalog`. The site's files (pages, config, buildspec) are written with the file provider.
- A buildspec that syncs to the public bucket.
- Infra: CloudFront + OAC + rewrite function.
- **E2E:** `/birds/horned-lark/` returns 200 with the image.
- **As built:**
  - No provider change. The site's sources (`package.json` pinning Astro, `astro.config.mjs`, a layout, the home, species and photo pages, and `photos.mjs`, which reads `photos.json`) live in the example's application module and are written into `site/` with a `file_local` per file (`fileset`), beside the M24 buildspec and `catalog.mjs`. They're hand-written, since non-code files aren't arch's job.
  - The buildspec writes `photos.json` with `Catalog`, runs `npm install` and `astro build`, syncs `dist/` to the site bucket (deleting stale pages but never `images/`) and invalidates the distribution. The M24 check that the list is non-empty is gone: the e2e checks the pages instead.
  - Infra: the images bucket is also the site bucket. A CloudFront distribution (default domain, `PriceClass_100`, the managed CachingOptimized policy) reads it through an origin access control, with a bucket policy that allows only that distribution. A viewer-request CloudFront function maps `/x/` and `/x` to `/x/index.html`. The CodeBuild role may list, get, put and delete the bucket's objects, and invalidate the distribution, and its environment gets `SITE_BUCKET` and `SITE_DISTRIBUTION_ID`. New output `site_url`. The custom domain and its certificate are M26.
  - The e2e boundary gets `CloudFrontE2ESite`: CloudFront on distributions, origin access controls and `arch-e2e-*` functions, without a tag condition (see `docs/e2e-bootstrap.md`). It needs a bootstrap apply.
  - E2E: the `site` subtest fetches the home, species (with and without the trailing slash) and photo pages through CloudFront until they show the photo's image and alt text, then fetches each WebP variant.

### M26: SEO, custom domain, search → `v0.21.0`

- `ImageObject` JSON-LD, alt text, `sitemap.xml`, robots.txt.
- Pagefind index + search bar.
- Infra: ACM (us-east-1) + Route53 on the hosted zone.
- **E2E:** on the custom domain, the sitemap lists the photo, the JSON-LD parses and Pagefind finds "lark".
- Split in two: M26a (SEO and search) needs no new AWS permissions; M26b (the custom domain) needs an ACM grant in the e2e boundary and a bootstrap apply.
- **As built (M26a):**
  - No provider change. The site's sources gain hand-written Astro endpoints for `sitemap.xml` (every page, with an image entry for each photo's full image) and `robots.txt` (allow all, with the sitemap's address). The photo page has `ImageObject` JSON-LD (name, caption, absolute content and thumbnail URLs, width, height, keywords) and shows the description and keywords. Every page has a description, a canonical link and the Pagefind search box at the top.
  - Absolute URLs come from Astro's `site`, which `astro.config.mjs` reads from `SITE_URL`. The infrastructure sets it in the CodeBuild environment to the distribution's address (the custom domain in M26b).
  - The buildspec runs `npx pagefind --site dist` (Pagefind is pinned in `package.json`) after the Astro build, so the sync publishes the index and the search UI under `/pagefind/`. Pagefind indexes each page's `main`.
  - E2E: the `site` subtest also checks the photo page's JSON-LD, that the sitemap lists the photo page and its full image, that robots.txt points to the sitemap, and that a search for "lark" through the published index finds the photo page. The search runs `test/e2e/testdata/pagefind_search.mjs` with node, which loads the site's `pagefind.js` the way the search box does.
- **As built (M26b):**
  - No provider change. The example gains optional `domain` and `hosted_zone_name` variables (both or neither). With them, the infrastructure module's `domain.tf` requests an ACM certificate for the domain in us-east-1 through the `aws.us_east_1` provider (now a required alias of the module), validates it through DNS records in the zone, gives the distribution the domain as its alias with the certificate (SNI, `TLSv1.2_2021`), and points `A` and `AAAA` alias records at the distribution. `SITE_URL` and the `site_url` output use the domain. Without them, nothing changes.
  - Boundary: `ACMRequestTaggedCertificates` (request and tag only with `arch-e2e=true`), `ACME2ECertificates` (describe, list tags, tag and delete only tagged certificates) and `acm:ListCertificates`. The existing Route53 grant already covers the validation and alias records under the e2e domain. It needs a bootstrap apply before it merges.
  - E2E: with `E2E_DOMAIN` set, the test passes `domain = <run id>.<E2E_DOMAIN>`; the `domain` subtest checks `site_url`, and the `site` subtest's checks then run on the custom domain over its certificate.

### M26c: Site presenter → `v0.22.0`

- **Goal:** the bird site's pages hold no logic. M25 and M26a left sorting, grouping, paths, image attributes, JSON-LD and the sitemap's XML in hand-written JavaScript (`site/src/photos.mjs`, the endpoints and the pages' frontmatter). A new resource, `arch_presenter`, generates that code, with its tests, from HCL. It's the presenter of Clean Architecture, in the interface adapters layer: it maps a use case's output to view models.
- **Design:**
  - `arch_presenter` generates `presenters/<Name>.ts` and `presenters/<Name>.spec.ts`. The class `<Name>` takes the use case's `<UseCase>Output` and the site's address, and has one method per view. It's pure: no I/O.
  - The output (`output`, a `list(map(string))` of the use case) is decoded into the entity given by `entity` (name, domain, fields, and the record key of its id), through the entity's `fromJSON`. Each string is turned into the field's type (`Number` for int and double, `JSON.parse` for lists and maps, `"true"` or `"false"` for bool). There are no silent zero values: a record missing a required value (unset, null or empty), or with a value that doesn't parse as its field's type, throws an error naming the record and every such value, then the entity's `validate` runs when it has one, so a bad record fails the site's build instead of printing an empty page. An optional field without a value is `undefined`. Checking records when they're written, so a bad record never reaches the table, is M26d. The presenter value-imports the entity and type-imports the output.
  - `sort_by`, `group_by`, `params` and every field are CEL over the entity, as `<entity>.<field>` (such as `photo.title`, and `photo.id`), and `site`, the site's address without a trailing slash. Field types come from the entity; optional fields read as their zero value. The CEL subset is the use case steps' one (no macros, indexes or division), with field selection on the entity and the strings extension's `join` for lists of strings.
  - `sort_by` at the top level orders the entities (strings by UTF-16 code units, as CEL compares them, so the spec's expected values agree; numbers numerically; `false` before `true`; stable). A view's `group_by` makes one row per group, in first-seen order, where the entity is the group's first; its `sort_by` then orders the rows. A grouped view's `items` gives the fields of each of the group's entities, as a nested list.
  - A view with `params` returns what Astro's `getStaticPaths` takes: `{ params, props }`, where props are the view's fields. Field names are snake_case in HCL and camelCase in TypeScript; view names become method names (`species_pages` becomes `speciesPages`).
  - Kinds, hard-coded TypeScript tested by hand-written specs that fail when the code is mutated, as for adapter kinds: `object` (one row, over `site` only), `sitemap_xml` (the view's `sources` name other views and the fields holding each row's absolute address and image; it returns a `Response` with the XML and `application/xml`) and `robots_txt` (allow all, with the `sitemap` field; `text/plain`). A view's `json_ld` block with `kind = "schema_org_image_object"` adds a `jsonLd` field: the `ImageObject` JSON-LD of its fields, with empty values left out, `width` and `height` as numbers, and `<` escaped so it can't close the script element.
  - The generated spec checks every CEL view against expected values that the provider computes by evaluating the same CEL in Go over a generated fixture (three records, two in the same group, one without its optional fields), so the generated TypeScript and CEL can't disagree.
  - `source` (optional) adds a static `fromSource()` for a site's build, which reads the output from a JSON file (`json_file`, relative to the working directory) and the address from an environment variable (`site_url_env`, else `site_url`) once, and an exported const object named after the presenter (`sitePresenter`) with one function per view. Astro pages export its functions directly: `export const getStaticPaths = sitePresenter.speciesPages;`, `export const GET = sitePresenter.sitemapXml;`.
  - TypeScript only for 1.0, like adapter kinds: a Go project fails at plan time. `presenters` is a layer in the dependency rule and the type-check, at the depth of the adapters.
  - The bird example keeps `ListPhotos` returning `list(map(string))`: returning `list(Photo)` would need the steps DSL to map lists, a separate change. `Photo` becomes an `arch_entity`, and the presenter decodes the records into it at the boundary.
  - The site gets the presenter as an esbuild bundle, like `catalog.mjs`: a `terraform_data` bundles `presenters/SitePresenter.ts` (with the entity it imports) into `site/src/presenter.mjs`, and the site's source zip depends on it, since CodeBuild only gets the site directory. No `.ts` is copied into `site/`.
  - Example HCL:

    ```hcl
    resource "arch_presenter" "site" {
      name     = "SitePresenter"
      use_case = arch_use_case.list_photos.name
      output   = "photos"
      entity = {
        name   = arch_entity.photo.name
        domain = arch_entity.photo.domain
        fields = arch_entity.photo.fields
        id     = "photo_id"
      }
      sort_by = "photo.title"
      source  = { json_file = "photos.json", site_url_env = "SITE_URL", site_url = "http://localhost:4321" }
      views = [
        { name = "home", kind = "object", fields = { title = "'Bird Photography'", canonical = "site + '/'" } },
        {
          name     = "species_pages"
          group_by = "photo.species_slug"
          sort_by  = "photo.species"
          params   = { species = "photo.species_slug" }
          fields   = { title = "photo.species", canonical = "site + '/birds/' + photo.species_slug + '/'" }
          items    = { href = "'/birds/' + photo.species_slug + '/' + photo.id + '/'", label = "photo.title" }
        },
        {
          name    = "photo_pages"
          params  = { species = "photo.species_slug", photo = "photo.id" }
          fields  = { title = "photo.title", keywords = "photo.keywords.join(', ')", image_url = "site + '/' + photo.full_key" }
          json_ld = { kind = "schema_org_image_object", fields = { name = "photo.title", content_url = "site + '/' + photo.full_key" } }
        },
        {
          name = "sitemap_xml"
          kind = "sitemap_xml"
          sources = [
            { view = "home", loc = "canonical" },
            { view = "species_pages", loc = "canonical" },
            { view = "photo_pages", loc = "canonical", image = "image_url" },
          ]
        },
        { name = "robots_txt", kind = "robots_txt", fields = { sitemap = "site + '/sitemap.xml'" } },
      ]
    }
    ```

  - The bird site's `src/photos.mjs` goes away; the pages and endpoints only import, loop and print. A test of the example fails if `site/src` gets a script with logic or a frontmatter that declares a function.
- **E2E:** unchanged: the `site` subtest's checks (pages, JSON-LD, sitemap, robots.txt, search) pass on pages built from the generated presenter.
- **As built (M26c):**
  - `arch_presenter` (TypeScript only; a Go project fails at plan time) generates `presenters/<Name>.ts` and `presenters/<Name>.spec.ts` as designed. The validator compiles every expression with CEL against the entity's fields at plan time. The spec checks each view against values CEL computes in Go over a three-record fixture. It also has decode tests: for each field, a record missing it (when required) and a record with a value that doesn't parse must throw. Hand-written specs of the kinds (`sitemap_xml`, `robots_txt`, `schema_org_image_object`) fail when their code is mutated, and so do the decode mutations in the provider's tests.
  - Decoding is strict, so no zero values reach a page. An int must be an integer, and a double must be a finite decimal number (`0x10` is rejected). A bool must be `"true"` or `"false"`, and a `list(string)` must be a JSON array of strings. The error reads `<Presenter>: record "<id>" is not a valid <Entity>: missing a, b; invalid c` (`#<n>` when the record has no id), and then the entity's `validate()` runs if it has one. The check is duck-typed, since only entities with constraints have it.
  - The bird example: `Photo` is an `arch_entity` with 15 fields. `ListPhotos` still returns `list(map(string))`. `SitePresenter` has the views `home`, `species_tiles`, `species_pages`, `photo_pages`, `sitemap_xml` and `robots_txt`. A `terraform_data` bundles it with esbuild into `site/src/presenter.mjs`; it reruns when the entity's or presenter's fragments change, and the site's source zip depends on it. The pages import `sitePresenter` and export its functions (`getStaticPaths`, `GET`), so `site/src/photos.mjs` is gone. The home page's title and description come from the `home` view.
  - The hand-written site files went from 280 lines to 193, and the lines of logic (sorting, grouping, paths, image attributes, JSON-LD, sitemap XML) from about 121 to none. `TestBirdSiteSourceHasNoLogic` (`test/e2e/site_source_test.go`, no build tag, so it runs without AWS) fails if a script in `site/src` has anything but comments, imports and `export const <name> = <imported value>;`, or if an Astro component's frontmatter declares a function (the `function` keyword or an arrow). Against the old sources it flags 85 lines.
  - `TestPresenterSite` (acceptance, [`presenter_site`](../examples/use-cases/presenter_site)) generates a presenter into a TypeScript project, runs its spec, checks the views through `fromSource`, checks that a bad record fails with its name and fields, checks drift, and checks that destroy removes it.
  - Checked locally without AWS: the application module applied to an empty directory (40 resources, `npm test` 145 passing, `tsc` clean, a second plan empty). An `astro build` from a sample `photos.json` gave the same files as the old site, except for the deviations below. A record missing `species` failed the build with `SitePresenter: record "p3" is not a valid Photo: missing species`.
  - Deviations from the design and from the M26a site: strings sort by UTF-16 code units, not `localeCompare`. The sitemap lists `/`, then the species pages, then the photo pages (in `sources` order), where the old one interleaved them. JSON-LD leaves out empty values (an empty `keywords`). `json_ld` is a view attribute. `source` exports one const object per presenter, not functions per view. The use case must be in the same target as the presenter. The spec's fixture may break the entity's own constraints, as it is built from field types only.
  - Records are still only checked when they're read. M26d checks them when they're written.

### M26d: Record checks → `v0.23.0`

- **Goal:** a record that isn't a valid entity never reaches the photo table. M26c fails the site's build on a bad record; M26d makes `ProcessPhoto` reject it, as an `invalid_input` failure listing the fields, before anything is written.
- **Design:**
  - `arch_entity` generates a decoder from a `map(string)` record: `fromRecord` (a static method in TypeScript) and `<Name>FromRecord` (Go). It uses the presenter's decoding rules (required values present; int, double, bool and lists parsed strictly) and then the entity's constraints, and returns or throws a typed error listing the missing and invalid fields. `arch_presenter` then calls it instead of decoding records itself.
  - `arch_use_case` gets an `entities` input, the attributes of the entities its steps check (as `ports` gives the methods), and a `check` step: `{ name = "...", check = "<value>", entity = "<Entity>" }` decodes a `map(string)` value with the entity's decoder. When the decoder fails, `Execute` fails with `invalid_input` and the decoder's message, so the fields are listed.
  - The bird example's `ProcessPhoto` checks the metadata record against a `PhotoMetadata` entity before `Transform`, and the photo record against `Photo` before `Put`.
  - The BDD and scenario generators accept `map(string)` givens for call steps, so a scenario can give a record that fails a check and expect `invalid_input`.
- **E2E:** unchanged; a scenario of `ProcessPhoto` covers an upload with bad metadata.
- **As built (M26d):**
  - `arch_entity` generates `<Name>RecordError` (with `missing` and `invalid` lists, and the message `missing a, b; invalid c`) and the decoder: `static fromRecord(record, idKey = "id")` in TypeScript, `<Name>FromRecord(record map[string]string, idKey string) (*<Name>, error)` in Go (a value object takes no id key). A key that is absent or `""` is missing, and the id comes first. Ints are decimal integers within ±(2^53-1), doubles finite decimal numbers, bools `"true"` or `"false"`, times strict RFC 3339 (with a real calendar date), and lists, maps and references JSON. After the fields parse, the decoder runs the constraints, so it returns the entity's `<Name>ValidationError` for the first one that fails. `validator.CheckRecord` applies the same rules in the provider. Generator tests check that the TypeScript decoder, the Go decoder and the validator agree on a table of records.
  - `arch_presenter`'s `decode` calls `<Entity>.fromRecord(record, "<id>")` and keeps its error prefix (`<Presenter>: record "<id>" is not a valid <Entity>: <reason>`). The decode mutations in the provider's tests now mutate the entity's decoder, and the presenter's spec still catches each one.
  - `arch_use_case` takes `entities`, a map from entity name to `{ kind, id_key, fields, constraints }`, where `kind`, `fields` and `constraints` are the `arch_entity`'s attributes and `id_key` (default `id`) names the record key holding the id. A check step is `{ name, check, entity }`: `check` is any expression of type `map(string)`, and it can't set `when`, `args` or `if_missing`. The generated `Execute` imports the entity from the domain and, on a decoder error, fails with `invalid_input` and `<label> is not a valid <Entity>: <message>`, where the label is the step result or input the check reads, or else the step's name. The decoded entity is discarded: the use case goes on with the record.
  - The BDD compiler parses a scenario's given for a `map(string)` result as the JSON object of the record, and simulates each check with `validator.CheckRecord`. A scenario whose record fails a check must expect `invalid_input` or the check step's name, or the plan fails with the message, such as `described is not a valid Photo: missing species, so Execute fails with invalid_input`. The generated scenario tests (TypeScript and Go) then also assert the failure's message. A check after a `fail` step, or of a record that isn't a step result or a map literal of literals and inputs, isn't simulated, and its scenario asserts only the kind.
  - `TestUseCaseChecks` (acceptance, [`use_case_checks`](../examples/use-cases/use_case_checks), Go and TypeScript) generates a use case with a check step, runs the generated scenario tests and a hand-written test of the decoder and `Execute`, checks that a scenario expecting success for a bad record fails the plan, and checks that destroy leaves the target empty.
  - The bird example: `ProcessPhoto` checks `metadata` against `PhotoDescription` (step `valid_metadata`, before `Transform`) and `images` against `Photo` (step `valid_photo`, before `Put`). `PhotoDescription` has the metadata adapter's 11 fields and a `safe_slug` constraint (no `/` or `..` in `species_slug`, which names the images' folder). Its scenarios give the metadata and images as JSON records, and `core_bad_metadata` (missing species), `core_unsafe_slug` (breaks the constraint) and `core_unsized` (an image without a width) fail the checks. The processor's bundle now also rebuilds when either entity's fragments change.
  - Checked locally without AWS: the application module applied to an empty directory (41 resources, `npm test` 152 passing, `tsc` clean, a second plan empty). That's M26c's 40 resources plus `PhotoDescription`, and its 145 tests plus the three new scenarios in the `ProcessPhoto` and `ProcessPhotoInput` suites and `PhotoDescription.ts`'s module load.
  - Deviations from the design: the entity is `PhotoDescription`, not `PhotoMetadata`, which is the metadata adapter's name. A reference to a value object is checked to be a JSON object, but its fields aren't (a TypeScript value object's constructor may still throw for them). Times are strict RFC 3339, where the presenter used `Date.parse`, so the bird `Photo`'s `taken_at` stays a string (the metadata adapter gives EXIF times without a zone). The presenter now always applies the entity's constraints, where it duck-typed `validate()`. Entities generated by an older provider lack the decoder, so `Read` reports their fragments as removed and the first apply regenerates them.

### M27: Upload page → `v0.24.0`

- **Goal:** a generated upload page. The photographer signs in with Cognito SRP, drops JPEGs, and each one is checked in the browser and sent to the originals bucket with a presigned POST. The existing processor, site build and CloudFront then publish it. This is **the full loop**.
- **Design:**
  - **A `browser` entry kind** on `arch_composition_root`, beside `lambda_http`, `lambda_s3_event` and `cli`. It takes one `use_case` and a new optional `sign_in` adapter (valid with `browser` only, the way `auth` is valid with `lambda_http` only).
    - Validation: the `sign_in` adapter's port declares `SignIn(username string, password string)` returning an optional `string`. The use case's inputs are among `token`, `file_name`, `content_type`, `size` (int) and `file_url`, all strings except `size`, like the `lambda_s3_event` rule, and `token` is required with `sign_in`. Every bound adapter, and the `sign_in` one, is of a kind marked browser-safe in the registry (a new `Browser` flag). The M18 SigV4 kinds aren't, since browser code can't import `node:crypto`.
    - The generated `app/<Name>.ts` starts with `/// <reference lib="dom" />`, so staging type-checks the DOM without changing the scaffold's tsconfig. It exports `attributes(env)`, which runs at build time in Node (the Astro frontmatter) and returns `{ "data-arch-root": "<Name>", "data-env-<VAR>": value, … }` for every environment variable the bound adapters read, and `mount(root)`, which reads them back from the element's dataset in the browser and builds the adapters with that `env` directly (never `process.env`). Every value is public: the pool id, client id and signer URL.
    - `mount` renders a sign-in form (labelled Username and Password, a "Sign in" button; a wrong password shows "Wrong username or password"), keeps the token only in memory, then a drop zone (a `<label>` with a `role=button` area and `<input type=file multiple>`, for drag-and-drop and the picker) and a `<ul aria-live=polite>` with one `<li data-status=queued|uploading|done|failed data-file=… data-key=…>` per file. A failed file shows `kind: message`.
    - Files run one at a time. Each gets `file_url = URL.createObjectURL(file)`, revoked afterwards, with `file_name`, `content_type` and `size` from the `File`. An invariant (such as `jpeg_only`) fails the file without a network call. An `unauthorized` failure clears the token, shows the sign-in form again and keeps the remaining files queued. There's no token refresh in M27.
    - The logic is a pure state machine (`reduce(state, event)` and `run(state, deps)`) under a thin DOM layer. The generated spec (node:test on Node 24, which has `Blob`, `URL.createObjectURL` and `FormData`) tests it with fake adapters; Playwright tests the DOM end to end, so there's no jsdom.
    - `bundle` is set for `browser`: `esbuild app/<Name>.ts --bundle --platform=browser --format=esm --target=es2022`, with no dependencies installed (browser kinds have none).
  - **Kind `aws_cognito_srp`** (TypeScript, browser-safe, no dependencies). `SignIn(username, password)` resolves to the ID token (the access token with `token_use = "access"`), resolves `undefined` on `NotAuthorizedException` or `UserNotFoundException`, and rejects any other challenge than `PASSWORD_VERIFIER` (such as `NEW_PASSWORD_REQUIRED` or MFA) and any other error. Env keys `user_pool_id` and `client_id`; the region and pool name come from the pool id. It runs SRP-6a as Cognito does (the 3072-bit RFC 5054 prime, g = 2, Cognito's padding, HKDF with "Caldera Derived Key", the HMAC claim and the unpadded-day timestamp) with BigInt and WebCrypto, against `cognito-idp.<region>.amazonaws.com` (`InitiateAuth` and `RespondToAuthChallenge`). A known-answer test comes from a Go reference implementation with `math/big` in the provider's tests, as the M18 SigV4 one does, including a vector where the padding adds a leading zero byte.
  - **Kind `aws_s3_presigned_upload`** (TypeScript, browser-safe). `Send(token, file_name, content_type, file_url)` POSTs `{file_name, content_type}` with `Authorization: Bearer <token>` to env `signer_url` (the existing Uploads function), where a 401 resolves `undefined` (the use case's `if_missing = "unauthorized"`) and a 400 rejects with its message. It then fetches the `blob:` URL and POSTs a form to S3 with the signed fields first and the file last, rejecting with S3's code and message on anything but 201 or 204, and resolves the object key. Setting `timeout_ms` (default 120000).
  - **The bird example:** ports `UploaderSignIn` and `PhotoSender`, adapters `UploaderSrp` and `OriginalsSender`, an `UploadPhoto` spec and use case (invariants `jpeg_only`, `file_name_length`, `jpeg_extension` and `max_size`; one call step with `if_missing = "unauthorized"`) and an `UploadPage` composition root with the `browser` entry. A `terraform_data` bundles it into `site/src/upload.mjs`, like `presenter.mjs`. The page `site/src/pages/upload/index.astro` is thin: its frontmatter spreads `attributes(process.env)` on a `div`, and its client script is one import and `mount();`. It's `noindex`, and a `searchable` prop on the layout keeps it out of the Pagefind index. The site's environment gains `user_pool_id`, `client_id` and `signer_url`.
  - **The guard** (`test/e2e/site_source_test.go`) learns client `<script>` elements: inline JSON-LD, an inline script loaded from `src`, or a bundled script whose body is named imports from relative `.mjs` files and exactly one call of an imported name with literal arguments. Anything else fails, so the only code the browser runs is generated.
  - **Infrastructure:** CORS on the originals bucket and the Uploads function URL narrows to the site's origin. CodeBuild gets the pool, client and signer URL (through a `site_settings` local, since adding the URL to `settings` would be a cycle through the Uploads function). A `terraform_data` starts a CodeBuild run at apply, so `/upload/` exists before any upload and template changes are published (the site must build with zero photos). A new `upload_page_url` output. Once the Go e2e signs in with SRP, `ALLOW_USER_PASSWORD_AUTH` goes.
- **E2E:** a Playwright script (`test/e2e/testdata/upload_page.mjs`, the `playwright` library only, Chromium cached in CI), run from Go like `pagefind_search.mjs`. It signs in with a wrong password and then the right one, drops a PNG (rejected in the browser, with no request to the signer), then the Horned Lark JPEG, and checks every request went to Cognito, the Uploads function or the originals bucket. The existing processing, images, build and site subtests then follow that key. The Go sign-in moves to SRP and checks that password sign-in fails.
- **Decisions:** SRP is hand-rolled on WebCrypto, not `amazon-cognito-identity-js` (maintenance mode, over 100 KB) or `USER_PASSWORD_AUTH` (the password leaves the browser, and a weaker flow stays enabled); the KAT and the live e2e cover it. Config reaches the browser as data attributes printed at build time, not a `config.json`, esbuild `--define` or Vite env. The file is a `blob:` URL string, so the core model, CEL and Go are unchanged. One use case per entry plus `sign_in`, which is session plumbing. Token refresh and CSP headers are later.
- **PRs:** 27a client script guard; 27b `browser` entry kind; 27c `aws_cognito_srp`; 27d `aws_s3_presigned_upload`; 27e bird wiring and infrastructure; 27f Playwright e2e; 27g drop password sign-in and close out.
- **As built (27a):** `TestBirdSiteSourceHasNoLogic` also checks each Astro component's `<script>` elements, after the frontmatter (a tag ends at the first `>` outside quotes and braces, so `set:html={jsonLd}` is part of it). A script with attributes other than the two inline shapes fails, since Astro doesn't bundle it. `TestSiteSourceGuard` has 21 client script cases, from the page's import and `mount();` to an npm import, two calls, an arrow, a DOM query, a variable argument and a top-level `await`. The bird site's existing scripts (the Pagefind UI and the photo page's JSON-LD) pass.
- **As built (27b):**
  - `arch_composition_root`'s `entry` takes `kind = "browser"` and an optional `sign_in` (an adapter name; only a `browser` entry takes it), with no schema version bump. The entry generates `app/<Name>.ts` and its spec `app/<Name>.spec.ts`, which the composition root owns (destroy and a change of kind remove it). `bundle` runs `npx --no esbuild app/<Name>.ts --bundle --platform=browser --format=esm --target=es2022 --outfile=dist/<Name>/<Name>.mjs`, with a null `handler`.
  - The kinds registry has a `Browser` flag, set on `http_json` only so far. A browser-safe kind's adapter declares `static readonly environment`, the variables it reads, so the page knows what to pass it. The page constructs an adapter with `env` when it has that property, and with no arguments otherwise (a hand-written one).
  - Checks at apply, in staging: the use case's inputs are among `token`, `file_name`, `content_type`, `size` and `file_url`; it takes `token` exactly when the entry has `sign_in`; and no adapter the page constructs (its bindings and `sign_in`) imports a `node:` module. The rule is on imports rather than on the kind, so a hand-written adapter that imports nothing from `node:` passes. The `SignIn(username, password)` signature is checked by staging's type check of the page, not by the provider.
  - `attributes(env)` prints `data-env-<variable>` in lowercase, and only for the variables `env` sets; `mount` reads them back with `getAttribute`. The page's `run` takes `dispatch` and the use case as parameters, so the spec drives it with a fake use case: one file at a time, `unauthorized` signing out and queueing the file again, other failures failing the file with `kind: message`, and the `blob:` URL revoked after each run. The spec runs on Node 24 and uses its `File` and `URL.createObjectURL`.
  - Deviations from the design: the drop zone is a `<label data-drop-zone>` wrapping the picker, without `role=button`, and the picker has no `accept` (the use case's invariants check the type). The example [`composition_root_browser`](../examples/use-cases/composition_root_browser) binds `http_json` and a hand-written sign-in adapter, since the sign-in and upload kinds come in 27c and 27d. `TestCompositionRootBrowser` checks the page, the `environment` output, that the bundle imports no `node:` module and that its `attributes` runs in plain Node, the project suite, an empty second plan, and that destroy leaves the target empty.
- **SRP evaluation (27b, decided before 27c):** the browser side stays hand-rolled (`aws_cognito_srp`, no dependencies), and the Go e2e uses a library.
  - `aws-amplify` v6 (`aws-amplify/auth` `signIn` and `fetchAuthSession`, 6.22.3) was tried: it bundles for browsers with esbuild (no `node:` imports) and works in Node 24 against a fake `fetch` (`InitiateAuth` with `SRP_A`, then `RespondToAuthChallenge` with the claim). Against it: it would be the first npm package a kind's generated code imports statically, so staging and the target would have to install it (112 MB of `node_modules`) where every kind so far runs on the platform alone; the page bundle grows by 137 KB minified (41 KB gzipped); it keeps global state (`Amplify.configure`, and a signed-in user must sign out before signing in again) and stores tokens in `localStorage` unless given another store, where the design keeps the token in memory; and specs can only fake the global `fetch`, not inject one as the other kinds do. `amazon-cognito-identity-js` is in maintenance mode and needs `Buffer` polyfills.
  - So 27c writes SRP-6a on BigInt and WebCrypto as designed. Its known-answer vectors (a fixed `a`, salt, `B`, secret block and timestamp, including a case where the padding adds a leading zero byte) are recorded from `aws-amplify` with its random source stubbed, an implementation independent of ours, instead of from a Go reference written alongside it; the live e2e then checks it against Cognito.
  - The Go e2e (27g) signs in with `github.com/alexrudd/cognito-srp/v4` in the test module, through `InitiateAuth` and `RespondToAuthChallenge` as today. `AdminInitiateAuth` isn't used, so the bootstrap's permissions boundary doesn't change.
- **As built (27c):**
  - The `aws_cognito_srp` kind implements `SignIn(username, password) -> optional string`, with the `Browser` flag, a `token_use` setting (`id` or `access`, default `id`) and the environment keys `user_pool_id` and `client_id`. The adapter imports nothing: it calls `InitiateAuth` (`USER_SRP_AUTH`, `SRP_A`) and `RespondToAuthChallenge` (`PASSWORD_VERIFIER`) with `fetch`, computes SRP-6a over the RFC 5054 3072-bit group with `BigInt`, and SHA-256, HMAC and HKDF with `crypto.subtle`. Its constructor takes the environment, `fetch`, a random source and a clock, so the spec injects them.
  - A wrong password (`NotAuthorizedException`) or unknown user (`UserNotFoundException`) resolves `undefined`; any other challenge (MFA, a new password) rejects with "unsupported challenge", and other errors reject with the action, status, type and message. A `B` that is zero modulo `N` rejects.
  - The spec's two known-answer vectors were recorded from `aws-amplify` 6.22.3's SRP helper with its random source and clock stubbed: one where `A`, `B`, `S`, `u` and the salt all need a leading zero byte, one where none do, and a timestamp with a one-digit day. The generator's unit test also runs the spec against seven mutations (no leading zero, a zero-padded day, a wrong HKDF info, an unpadded salt, no pool name in `x`, a wrong `k`, a misread wrong-password error) and checks each fails. There is no Go reference implementation; the live e2e (27f, 27g) checks it against Cognito.
  - The example [`adapter_cognito_srp`](../examples/use-cases/adapter_cognito_srp) binds it as a `browser` entry's `sign_in`. `TestAdapterCognitoSRP` checks the adapter, the `environment` output, the page's bundle and its `attributes`, the project suite with `token_use` `id` and then `access`, empty plans, and that destroy leaves the target empty.
- **As built (27d):**
  - The `aws_s3_presigned_upload` kind implements `Send(token, file_name, content_type, file_url) -> optional string`, with the `Browser` flag, a `timeout_ms` setting (default 120000, at most 900000) and the environment key `signer_url`. The adapter imports nothing: it posts `{"file_name", "content_type"}` to the signer with the token as a bearer token, reads the file from `file_url` with `fetch` (a `blob:` URL in the page), and posts a `FormData` with the signer's fields first and the file last to the bucket. It resolves to the signer's `key` field. Its constructor takes the environment and `fetch`, so the spec injects them.
  - One `AbortSignal.timeout` covers the whole send (the signer, the read and the upload), so `timeout_ms` bounds what the uploader waits for one photo.
  - A 401 from the signer resolves `undefined`, which the use case's `if_missing` turns into `unauthorized`. A 400 rejects with the signer's message; other signer statuses, an answer without a string `url`, string `fields` or a `key`, a file it can't read, an S3 error (with the XML `Code` and `Message`) and the timeout reject with messages naming the file.
  - The example [`adapter_s3_presigned_upload`](../examples/use-cases/adapter_s3_presigned_upload) binds it, with `aws_cognito_srp` as `sign_in`, to a `browser` entry running `UploadPhoto`. `TestAdapterS3PresignedUpload` checks the adapter, the `environment` output, the page's bundle and its `attributes`, the project suite with the default and a 5000 ms timeout, empty plans, and that destroy leaves the target empty.
- **As built (27e):**
  - The bird example's application module has the `UploaderSignIn` and `PhotoSender` ports, the `UploaderSrp` (`aws_cognito_srp`, `token_use = "id"`) and `OriginalsSender` (`aws_s3_presigned_upload`) adapters, the `UploadPhoto` spec (the four invariants, and scenarios for a sent photo, each invariant and a signed-out sender) and use case, and the `UploadPage` root with the `browser` entry. `terraform_data.site_upload` runs the root's `bundle.command` and copies the bundle into the site as `src/upload.mjs`. The `site_source` output's environment merges `PhotoRecords`', `UploaderSrp`'s and `OriginalsSender`'s, so its keys are `table`, `user_pool_id`, `client_id` and `signer_url`.
  - The page is `site/src/pages/upload/index.astro`, as designed, with its client script inside the layout. The layout's `searchable` prop (default true) prints `data-pagefind-body` or nothing: Astro prints a boolean data attribute as `="true"` or `="false"`, and Pagefind indexes a page with `data-pagefind-body="false"`, so the layout passes `""` or `undefined`. A local build with an empty `photos.json` renders the home page with no tiles and the upload page with the three `data-env-*` attributes, and Pagefind indexes one page.
  - Infrastructure: the originals bucket's CORS and the Uploads function URL's allow only `https://<site domain>`; the API's URL stays open to any origin. The CodeBuild project's environment resolves `site_source.environment` through `merge(local.settings, { signer_url = <Uploads function URL> })`, inline rather than a `site_settings` local. Deviation: `local.settings` named the project with `aws_codebuild_project.site.name`, so the project's environment couldn't read the settings without depending on itself; that is why it used `{ table = … }` before. The name is now `local.site_project` (`"<name>-site"`), which both the project and the settings use, so the settings no longer depend on the project.
  - `terraform_data.site_build` runs `aws codebuild start-build` (with the region from `aws_region`) when the project is created and whenever the source zip's hash or the project changes, without waiting. A photo recorded while it runs doesn't start another build (`SiteBuild` sees it running), so it is published with the next build. The `upload_page_url` output is `<site_url>/upload/`.
  - The e2e changes the design put in 27f moved here, since the apply-time build changes what the existing `build` subtest sees: a new `site build` subtest waits up to 15 minutes for the apply's build, checks it is the only build and succeeded, then checks the empty home page and the upload page's attributes, `noindex`, bundled script and absence from the search index. The test stops if that build doesn't finish. `testBuild` leaves out the builds that existed before the upload, by ID, and checks exactly one new build succeeded. The e2e workflow only runs on `main`, so this PR can't run it.
- **As built (27f):**
  - `test/e2e/testdata/upload_page.mjs` drives headless Chromium with the `playwright` library (pinned in `test/e2e/testdata/package.json`, no test runner), and the new `upload page` subtest (`test/e2e/upload_page_test.go`) runs it with node, like `pagefind_search.mjs`. The subtest takes over the upload: the `upload` subtest now checks the signer only (its form fields, the PNG 400 and the tampered content type 403) and no longer posts the JPEG, and processing, images, build and site follow the key the page uploaded.
  - The script reads the signer's host from the page's `data-env-originals_sender_signer_url` and the bucket's from the signer's answer. Every request must go to the site, Cognito, the signer or the bucket and succeed, except Cognito's refusal of the wrong password, which must be its one 400 (`RespondToAuthChallenge`). A failed `/favicon.ico` is ignored. Page errors and console errors fail the run, except the browser's "Failed to load resource" lines, which the request checks already cover. It needs a `POST` to the bucket.
  - The PNG is dropped through a `DataTransfer`, so the page's drop handler runs; the JPEG goes through the picker. Deviation: the design expected `jpeg_only` for the PNG, but a use case's input validation reports the first failing invariant in name order, so `horned-lark.png` fails with `jpeg_extension`, and the script asserts that.
  - A local run of the page while writing this PR found that the browser kinds' adapters called `fetch` as a method of the adapter (`this.#fetch(...)`), which browsers refuse with "Illegal invocation" and Node allows. #84 fixed the generators and made their specs' fake `fetch` refuse it too.
  - The E2E workflow installs the script's packages, caches Playwright's Chromium by the lockfile, installs its system libraries, and keeps the script's screenshot and trace as an artifact when the job fails.
- **As built (27g):**
  - The Go e2e signs in with SRP: `signIn` calls `InitiateAuth` (`USER_SRP_AUTH`) and `RespondToAuthChallenge` (`PASSWORD_VERIFIER`) over HTTP with no AWS credentials, as before, with the SRP values from `github.com/alexrudd/cognito-srp/v4` (v4.1.0, in `test/go.mod`). The bird example's user pool client drops `ALLOW_USER_PASSWORD_AUTH` and keeps `ALLOW_USER_SRP_AUTH` and `ALLOW_REFRESH_TOKEN_AUTH`, and the `upload` subtest checks that `USER_PASSWORD_AUTH` fails with 400 `InvalidParameterException`.
  - The library writes the claim's `TIMESTAMP` hour on a 12-hour clock. A live check against a scratch user pool found Cognito accepts timestamps up to two days off, so this doesn't matter.
  - Getting the e2e green also fixed the apply's site build start (#87, #90): IAM may not have propagated the project role's policy yet, so CodeBuild refuses the first build while queued. `start-site-build.sh` retries such builds for up to three minutes, deciding from the build's phases (CodeBuild reports a refused build `IN_PROGRESS` in `COMPLETED` for a moment). The `site build` subtest leaves out builds refused before they ran (#89).
  - The full loop passed on main (manual E2E run 49984379355) and on the 0.19.1 release PR: sign in on the upload page, drop a PNG (refused in the browser) and the Horned Lark JPEG, then processing, images, one build for the upload, and the photo on `/birds/horned-lark/`, in the sitemap and in search.
  - Known gap, moved to M28 ("No photo left unpublished"): `aws_codebuild_trigger` skips starting a build while one is queued or running, so a photo uploaded during a site build, including the apply-time one, isn't published until the next build, which may never come. The e2e waits for the apply-time build to finish before uploading, so it doesn't hit this.

## Phase G: 1.0

### M28: Hardening → `v0.25.0`

- ~~Performance: faster staging copies, npm/go caches.~~ Done: measured and closed; see "Performance" below.
- ~~Polished error messages.~~ Done: the provider block rejects an empty `target_path` ("Missing Target Path") and an unsupported `language` ("Unsupported Language"). Diagnostic summaries are Title Case and name the problem instead of a generic "Configuration Error": "Unsupported Language" for a kind, entry or presenter on a Go target, with how to fix it, and "Invalid Module". Errors that can only come from a provider bug say so and link the issue tracker.
- ~~Docs for every resource and kind.~~ Done: see "Docs" below.
- ~~Upgrade-path tests from v0.20+ states.~~ Done: `TestUpgrade` (`test/upgrade/basic`) downloads the v0.22.0 release (or `ARCH_UPGRADE_FROM`; v0.20.0 until 0.22.0 made `security_policy` required), applies five of its own examples with its binary, covering every resource that generates code plus an adapter kind and an entry kind, then checks the current build plans no changes and destroys them.
- ~~`arch_use_case` re-verifies `spec_lock_id` against the spec it receives (moved from M6 and M13).~~ Done: `arch_use_case` takes a `security_policy` with the data source's shape, and recomputes the lock ID from its name, domain, security policy, contract, scenarios and invariants, in validation and before generating, and rejects a mismatch with "Spec Lock ID Mismatch". Both compute it through `internal/provider/specmodel`. It was opt-in at first (0.20.0, 0.21.0); since 0.22.0 it is required, so every use case checks its lock ID (a breaking change, allowed before 1.0.0).
- ~~A compatibility policy doc (what 1.x promises about schema and generated code).~~ Done: see "Docs" below.
- ~~The AWS adapter kinds read the container credentials endpoint (CodeBuild, ECS, EKS Pod Identity) when the environment has no credentials, so a build needs no `aws configure export-credentials`.~~ Done: see "As built" below.
- ~~No photo left unpublished. `aws_codebuild_trigger` skips starting a build while one is queued or running, so a photo recorded during a build (including the apply-time one from 27e) only appears with the next upload's build, which may never come. Fix either way: the site build checks for records newer than its own list when it finishes and starts one more build, or the processor queues a follow-up build (for example a flag the running build reads at the end) instead of skipping.~~ Done: see "No photo left unpublished, as built" below.

**As built (so far):** the AWS-signing kinds (`aws_dynamodb_repository`, `aws_s3_image_metadata`, `aws_s3_image_transform`, `aws_s3_presign`, `aws_codebuild_trigger`) share a `#credentials()` method. It uses `AWS_ACCESS_KEY_ID` and the rest of the environment when set, as before. Otherwise it fetches `AWS_CONTAINER_CREDENTIALS_RELATIVE_URI` from `169.254.170.2`, or `AWS_CONTAINER_CREDENTIALS_FULL_URI` (HTTPS or a local host only) with `AWS_CONTAINER_AUTHORIZATION_TOKEN` or `_TOKEN_FILE`, and keeps the credentials until 5 minutes before they expire. `aws_s3_presign` takes a `fetch` as its third constructor argument for it. Each kind's generated spec has a shared "container credentials" block, and mutations of the method fail it. The bird example's buildspec no longer exports the credentials, so the e2e build exercises the endpoint.

**Performance:** measured on the bird application module (about 30 resources, a TypeScript target of 104 files and 83 MB with `node_modules`): the whole apply takes 22 seconds on a laptop. Each change's staging copy takes about 20 ms, because it links `node_modules`, `vendor` and `.terraform` instead of copying them; the dependency rule 3 ms; verifying (the type check and `npm test`) about 1 second; and the commit 1 ms. So staging copies need no work; verifying is most of the time, and it is the point of the provider. With `TF_LOG=DEBUG`, the provider logs how long each change waited for the target's lock, and how long staging, verifying and committing took. The bird e2e deploys in about 11 minutes, mostly AWS, which is fast enough, so there are no npm or Go module caches in CI for now.

No photo left unpublished, as built: neither option above. A build can't start its own follow-up while the project's concurrent build limit of 1 holds it, and both options left a window where a photo could be missed. Instead `aws_codebuild_trigger` gained `read_phase` (where the buildspec reads the data, default `INSTALL`) and `wait_seconds` (default `0`, so existing users see no change). With a wait, a build in progress counts only before `read_phase` and with no failed phase. Otherwise `start` checks every 10 seconds until such a build is running or it starts one, and the limit refuses every other caller's StartBuild, so only one follow-up starts. It rejects after `wait_seconds`, and the S3 event is retried. The DynamoDB repository's scans read consistently, so the follow-up build sees the record. The bird example sets `read_phase = "BUILD"` and `wait_seconds = "600"`, and gives the processor 720 seconds. The e2e uploads a second photo once the first upload's build is in `BUILD`, checks it is recorded while that build runs, and checks the two builds run one after the other and that the site shows both photos.

**Docs:** the provider index describes the apply pipeline and who owns the generated code, and the examples show kinds and entries (#93). Each adapter kind and each entry kind has a guide (#99, #100), and tests fail when a kind has no guide. The provider index and the README link the adapter kind and entry kind overviews. The compatibility policy guide (`docs/guides/compatibility.md`) says what a release promises about configuration, state, generated code, pinned versions and supported tool versions; it's linked from the index and the README.

### M29: Release candidates → `v1.0.0`

- Tag `v1.0.0-rc.N` until the full bird e2e passes on **3 consecutive runs**, then release **`v1.0.0`**. Any e2e run of `main` counts (the schedule every other night, a manual run, or the release pull request's run), since GitHub delays or skips scheduled runs; a failed run starts the count again. A scheduled run that is skipped because `main` already passed counts as neither.
- The release workflow tags a candidate each time the release pull request's e2e run passes, and publishes it as a prerelease. With release auto-merge paused and a `Release-As: 1.0.0` footer, the 1.0.0 release pull request collects candidates until it's merged (see `RELEASING.md`).

## Later (post-1.0)

- Templates as a supported language: `.astro` files generated through `@astrojs/compiler`, and CSS. Until then the example writes them with the file provider, and they stay thin (see the ground rules).

---

## Tracking

- `plans/roadmap.md`: this document, committed and updated at the end of each milestone.
- [`plans/use-cases/bird-photography.md`](use-cases/bird-photography.md): requirements for the reference application, committed. The source PDF is not committed.
- `plans/current.md`: local session hand-off, gitignored.

## Status

| Milestone                                 | Release | Status                                     |
| ----------------------------------------- | ------- | ------------------------------------------ |
| M5 Release pipeline and housekeeping      | v0.1.0  | Merged (ships in v0.7.0)                   |
| M6 Drift detection and integrity          | v0.2.0  | Merged (ships in v0.7.0)                   |
| M7 Import, schema versioning, determinism | v0.3.0  | Merged (ships in v0.7.0)                   |
| M8 Project scaffolding                    | v0.4.0  | Merged (ships in v0.7.0)                   |
| M9 Entity fields                          | v0.5.0  | Merged (ships in v0.7.0)                   |
| M10 Entity constraints and value objects  | v0.6.0  | Merged (ships in v0.7.0)                   |
| M11 Typed port methods and fakes          | v0.7.0  | Merged                                     |
| M12 Use case execution                    | v0.8.0  | Merged                                     |
| M13 Executable BDD                        | v0.9.0  | Merged                                     |
| M14 Composition root wiring               | v0.10.0 | Merged                                     |
| M15 Lambda HTTP entry point               | v0.11.0 | Merged                                     |
| M16 E2E harness                           | none    | Merged                                     |
| M17 Adapter-kind framework                | v0.12.0 | Merged                                     |
| M18 S3 presign kind                       | v0.13.0 | Merged                                     |
| M19 Cognito auth kind                     | v0.14.0 | Merged                                     |
| M20 S3 events and DynamoDB                | v0.15.0 | Merged                                     |
| M21 Image metadata                        | v0.16.0 | Merged                                     |
| M22 Image transforms                      | v0.17.0 | Merged                                     |
| M23 Static-site build trigger             | v0.18.0 | Merged                                     |
| M24 Site data                             | v0.19.0 | Merged                                     |
| M25 Astro site + CloudFront               | v0.20.0 | Merged                                     |
| M26 SEO, custom domain, search            | v0.21.0 | Merged                                     |
| M26c Site presenter                       | v0.22.0 | Merged                                     |
| M26d Record checks                        | v0.23.0 | Merged                                     |
| M27 Upload page                           | v0.24.0 | Merged                                     |
| M28 Hardening                             | v0.25.0 | In progress (container credentials merged) |
| M29 Release candidates                    | v1.0.0  | Not started                                |
