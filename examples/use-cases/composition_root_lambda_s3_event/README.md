# Composition Root Lambda S3 Event Use Case

Scaffolds a TypeScript project with a `PhotoTable` port, a `PhotoTable` adapter of the `aws_dynamodb_repository` kind, a `ProcessPhoto` use case, and a `Processor` composition root whose `lambda_s3_event` entry turns `app/Processor.ts` into an AWS Lambda handler for Amazon S3 event notifications.

- The `aws_dynamodb_repository` kind implements `Put(item map(string))`, `Get(id string) -> optional map(string)` and `List() -> list(map(string))`, so the port declares all three with those signatures. Items are maps of strings, keyed by the attribute in the `key` config setting (`photo_id` here, `id` by default). `Put` rejects an item without the key.
- The adapter calls the DynamoDB JSON API with `fetch`, signed with AWS Signature Version 4 using `node:crypto`, with no AWS SDK. It reads the table from `PHOTO_TABLE_TABLE`, and the credentials and region from `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN` and `AWS_REGION`, which AWS Lambda sets. `AWS_ENDPOINT_URL_DYNAMODB` overrides the endpoint, for a local DynamoDB. The credentials need `dynamodb:PutItem`, `dynamodb:GetItem` and `dynamodb:Scan` on the table, as used.
- The `environment` output maps the kind's keys to the variables the adapter reads (`{ table = "PHOTO_TABLE_TABLE" }`), so the infrastructure can set them.
- `ProcessPhoto`'s step passes a map literal to `Put`: `{'photo_id': key, 'source_key': key, 'bucket': bucket}`. Its keys are string literals and its values are string expressions over the inputs and earlier step results.
- `entry = { kind = "lambda_s3_event", use_case = "ProcessPhoto" }` generates an exported `handler(event)` in `app/Processor.ts`. It runs `ProcessPhoto` once for each record, with an input made of the record's `bucket`, `key` (URL decoded), `size`, `etag` and `event_time`. The use case's inputs must be among those; the provider doesn't check this yet.
- A `ProcessPhotoError` is logged to stderr as JSON and the record is skipped, as retrying wouldn't help. Any other failure is logged, and the handler throws after the last record if there was one, so Lambda retries the event.

The `bundle` output says how to build the file Lambda runs, as for a `lambda_http` entry: zip `dist/Processor/index.mjs` and deploy it with the runtime `nodejs24.x` and the handler `index.handler`. The `dist/` directory isn't managed by Terraform. To invoke the function, the bucket needs an `aws_s3_bucket_notification` and an `aws_lambda_permission` for `s3.amazonaws.com`; see `bird_photography`.

Kinds and entries are TypeScript only, and need the project's dependencies installed (`install = true`): the handler and the adapter use Node's types, and the bundle uses esbuild.

Tested by `test/composition_root/lambda_s3_event` (TypeScript).
