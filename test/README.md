# Testing Guide

terraform-provider-arch has three test tiers. None uses `terraform-plugin-testing`, and no test builds HCL with string interpolation.

| Tier           | Location                                              | What runs                                                                                                        | Command                                 |
| -------------- | ----------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- | --------------------------------------- |
| **Unit**       | `internal/provider/<resource>/<resource>_test.go`     | The framework methods, called in-process with memory clients injected                                            | `make test`, or `make dt t=TestName`    |
| **Acceptance** | `test/<resource>/<case>/<case>_test.go` (this module) | A real `terraform` binary applies `examples/use-cases/<name>` to a copy of a fixture                             | `make testacc`, or `make et t=TestName` |
| **E2E**        | `test/e2e/` (`//go:build e2e`)                        | A real `terraform` binary generates `examples/use-cases/bird_photography` and deploys it to the AWS test account | `make teste2e`, or the E2E workflow     |

## Requirements

- Terraform 1.16 or later. The use-cases require `>= 1.16.0`; modern `terraform init` skips dev-overridden providers, so the unpublished `matttrach/arch` is never looked up in the registry. The dev shell (`.dev/flake.nix`) pins 1.17.3.
- Go 1.26 and `gotestsum`.
- Node 24 or later, for the TypeScript sidecar bundle and the `ts_target` suite.

`make build` builds the sidecar bundle (`internal/ast/ts_ast/sidecar/dist/bundle.js`, which is `go:embed`ed) and then the provider into `./bin`. `make testacc` and `make et` build first.

## Unit tier

Each resource and data source has its own package, so the test helpers can use short names (`getCreateRequest`, `getFragmentsValue`) without colliding.
There is one test function per framework method (`Metadata`, `Schema`, `Create`, `Read`, `Update`, `Delete`), each a table of cases:

- `fit`: the function in test, a resource with `code_client.MemoryCodeClient` and `workspace_client.MemoryWorkspaceClient` injected (`newFit(language, verifyErr, seeds...)`),
- `have`: the framework request, built from Go maps,
- `want`: the framework response, compared with `cmp.Diff`,
- `check`: side effects on the memory clients (was the symbol written or removed, was staging committed).

The memory code client gives fragments deterministic line ranges, so `id` and `fragments` are asserted exactly. `docs/boilerplate` has a complete, testable stub to start a new resource from.

## Acceptance tier

```text
test/
  go.mod  .terraformrc  util.go  summarize.sh
  fixtures/go_target/  fixtures/ts_target/   # seed target repositories, see fixtures/README.md
  <resource>/<case>/<case>_test.go
  data/<id>/                                  # gitignored, one directory per test run
```

### Dev overrides

`test/.terraformrc` points `matttrach/arch` at `../../../bin`, relative to `examples/use-cases/<name>` (Terraform's working directory in these tests). Tests pass it as `TF_CLI_CONFIG_FILE`, so your global `~/.terraformrc` is never used or changed.

### Lifecycle of a test

1. `util.GetID()` generates a unique run id.
2. `util.Setup(t, id, "test/data")` creates the isolated `test/data/<id>` directory.
3. `util.CopyFixture` copies a fixture to `test/data/<id>/target`. The fixtures themselves are never modified.
4. `util.GetTerraformOptions` points Terraform at the use-case, with `target_path` and `language` variables, a local backend in `test/data/<id>/tfstate`, `TF_DATA_DIR`, `TF_CLI_CONFIG_FILE` and `-no-color`.
5. `terraform.InitAndApplyE`, then the assertions.
6. A deferred `util.TearDown` destroys and deletes `test/data/<id>`.

### Assertions in every case

1. The expected generated files exist (`util.CheckFileExists`).
2. The generated target passes its own suite (`util.RunTargetSuite`: `go test ./...` or `npm test`). This is the product's core promise.
3. A second plan has no changes (`util.AssertEmptyPlan`, which logs the plan if it isn't empty).
4. An explicit `terraform.DestroyE` removes the generated fragments, and the files left empty.

### Catalogue

| Test                                                                     | Use-case                                     | Language       | Fixture                                   |
| ------------------------------------------------------------------------ | -------------------------------------------- | -------------- | ----------------------------------------- |
| `TestEntityBasic` (`entity/basic`)                                       | `entity_basic`                               | go             | `go_target`                               |
| `TestEntityTypescript` (`entity/typescript`)                             | `entity_basic`                               | typescript     | `ts_target`                               |
| `TestPortBasic` (`port/basic`)                                           | `port_basic`                                 | go             | `go_target`                               |
| `TestPortTypescript` (`port/typescript`)                                 | `port_basic`                                 | typescript     | `ts_target`                               |
| `TestUseCaseBasic` (`use_case/basic`)                                    | `use_case_basic`                             | go             | `go_target`                               |
| `TestUseCaseTypescript` (`use_case/typescript`)                          | `use_case_basic`                             | typescript     | `ts_target`                               |
| `TestAdapterBasic` (`adapter/basic`)                                     | `adapter_basic`                              | go             | `go_target`                               |
| `TestAdapterTypescript` (`adapter/typescript`)                           | `adapter_basic`                              | typescript     | `ts_target`                               |
| `TestAdapterHTTPJSON` (`adapter/http_json`)                              | `adapter_http_json`                          | typescript     | none: `arch_project` scaffolds the target |
| `TestAdapterS3Presign` (`adapter/s3_presign`)                            | `adapter_s3_presign`                         | typescript     | none: `arch_project` scaffolds the target |
| `TestAdapterCognitoAuth` (`adapter/cognito_auth`)                        | `adapter_cognito_auth`                       | typescript     | none: `arch_project` scaffolds the target |
| `TestAdapterCognitoSRP` (`adapter/cognito_srp`)                          | `adapter_cognito_srp`                        | typescript     | none: `arch_project` scaffolds the target |
| `TestAdapterS3PresignedUpload` (`adapter/s3_presigned_upload`)           | `adapter_s3_presigned_upload`                | typescript     | none: `arch_project` scaffolds the target |
| `TestAdapterS3ImageMetadata` (`adapter/s3_image_metadata`)               | `adapter_s3_image_metadata`                  | typescript     | none: `arch_project` scaffolds the target |
| `TestAdapterS3ImageTransform` (`adapter/s3_image_transform`)             | `adapter_s3_image_transform`                 | typescript     | none: `arch_project` scaffolds the target |
| `TestAdapterCodeBuildTrigger` (`adapter/codebuild_trigger`)              | `adapter_codebuild_trigger`                  | typescript     | none: `arch_project` scaffolds the target |
| `TestPresenterSite` (`presenter/site`)                                   | `presenter_site`                             | typescript     | none: `arch_project` scaffolds the target |
| `TestCompositionRootBasic` (`composition_root/basic`)                    | `composition_root_basic`                     | go             | `go_target`                               |
| `TestCompositionRootTypescript` (`composition_root/typescript`)          | `composition_root_basic`                     | typescript     | `ts_target`                               |
| `TestCompositionRootCLI` (`composition_root/cli`)                        | `composition_root_cli`                       | typescript     | none: `arch_project` scaffolds the target |
| `TestCompositionRootLambdaHTTP` (`composition_root/lambda_http`)         | `composition_root_lambda_http`               | typescript     | none: `arch_project` scaffolds the target |
| `TestCompositionRootLambdaS3Event` (`composition_root/lambda_s3_event`)  | `composition_root_lambda_s3_event`           | typescript     | none: `arch_project` scaffolds the target |
| `TestCompositionRootBrowser` (`composition_root/browser`)                | `composition_root_browser`                   | typescript     | none: `arch_project` scaffolds the target |
| `TestUseCaseDependencyRule` (`use_case/dependency_rule`)                 | `use_case_basic`                             | go, typescript | `go_target`, `ts_target`                  |
| `TestUseCaseInvariants` (`use_case/invariants`)                          | `use_case_invariants`                        | go, typescript | `go_target`, `ts_target`                  |
| `TestUseCaseEdge` (`use_case/edge`)                                      | `use_case_edge`                              | go, typescript | `go_target`, `ts_target`                  |
| `TestUseCaseDrift` (`use_case/drift`)                                    | `use_case_basic`                             | go, typescript | `go_target`, `ts_target`                  |
| `TestImport` (`import/basic`)                                            | `entity_basic`, `composition_root_basic`     | go, typescript | `go_target`, `ts_target`                  |
| `TestProjectBasic` (`project/basic`)                                     | `project_basic`                              | go, typescript | none: the target doesn't exist            |
| `TestEntityFields` (`entity/fields`)                                     | `entity_fields`                              | go, typescript | none: `arch_project` scaffolds the target |
| `TestEntityConstraints` (`entity/constraints`)                           | `entity_constraints`                         | go, typescript | none: `arch_project` scaffolds the target |
| `TestPortMethods` (`port/methods`)                                       | `port_methods`                               | go, typescript | none: `arch_project` scaffolds the target |
| `TestUseCaseSteps` (`use_case/steps`)                                    | `use_case_steps`                             | go, typescript | none: `arch_project` scaffolds the target |
| `TestUseCaseBDD` (`use_case/bdd`)                                        | `use_case_bdd`                               | go, typescript | none: `arch_project` scaffolds the target |
| `TestUseCaseChecks` (`use_case/checks`)                                  | `use_case_checks`                            | go, typescript | none: `arch_project` scaffolds the target |
| `TestBehaviorSpecRules` (`behavior_spec/rules`)                          | `behavior_spec_rules`                        | n/a            | `go_target`                               |
| `TestMultiRepoAliases` (`multi_repo/aliases`)                            | `multi_repo`                                 | go, typescript | `go_target`, `ts_target`                  |
| `TestMultiRepoMonorepo` (`multi_repo/monorepo`)                          | `multi_repo`                                 | go             | `go_target`                               |
| `TestMultiRepoCrossRepo` (`multi_repo/cross_repo`)                       | `cross_repo`                                 | go             | `go_target` (twice)                       |
| `TestBirdSiteSourceHasNoLogic` (`e2e/site_source_test.go`, no build tag) | none: reads `bird_photography`'s site source | n/a            | none                                      |
| `TestUpgrade` (`upgrade/basic`)                                          | five: see [below](#upgrade-tests)            | go, typescript | the baseline's `go_target`, or none       |

The entity tests also apply a second entity in the same domain and assert that the first entity's `id` doesn't change.
The adapter tests also check that the adapter builds on `Unimplemented<Port>` and declares it implements its port.
The http_json adapter test checks the adapter calls `fetch` with the configured timeout, has a generated spec and that the `environment` output names its base URL variable, and runs the project suite. It removes the kind and checks the adapter is a stub again, the spec is removed, the environment is null, the suite still passes and the plan is empty.

The s3_presign adapter test checks the adapter signs with `node:crypto` under the configured policy (content types, size, expiry and key prefix), has a generated spec and that the `environment` output names its bucket variable, and runs the project suite, whose spec includes a known-answer test of the signature. It removes the kind and checks the adapter is a stub again, the spec is removed, the environment is null, the suite still passes and the plan is empty.

The cognito_auth adapter test checks the adapter verifies tokens with `node:crypto` against the user pool's keys, has a generated spec and that the `environment` output names its user pool and client variables, and runs the project suite, whose spec signs tokens with generated keys. It drives the `lambda_http` handler, whose entry sets `auth`, and expects 401 `unauthorized` for a request without a bearer token and with another scheme, and that a second plan is empty. Then it removes `auth` and checks the handler no longer uses the adapter and answers 200, and that destroy leaves the target empty.

The cognito_srp adapter test checks the adapter signs in with `USER_SRP_AUTH` without importing Node's modules, returns the ID token, has a generated spec and that the `environment` output names its user pool and client variables. It bundles the `browser` entry's page, which constructs the adapter with the environment, checks the bundle imports nothing from `node:` and that `attributes` carries both variables, and runs the project suite, whose spec checks the SRP signature against known answers recorded from Amplify. Then it sets `token_use = "access"`, checks the adapter returns the access token and the suite still passes, and that destroy leaves the target empty.

The s3_presigned_upload adapter test checks the adapter implements `Send` without importing Node's modules under the default 120000 ms deadline, has a generated spec and that the `environment` output names the signer URL variable alongside the sign-in adapter's. It bundles the `browser` entry's page, which constructs both adapters with the environment, checks the bundle imports nothing from `node:` and that `attributes` carries the three variables and nothing else, and runs the project suite, whose spec checks the signer request, the form's field order and the errors against a fake `fetch`. Then it sets `timeout_ms = 5000`, checks the adapter's deadline changes and the suite still passes, and that destroy leaves the target empty.

The s3_image_metadata adapter test checks the adapter reads JPEG metadata with `node:crypto` and the configured fallback slug, has a generated spec and that the `environment` output is empty (the bucket is a parameter), and runs the project suite, whose spec describes JPEGs it builds with IPTC, XMP and EXIF metadata and includes a known-answer test of the signature. It removes the kind and checks the adapter is a stub again without the metadata reader, the spec is removed, the environment is null, the suite still passes and the plan is empty.

The s3_image_transform adapter test checks the adapter signs S3 requests with `node:crypto`, uses the configured variants, quality and key prefix, and loads sharp at run time, that it has a generated spec, and that the `environment` output names the destination bucket variable and the `dependencies` output is sharp at the catalog's version. It runs the project suite, whose spec resizes with a fake, and checks the target doesn't depend on sharp. It removes the kind and checks the adapter is a stub again, the spec is removed, both outputs are null, the suite still passes and the plan is empty.

The codebuild_trigger adapter test checks the adapter signs CodeBuild requests with `node:crypto`, checks the configured number of recent builds before it starts one and waits the configured seconds for a build past the configured phase, has a generated spec and that the `environment` output names its project variable, and runs the project suite, whose spec covers a build before and past the read phase, a started build, the account's build limit, waiting and its deadline, and a known-answer test of the signature. It removes the kind and checks the adapter is a stub again, the spec is removed, the environment is null, the suite still passes and the plan is empty.

The presenter site test checks the presenter has a method per view, `fromSource` and the `galleryPresenter` object, that it owns the class, the object and its generated spec, and runs the project suite. It then imports the presenter with plain node from a directory holding a `photos.json`, as a site's build would, and checks the photo pages (sorted by title, with route params, numbers, joined keywords and `ImageObject` JSON-LD), the grouped species page, the sitemap and robots.txt. It runs it again over a `photos.json` with a record missing a required value and one that isn't a number, and checks node fails with the presenter's error naming the record and both values. It removes the source and checks `fromSource` and the object are removed, the suite still passes and the plan is empty, and that destroy leaves the target empty.

The lambda_s3_event composition root test drives the generated handler, and then its esbuild bundle with plain node, with S3 event notifications against a fake DynamoDB endpoint (`AWS_ENDPOINT_URL_DYNAMODB`). It checks that the `aws_dynamodb_repository` adapter sends a signed `PutItem` of the map literal item, with the record's key URL decoded, that a record failing an invariant is skipped, and that a failed write makes the handler throw after the other records. It also checks the `environment` output, runs the project suite, and checks that a second plan is empty and destroy leaves the target empty.

The browser composition root test checks the generated page references the DOM library, exports `attributes`, `mount`, `reduce` and `run`, constructs its adapter with the environment read from the page and never reads `process.env`, and has a spec of its state machine. It checks the `environment` output, runs the `bundle` output's esbuild command and checks the browser bundle imports no `node:` module and has no handler, then imports the bundle with plain node and checks `attributes` carries only the variables the adapters read. It runs the project suite, and checks that a second plan is empty and destroy leaves the target empty.

The project test starts from a target directory that doesn't exist and checks that destroy leaves it empty.
The entity fields test checks the generated fields, runs the project suite (which type checks the entities), then adds a field and checks the entity is regenerated in place with an empty plan after.
The entity constraints test checks the generated `Validate` methods, value object constructors and validation error types, then adds a hand-written test to the target that checks each constraint fails with the right error, and runs the project suite. It removes that test, drops the entity's constraints and checks the validation error type is removed.
The port methods test checks the port declares its methods beside `Unimplemented<Port>`, that it has a fake and that the adapter builds on `Unimplemented<Port>`. It adds a hand-written test that drives the fake and checks the adapter fails as not implemented, and runs the project suite. It removes that test, drops the methods and checks the fake is removed, the suite still passes and the plan is empty.
The composition root tests also check that the generated file passes the adapter to the use case constructor. The target suite compiles it, so a wrong binding fails the test.
The cli composition root test also runs the `bundle` output's esbuild command, copies the bundle out of the project and runs it with plain node, and checks it prints the use case's output. The lambda_http composition root test switches the entry to `cli` and checks the bundle has no handler.
The dependency rule test adds a hand-written domain file that imports `adapters/`, and checks that the apply fails and leaves the target untouched.
The invariants test checks that the use case file declares the `<Name>Input` type with its predicates and validate method, and that the test file holds the input test. The target suite runs that test, so a generated predicate that disagrees with CEL on any scenario fails the test.
The edge test checks that the use case test holds a case for each core scenario and each edge scenario, bound to the spec by `edge_lock_id`. The target suite runs them all.
The behavior spec rules test checks that passing CEL rules give a stable `spec_lock_id`, and that a false or invalid rule fails the plan.
The bird site source test guards the thin templates: every script under the bird example's `modules/application/site/src` may only hold comments, imports and `export const X = y.z;` re-exports, and no Astro frontmatter may declare a function (`function` or `=>`). An Astro component's `<script>` elements may only be inline JSON-LD (`is:inline` with `set:html` and no body), an inline script loaded from `src`, or a script that Astro bundles whose body is named imports from relative `.mjs` files (generated code) plus exactly one call of an imported name with literal arguments, such as `mount();`. The generated `SitePresenter` computes what the pages print, and generated code runs in the browser. `TestSiteSourceGuard` checks the guard catches what the site used to have, and client scripts with code, attributes, npm imports, extra calls or `await`.
The cross repo test copies `go_target` twice: once as the billing repository, which gets the port, and once as the payments repository, whose `go.mod` replaces the billing module with the relative path `../billing`. It checks that the adapter and use case generated into payments import the port from the billing module, that staging verification resolves the relative replacement, and that the payments `go.mod` is left as it was.

### Upgrade tests

`TestUpgrade` (`test/upgrade/basic/upgrade_test.go`) checks that the current build takes over state that a released provider wrote. It downloads the baseline release, `v0.22.0` unless `ARCH_UPGRADE_FROM` names another version, from GitHub: the source archive, for that release's `examples/` and `test/fixtures/`, and the provider zip for this platform, which it checks against the release's `SHA256SUMS`. For each use-case it applies the baseline's own example with the baseline's binary, since the current examples may use attributes the baseline doesn't have, then switches the dev override to `bin/` and checks that the plan is empty and that the current build destroys what the baseline created. The empty plan holds the [compatibility guide](../docs/guides/compatibility.md)'s promise that upgrading the provider doesn't rewrite code by itself.

The use-cases cover every resource that generates code: `composition_root_basic` in Go on the baseline's `go_target` (ports, adapters, use cases and composition roots), `use_case_steps` in Go (projects, entities and a use case with steps), `adapter_http_json` with its kind, `composition_root_lambda_http` with its entry kind, and `presenter_site` with its source. The test needs network access to GitHub. `baseline` is 0.22.0, the first release whose examples all pass `security_policy`, which 0.22.0 made required, so older examples fail to plan with the current build. It moves to 1.0.0 once that is released, the oldest release whose state every 1.x release must upgrade.

### Adding a test

1. Add or reuse a use-case in `examples/use-cases/<name>` (`main.tf`, `variables.tf`, `outputs.tf`, `versions.tf`, `backend.tf`, `README.md`). It must take `target_path` and `language` variables.
2. Copy an existing `<case>_test.go` into `test/<resource>/<case>/`, and change the use-case, language, fixture and the generated files it expects.
3. Run it with `make et t=TestName`.

## E2E tier

`TestBirdPhotography` (`test/e2e/health_test.go`) applies `examples/use-cases/bird_photography` from an empty target directory. The arch provider generates the application, `terraform_data` bundles it with esbuild, and the AWS provider deploys it to Lambda behind a public function URL. The test checks that `GET <function_url>/health` responds 200. The apply also starts a build of the site with no photos, and the `site build` subtest (`test/e2e/build_test.go`, `test/e2e/site_test.go`) waits up to 15 minutes for it, checks it is the `build_project` output's only build and that it succeeded (leaving out builds CodeBuild refused before they ran while IAM propagated the project role's policy, which the apply retries), then that the home page has no photo and that the `upload_page_url` output's page carries the user pool ID, the client ID and `uploads_url` as the `data-env-*` attributes of its `UploadPage` root, has a `noindex` robots tag and its bundled script, and isn't in the search index. The test stops there if that build didn't finish, since the upload's build couldn't be told apart from it. The `upload` subtest (`test/e2e/upload_test.go`) asks the upload signer at `uploads_url` for a presigned POST form for a generated JPEG and checks its fields, and checks that the signer rejects a PNG with 400 and that S3 rejects a form whose content type was changed with 403. The upload signer needs a signed-in uploader: the test passes a generated `uploader` (username and random password) that the deployment creates in its Cognito user pool, signs in with Cognito's SRP flow (`InitiateAuth` with `USER_SRP_AUTH`, then `RespondToAuthChallenge`, computed with `github.com/alexrudd/cognito-srp/v4` in `test/e2e/signin_test.go`) and sends the ID token as a bearer token. It first checks that a request without a token, and one with a forged token, respond 401, and that Cognito refuses the password flow (`USER_PASSWORD_AUTH`) with `InvalidParameterException`, since the user pool's client only allows SRP. The `upload page` subtest (`test/e2e/upload_page_test.go`) then uploads that JPEG, which has an IPTC title and keywords, from a browser: `test/e2e/testdata/upload_page.mjs` drives headless Chromium with Playwright on the `upload_page_url` page. It signs in with a wrong password and expects the page's alert, then with the right one (the page uses Cognito's SRP flow), drops a PNG and expects the page to fail it with `jpeg_extension` without a request to the signer, then picks the JPEG and waits until the page shows it done. It checks that the page posted the JPEG to the originals bucket, and that every request went to the site, Cognito, the signer or the bucket and succeeded, apart from Cognito's refusal of the wrong password, which proves their CORS rules let the site's origin in. It answers the key the page uploaded the JPEG under, and on failure saves a screenshot and a Playwright trace under `$RUNNER_TEMP/playwright` (or the system temp directory), which the E2E workflow keeps as an artifact. The `processing` subtest (`test/e2e/photos_test.go`) then reads the `photos_table` output's DynamoDB table with the test's AWS credentials, retrying until the processor, which the originals bucket notifies of the page's upload, has described the upload, resized it and recorded it under its `photo_id` (the first 12 hex digits of the SHA-1 of the key), with the title, species, slug and keywords of its IPTC metadata, its size, and the key and size of each WebP variant. The uploaded JPEG is 1600x1200 and has an EXIF GPS position. The `upload during a build` subtest (`test/e2e/follow_up_test.go`) then waits, polling every 2 seconds, until the build the processor started for that upload is in the `BUILD` phase or later, where the buildspec has listed the photos, and uploads a second JPEG of the same species, titled `Horned Lark in Wyoming`, through the signer from Go. It checks the processor records it while that build is still running, so the second photo's `SiteBuild` must wait for the build to end and start one more. The `images` subtest (`test/e2e/images_test.go`) gets each variant from the `images_bucket` output's bucket and checks its content type, cache control and width, and that it has no EXIF or XMP chunk. The `build` subtest (`test/e2e/build_test.go`) waits until the `build_project` output's CodeBuild project has two builds beside the builds the `site build` subtest saw and none in progress, and checks there are exactly two, that both succeeded, and that the second started after the first ended. The build runs the generated `Catalog` program, which lists the photo table into `photos.json`, builds the Astro site from it, syncs it to the site bucket and invalidates the CloudFront distribution. The `site` subtest (`test/e2e/site_test.go`) then fetches the `site_url` output's home page, the species page `/birds/horned-lark/` (with and without the trailing slash) and the photo's page, retrying until each shows the photo's image key and its title as alt text, and fetches each WebP variant through CloudFront. It also checks that the photo's page has valid `ImageObject` JSON-LD with the image's absolute URLs, that `sitemap.xml` lists the photo's page and full image, that `robots.txt` points to the sitemap, and that searching the published Pagefind index for "lark" finds the photo's page; the search runs `test/e2e/testdata/pagefind_search.mjs` with node, which loads the site's `pagefind.js` like the search box does. Its `second photo` subtest checks the species page also shows the second photo's medium image, and the second photo's page its full image, both with its title as alt text, so the follow-up build published it. When `E2E_DOMAIN` is set, the test serves the site on `<run id>.<E2E_DOMAIN>` (passing `domain` and `hosted_zone_name`), the `domain` subtest checks that `site_url` is `https://<run id>.<E2E_DOMAIN>`, and the `site` subtest's checks run over the domain's certificate. Then it checks that a second plan is empty, and destroys everything. Later milestones add their checks as subtests.

It needs credentials for the AWS test account and the variables the E2E workflow sets: `AWS_REGION`, `E2E_PERMISSIONS_BOUNDARY_ARN`, and optionally `E2E_IAM_PATH`, `E2E_RUN_ID`, and `E2E_DOMAIN` with `E2E_HOSTED_ZONE_NAME`. Without them it fails at once, before creating anything. [docs/e2e-bootstrap.md](../docs/e2e-bootstrap.md) sets up the account and GitHub. The `upload page` subtest also needs Playwright and a Chromium for it. The `e2e` shell of `.github/workflows/flake.nix`, which the E2E workflow runs in, has a Chromium that matches the Playwright version `test/e2e/testdata/package.json` pins: in `nix develop ./.github/workflows#e2e`, run `npm ci --prefix test/e2e/testdata` once before running it locally. Outside that shell, also run `npx --prefix test/e2e/testdata playwright install chromium`. When updating nixpkgs, set that pin to the new `playwright-driver` version.

- `make teste2e` runs it locally, with a `local-<random>` run id.
- [.github/workflows/e2e.yml](../.github/workflows/e2e.yml) runs it every other night from `main` (skipped when `main`'s head already passed the e2e job), on demand, and from the release workflow on each update of the release pull request, which is merged when it passes (see [RELEASING.md](../RELEASING.md)). It never runs on `pull_request` events. It assumes the e2e role through GitHub OIDC, retries the destroy if the test left state behind, and sweeps resources tagged `arch-e2e=true` that are older than six hours.
- Every AWS resource is named `arch-e2e-<run id>-*` and tagged with the run id, through the AWS providers' `default_tags`.
- When the destroy fails, the test keeps `test/data/<run id>` (the state and `terraform.tfvars.json`) for the workflow's destroy step.

### Relay tier (reserved)

Tests that create cloud resources will go behind `//go:build relay` and run with `make testaccrelay`, as in [rancher/terraform-provider-file](https://github.com/rancher/terraform-provider-file). `util.GetID` and `util.GetOwner` exist so those resources can be tagged.
