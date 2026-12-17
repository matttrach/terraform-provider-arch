---
page_title: "aws_s3_presign adapter kind"
subcategory: "Adapter kinds"
description: |-
  The aws_s3_presign adapter kind signs Amazon S3 presigned POSTs, so a browser uploads a file straight to a bucket.
---

# aws_s3_presign adapter kind

The `aws_s3_presign` kind generates an adapter that signs Amazon S3 presigned POSTs, so a browser uploads a file straight to a bucket without the file passing through your function. `PostUrl()` resolves to the URL to POST the form to. `PresignPost(file_name, content_type)` resolves to the form's fields, with the key `<key_prefix><timestamp>-<file_name>`, the file name reduced to letters, digits, `.`, `_` and `-`. The POST is limited to one of `content_types` and to `max_bytes`, and `PresignPost` rejects any other content type.

A browser uploads with the fields, for example through an [`aws_s3_presigned_upload`](adapter-kind-aws_s3_presigned_upload.md) adapter.

## Port

```terraform
resource "arch_port" "upload_signer" {
  name   = "UploadSigner"
  domain = "uploads"
  methods = [
    {
      name    = "PostUrl"
      returns = "string"
    },
    {
      name    = "PresignPost"
      params  = [{ name = "file_name", type = "string" }, { name = "content_type", type = "string" }]
      returns = "map(string)"
    },
  ]
}
```

## Configuration

| Setting           | Default      | Allowed values                                                                     |
| ----------------- | ------------ | ---------------------------------------------------------------------------------- |
| `content_types`   | `image/jpeg` | The content types a POST may upload, lowercase and separated by commas.            |
| `max_bytes`       | `26214400`   | The largest file a POST may upload: 1 to 5368709120 bytes.                         |
| `expires_seconds` | `900`        | How long a presigned POST is valid: 1 to 604800 seconds.                           |
| `key_prefix`      | `uploads/`   | The prefix of every key: letters, digits, `/`, `.`, `_` and `-`, not starting `/`. |

## Environment

| Key      | Variable for the adapter `OriginalsUpload` | Value                                       |
| -------- | ------------------------------------------ | ------------------------------------------- |
| `bucket` | `ORIGINALS_UPLOAD_BUCKET`                  | The name of the bucket the POST uploads to. |

The adapter signs with the [AWS credentials](adapter-kinds.md#aws-credentials) of the environment, which need `s3:PutObject` on the bucket. The bucket must allow the page's origin to POST (CORS).

## Generated code

- `adapters/OriginalsUpload.ts`: `class OriginalsUpload extends UnimplementedUploadSigner`, whose constructor takes `(env = process.env, now = () => new Date(), fetchFn = fetch)`.
- `adapters/OriginalsUpload.spec.ts`: tests the URL, the fields and the policy offline.

The adapter uses `node:crypto`, so it doesn't run in browsers.

## Example

```terraform
resource "arch_adapter" "originals_upload" {
  name   = "OriginalsUpload"
  domain = arch_port.upload_signer.domain
  port   = arch_port.upload_signer.name
  type   = "s3"
  kind   = "aws_s3_presign"
  config = {
    content_types   = "image/jpeg,image/png"
    expires_seconds = "300"
  }
}

resource "aws_lambda_function" "upload_signer" {
  # ...
  environment {
    variables = {
      (arch_adapter.originals_upload.environment.bucket) = aws_s3_bucket.originals.bucket
    }
  }
}
```

The tested example is [adapter_s3_presign](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/adapter_s3_presign).
