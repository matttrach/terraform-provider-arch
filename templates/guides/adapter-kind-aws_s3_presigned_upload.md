---
page_title: "aws_s3_presigned_upload adapter kind"
subcategory: "Adapter kinds"
description: |-
  The aws_s3_presigned_upload adapter kind uploads a file from a browser to Amazon S3 with a presigned POST it asks a signer for.
---

# aws_s3_presigned_upload adapter kind

The `aws_s3_presigned_upload` kind generates an adapter that uploads a file to Amazon S3 with a presigned POST, from a browser. `Send(token, file_name, content_type, file_url)`:

1. POSTs `{"file_name", "content_type"}` with `Authorization: Bearer <token>` to the signer, such as a `lambda_http` composition root whose use case answers an [`aws_s3_presign`](adapter-kind-aws_s3_presign.md) adapter's `url` and `fields`. It resolves to nothing when the signer answers 401, so the use case can treat the token as expired, and rejects with the signer's message when it answers 400.
2. Reads the file from `file_url`, such as the `blob:` URL of a file the user picked.
3. POSTs the form to `url`, with the fields first and the file last, as S3 requires.

It resolves to the form's `key`, and rejects with S3's code and message on any status but 201 or 204. It uses `fetch` and `FormData`, with no npm dependency, so it runs in browsers.

A `browser` entry of [`arch_composition_root`](../resources/composition_root.md) runs a use case for each file the user drops, with the inputs `token`, `file_name`, `content_type`, `size` and `file_url`, so the use case can pass them on to `Send`.

## Port

```terraform
resource "arch_port" "photo_sender" {
  name   = "PhotoSender"
  domain = "uploads"
  methods = [
    {
      name = "Send"
      params = [
        { name = "token", type = "string" },
        { name = "file_name", type = "string" },
        { name = "content_type", type = "string" },
        { name = "file_url", type = "string" },
      ]
      returns          = "string"
      returns_optional = true
    },
  ]
}
```

## Configuration

| Setting      | Default  | Allowed values                                                                                         |
| ------------ | -------- | ------------------------------------------------------------------------------------------------------ |
| `timeout_ms` | `120000` | How long a send may take, from asking the signer to S3's answer, before it is aborted: 1 to 900000 ms. |

## Environment

| Key          | Variable for the adapter `OriginalsSender` | Value                                                                       |
| ------------ | ------------------------------------------ | --------------------------------------------------------------------------- |
| `signer_url` | `ORIGINALS_SENDER_SIGNER_URL`              | The URL of the signer, which answers a presigned POST's `url` and `fields`. |

The adapter needs no AWS credentials. The signer and the bucket must allow the page's origin (CORS).

## Generated code

- `adapters/OriginalsSender.ts`: `class OriginalsSender extends UnimplementedPhotoSender`, whose constructor takes `(env = process.env, fetchFn = fetch)`.
- `static readonly environment = ["ORIGINALS_SENDER_SIGNER_URL"]`, so a `browser` entry passes the variable from the page.
- `adapters/OriginalsSender.spec.ts`: tests the signer's answers, S3's answers and the timeout offline, against a fake `fetch`.

## Example

In a `browser` entry, the variable comes from the environment of the page's build, such as an AWS CodeBuild project's, and the entry's `attributes(env)` carries it to the page.

```terraform
resource "arch_adapter" "originals_sender" {
  name   = "OriginalsSender"
  domain = arch_port.photo_sender.domain
  port   = arch_port.photo_sender.name
  type   = "s3"
  kind   = "aws_s3_presigned_upload"
  config = { timeout_ms = "300000" }
}

resource "aws_codebuild_project" "site" {
  # ...
  environment {
    # ...
    environment_variable {
      name  = arch_adapter.originals_sender.environment.signer_url
      value = aws_lambda_function_url.upload_signer.function_url
    }
  }
}
```

The tested example is [adapter_s3_presigned_upload](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/adapter_s3_presigned_upload).
