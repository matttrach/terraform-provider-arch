# Adapter CodeBuild Trigger Use Case

Scaffolds a TypeScript project with a `SiteBuilder` port, and a `SiteBuild` adapter of the `aws_codebuild_trigger` kind. Instead of leaving the port's method unimplemented, the adapter starts a build of an AWS CodeBuild project, such as one that rebuilds a static site, unless a build is already in progress.

- The kind implements `Start() -> map(string)`, so the port declares it with that signature. A port that declares it differently fails staging with TS2416.
- `start` lists the project's builds (ListBuildsForProject, newest first), checks the `check_builds` newest of them (BatchGetBuilds), and starts a build (StartBuild) only if none is in progress, that is queued or running. It resolves to:
  - `started`: `true` or `false`;
  - `build_id`: the build it started, or the one in progress.
- With `wait_seconds` `0`, the default, `start` never waits. When the project's concurrent build limit refuses the build (`AccountLimitExceededException`), it resolves to `started` `false` with an empty `build_id`. Other errors reject.
- With `wait_seconds` above `0`, a build in progress counts only if it hasn't reached the `read_phase` phase, where the buildspec reads the data, and none of its phases failed. A build at or past `read_phase`, or a refused build, makes `start` check again every 10 seconds, until a build that will read the data is in progress or it starts one. It rejects after waiting `wait_seconds`, so the caller's timeout must be longer. This example waits up to 300 seconds for a build at or past `BUILD`.
- So a burst of events, such as a batch of uploads, starts one build, which reads the data when it runs. With `wait_seconds` `0`, a change made while a build reads the data waits for the next `start`. With a wait, it starts a follow-up build once that build ends. A concurrent build limit of 1 on the project keeps two callers from starting two follow-ups.
- The adapter calls the CodeBuild API with `fetch` and signs with AWS Signature Version 4 using `node:crypto`, with no AWS SDK. It reads the credentials and region from `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN` and `AWS_REGION`, which AWS Lambda sets. `AWS_ENDPOINT_URL_CODEBUILD` overrides the endpoint. The credentials need `codebuild:ListBuildsForProject`, `codebuild:BatchGetBuilds` and `codebuild:StartBuild` on the project.
- The `environment` output maps the kind's key to the variable the adapter reads it from: `project` is `SITE_BUILD_PROJECT`, the name of the project.
- `config` settings and their defaults: `check_builds` (`5`, from 1 to 100), `read_phase` (`INSTALL`, one of `INSTALL`, `PRE_BUILD`, `BUILD` and `POST_BUILD`) and `wait_seconds` (`0`, from 0 to 900). The provider checks them at plan time.
- `adapters/SiteBuild.spec.ts` tests the adapter offline against a fake `fetch`, including a known-answer test of the signature.

Kinds are TypeScript only. They need the project's dependencies installed (`install = true`) because the adapter uses Node's types.

Setting `with_kind = false` turns the adapter back into a class that only extends `UnimplementedSiteBuilder`, removes its spec, and sets `environment` to null.

Tested by `test/adapter/codebuild_trigger` (TypeScript).
