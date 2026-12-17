---
page_title: "lambda_s3_event entry kind"
subcategory: "Entry kinds"
description: |-
  The lambda_s3_event entry kind runs one use case as an AWS Lambda handler for Amazon S3 event notifications, once for each object.
---

# lambda_s3_event entry kind

A `lambda_s3_event` entry runs one use case as an AWS Lambda handler for Amazon S3 event notifications, such as to process each uploaded file. It adds an exported `handler(event)` to `app/<Name>.ts`.

## Input

The handler runs the use case once for each record of the event, with an input made of the record's:

| Input        | Type     | Value                                         |
| ------------ | -------- | --------------------------------------------- |
| `bucket`     | `string` | The bucket's name.                            |
| `key`        | `string` | The object's key, URL decoded.                |
| `size`       | `int`    | The object's size in bytes.                   |
| `etag`       | `string` | The object's ETag.                            |
| `event_time` | `string` | When the event happened, as an ISO 8601 time. |

So the use case's inputs must be among those.

## Failures and retries

- A failure of the use case's error is logged to stderr as JSON, and the record is skipped, since retrying wouldn't help.
- Any other error is logged too, and the handler goes on with the next record. After the last record, it throws if there was one, so Lambda retries the event.

A retried event runs every record again, so the use case should be safe to repeat, such as by writing an item keyed by the object, which a repeat replaces.

## Deploying it

Bundle and deploy it as a [`lambda_http`](entry-kind-lambda_http.md#deploying-it) entry: run `bundle.command`, zip `dist/<Name>`, and deploy it with the runtime `nodejs24.x` and the handler `bundle.handler`. Then let the bucket invoke the function, with an `aws_lambda_permission` for `s3.amazonaws.com` and an `aws_s3_bucket_notification`.

The function's timeout must cover every record of an event, and anything its adapters wait for.

## Example

```terraform
resource "arch_composition_root" "processor" {
  name = "Processor"
  use_cases = [
    {
      name     = arch_use_case.process_photo.name
      bindings = { table = arch_adapter.photo_table.name }
    },
  ]
  entry = { kind = "lambda_s3_event", use_case = arch_use_case.process_photo.name }
}

resource "aws_lambda_permission" "originals" {
  statement_id   = "AllowOriginalsNotification"
  action         = "lambda:InvokeFunction"
  function_name  = aws_lambda_function.processor.function_name
  principal      = "s3.amazonaws.com"
  source_arn     = aws_s3_bucket.originals.arn
  source_account = data.aws_caller_identity.current.account_id
}

resource "aws_s3_bucket_notification" "originals" {
  bucket = aws_s3_bucket.originals.id
  lambda_function {
    lambda_function_arn = aws_lambda_function.processor.arn
    events              = ["s3:ObjectCreated:*"]
    filter_prefix       = "uploads/"
  }
  depends_on = [aws_lambda_permission.originals]
}
```

The [bird_photography](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/bird_photography) example's processor is a `lambda_s3_event` entry that describes, resizes and records each uploaded photo, then starts the site's build.

The tested example is [composition_root_lambda_s3_event](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/composition_root_lambda_s3_event).
