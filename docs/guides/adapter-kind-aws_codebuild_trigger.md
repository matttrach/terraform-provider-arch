---
page_title: "aws_codebuild_trigger adapter kind"
subcategory: "Adapter kinds"
description: |-
  The aws_codebuild_trigger adapter kind starts an AWS CodeBuild build, unless one is in progress, so a burst of changes starts one build.
---

# aws_codebuild_trigger adapter kind

The `aws_codebuild_trigger` kind generates an adapter that starts a build of an AWS CodeBuild project, unless one is in progress. `Start()` lists the project's latest builds, checks the `check_builds` newest of them, and starts a build only if none is queued or running. It resolves to `started` (`true` or `false`) and `build_id`: the build it started, or the one in progress. When the project's concurrent build limit refuses the build, it resolves to `started` `false` with an empty `build_id`.

So a burst of events, such as photos uploaded together, starts one build, which reads the data when it runs.

## Changes made during a build

By default (`wait_seconds` is `0`), any build in progress counts, so a change made after the build read the data waits for the next `Start()`.

With `wait_seconds` set, a build in progress counts only if it hasn't reached `read_phase`, the buildspec phase whose commands read the data, and none of its phases failed: it will read data written before `Start()`. A build at or past `read_phase` may have read the data already, so `Start()` checks every 10 seconds until it ends, then starts the next build (or finds the one another caller just started). So every change is read by a build that starts after it, and a burst during a build starts exactly one more.

`Start()` rejects after `wait_seconds`, so the caller's timeout must be longer: a Lambda function's timeout must exceed `wait_seconds`, plus the time the rest of its use case takes. Give the project `concurrent_build_limit = 1`, so callers waiting at once start one build between them, and the others find it.

## Port

```terraform
resource "arch_port" "site_builder" {
  name   = "SiteBuilder"
  domain = "site"
  methods = [
    {
      name    = "Start"
      returns = "map(string)"
    },
  ]
}
```

## Configuration

| Setting        | Default   | Allowed values                                                                                                   |
| -------------- | --------- | ---------------------------------------------------------------------------------------------------------------- |
| `check_builds` | `5`       | How many of the project's newest builds to check for one in progress: 1 to 100.                                  |
| `read_phase`   | `INSTALL` | The buildspec phase whose commands read the data: `INSTALL`, `PRE_BUILD`, `BUILD` or `POST_BUILD`.               |
| `wait_seconds` | `0`       | How long `Start()` may wait for a build past `read_phase` to end: 0 to 900 seconds. `0` doesn't wait, see above. |

`read_phase` is only used with `wait_seconds`.

## Environment

| Key       | Variable for the adapter `SiteBuild` | Value                              |
| --------- | ------------------------------------ | ---------------------------------- |
| `project` | `SITE_BUILD_PROJECT`                 | The name of the CodeBuild project. |

The adapter signs with the [AWS credentials](adapter-kinds.md#aws-credentials) of the environment, which need `codebuild:ListBuildsForProject`, `codebuild:BatchGetBuilds` and `codebuild:StartBuild` on the project. `AWS_ENDPOINT_URL_CODEBUILD` overrides the CodeBuild endpoint.

## Generated code

- `adapters/SiteBuild.ts`: `class SiteBuild extends UnimplementedSiteBuilder`, whose constructor takes `(env = process.env, fetchFn = fetch, now = () => new Date(), sleep)`, where `sleep(ms)` waits between checks.
- `adapters/SiteBuild.spec.ts`: tests starting a build, finding one in progress and, with `wait_seconds`, waiting for a build past `read_phase`, offline.

The adapter uses `node:crypto`, so it doesn't run in browsers.

## Example

```terraform
resource "arch_adapter" "site_build" {
  name   = "SiteBuild"
  domain = arch_port.site_builder.domain
  port   = arch_port.site_builder.name
  type   = "codebuild"
  kind   = "aws_codebuild_trigger"
  config = {
    read_phase   = "BUILD"
    wait_seconds = "600"
  }
}

resource "aws_codebuild_project" "site" {
  # ...
  concurrent_build_limit = 1
}

resource "aws_lambda_function" "processor" {
  # ...
  timeout = 720
  environment {
    variables = {
      (arch_adapter.site_build.environment.project) = aws_codebuild_project.site.name
    }
  }
}
```

The tested example is [adapter_codebuild_trigger](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/adapter_codebuild_trigger).
