# Adapter CodeBuild Trigger Use Case

Scaffolds a TypeScript project with a `SiteBuilder` port, and a `SiteBuild` adapter of the `aws_codebuild_trigger` kind. Instead of leaving the port's method unimplemented, the adapter starts a build of an AWS CodeBuild project, such as one that rebuilds a static site, unless a build is already in progress.

- The kind implements `Start() -> map(string)`, so the port declares it with that signature. A port that declares it differently fails staging with TS2416.
- `start` lists the project's builds (ListBuildsForProject, newest first), checks the `check_builds` newest of them (BatchGetBuilds), and starts a build (StartBuild) only if none is in progress, that is queued or running. It resolves to:
  - `started`: `true` or `false`;
  - `build_id`: the build it started, or the one in progress.
- When the project's concurrent build limit refuses the build (`AccountLimitExceededException`), `start` resolves to `started` `false` with an empty `build_id`. Other errors reject.
- So a burst of events, such as a batch of uploads, starts one build, which reads the data when it runs. A change made while a build runs waits for the next `start`.
- The adapter calls the CodeBuild API with `fetch` and signs with AWS Signature Version 4 using `node:crypto`, with no AWS SDK. It reads the credentials and region from `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN` and `AWS_REGION`, which AWS Lambda sets. `AWS_ENDPOINT_URL_CODEBUILD` overrides the endpoint. The credentials need `codebuild:ListBuildsForProject`, `codebuild:BatchGetBuilds` and `codebuild:StartBuild` on the project.
- The `environment` output maps the kind's key to the variable the adapter reads it from: `project` is `SITE_BUILD_PROJECT`, the name of the project.
- `config` settings and their defaults: `check_builds` (`5`, from 1 to 100). The provider checks it at plan time.
- `adapters/SiteBuild.spec.ts` tests the adapter offline against a fake `fetch`, including a known-answer test of the signature.

Kinds are TypeScript only. They need the project's dependencies installed (`install = true`) because the adapter uses Node's types.

Setting `with_kind = false` turns the adapter back into a class that only extends `UnimplementedSiteBuilder`, removes its spec, and sets `environment` to null.

Tested by `test/adapter/codebuild_trigger` (TypeScript).
