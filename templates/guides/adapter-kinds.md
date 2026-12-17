---
page_title: "Adapter kinds"
subcategory: "Adapter kinds"
description: |-
  How an arch_adapter kind generates a working adapter for a cloud service, and the rules every kind shares.
---

# Adapter kinds

Without a `kind`, [`arch_adapter`](../resources/adapter.md) generates an adapter whose methods fail as not implemented, for you to fill in. With a `kind`, it generates a working adapter for one service, such as an S3 bucket or a Cognito user pool, and a spec that tests it offline.

| Kind                                                                 | What the adapter does                                                    | Runs in browsers |
| -------------------------------------------------------------------- | ------------------------------------------------------------------------ | ---------------- |
| [`aws_codebuild_trigger`](adapter-kind-aws_codebuild_trigger.md)     | Starts an AWS CodeBuild build, unless one is in progress                 | no               |
| [`aws_cognito_auth`](adapter-kind-aws_cognito_auth.md)               | Verifies the tokens an Amazon Cognito user pool issues                   | no               |
| [`aws_cognito_srp`](adapter-kind-aws_cognito_srp.md)                 | Signs users in to an Amazon Cognito user pool with SRP                   | yes              |
| [`aws_dynamodb_repository`](adapter-kind-aws_dynamodb_repository.md) | Stores string maps in an Amazon DynamoDB table                           | no               |
| [`aws_s3_image_metadata`](adapter-kind-aws_s3_image_metadata.md)     | Reads the title, keywords and EXIF data of JPEG photos in Amazon S3      | no               |
| [`aws_s3_image_transform`](adapter-kind-aws_s3_image_transform.md)   | Resizes photos in Amazon S3 into WebP variants                           | no               |
| [`aws_s3_presign`](adapter-kind-aws_s3_presign.md)                   | Signs presigned POSTs, so a browser uploads straight to a bucket         | no               |
| [`aws_s3_presigned_upload`](adapter-kind-aws_s3_presigned_upload.md) | Uploads a file from a browser with a presigned POST it asks a signer for | yes              |
| [`http_json`](adapter-kind-http_json.md)                             | Calls a JSON HTTP API                                                    | yes              |

## Rules every kind shares

- **TypeScript only.** The provider's `language` must be `typescript`, and the target needs Node's types, which [`arch_project`](../resources/project.md) installs with `install = true` (the default).
- **The port declares the kind's methods.** The adapter overrides each of them, so the port must declare every one, with the kind's signature. Otherwise staging fails the type check with TS2416 (a different signature) or TS4113 (a missing method). The port may declare other methods; the adapter leaves them failing as not implemented.
- **Settings are checked at plan time.** `config` holds the kind's settings as strings. A setting that isn't given takes the kind's default, and an unknown setting or a bad value fails the plan.
- **Values that depend on the deployment come from the environment.** The adapter reads them, such as a bucket name, from environment variables named after the adapter and the kind's key in SCREAMING_SNAKE_CASE: `ORIGINALS_UPLOAD_BUCKET` for the adapter `OriginalsUpload` and the key `bucket`. The adapter's `environment` attribute maps each key to its variable, so the infrastructure can set them, for example in a Lambda function's environment.
- **No AWS SDK.** The AWS kinds call the service's API with `fetch` and sign their requests with AWS Signature Version 4 using `node:crypto`. They need no npm dependency, except `aws_s3_image_transform`, which loads sharp: its `dependencies` attribute lists it, to pass to the composition root's `dependencies`.
- **Offline specs.** Each adapter gets `adapters/<Name>.spec.ts`, which tests it against a fake `fetch` and a fake environment, so the target's `npm test` passes with no network and no AWS account. Staging runs it before anything is written.

## AWS credentials

The kinds that sign AWS requests (`aws_codebuild_trigger`, `aws_dynamodb_repository`, `aws_s3_image_metadata`, `aws_s3_image_transform` and `aws_s3_presign`) find their credentials and region the way the AWS SDKs do, in this order:

1. `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and `AWS_SESSION_TOKEN`, which AWS Lambda sets, with the region from `AWS_REGION`.
2. Otherwise, the container credentials endpoint, which AWS CodeBuild, Amazon ECS and EKS Pod Identity set: `AWS_CONTAINER_CREDENTIALS_RELATIVE_URI`, or `AWS_CONTAINER_CREDENTIALS_FULL_URI` (HTTPS or a local host only) with `AWS_CONTAINER_AUTHORIZATION_TOKEN` or `AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE`. The adapter keeps the credentials until 5 minutes before they expire.

Each kind's page lists the IAM actions its credentials need. The browser kinds, and `aws_cognito_auth`, need no AWS credentials.

## Generated code

For an adapter named `<Name>` implementing the port `<Port>` of the domain `<domain>`:

- `adapters/<Name>.ts` holds `export class <Name> extends Unimplemented<Port>`, which overrides the kind's methods. Its constructor's arguments all have defaults: the environment (`process.env`), then what the adapter calls, such as `fetch` and a clock, so the spec can pass fakes. A composition root constructs it with no arguments.
- The browser kinds also declare `static readonly environment`, the variables they read. A `browser` entry of [`arch_composition_root`](../resources/composition_root.md) passes those variables from the page to the constructor, since a browser has no `process.env`.
- `adapters/<Name>.spec.ts` holds the offline spec.

Removing the `kind` turns the adapter back into a class that only extends `Unimplemented<Port>`, removes its spec, and sets `environment` and `dependencies` to null. Like every generated fragment, an edit made outside Terraform shows in `drift`, and the next apply regenerates it.
