---
page_title: "aws_s3_image_metadata adapter kind"
subcategory: "Adapter kinds"
description: |-
  The aws_s3_image_metadata adapter kind reads the title, keywords and EXIF data of JPEG photos in Amazon S3.
---

# aws_s3_image_metadata adapter kind

The `aws_s3_image_metadata` kind generates an adapter that reads the metadata of JPEG photos in Amazon S3. `Describe(bucket, key)` gets the object and resolves to a map of strings:

| Key            | Value                                                                                                                 |
| -------------- | --------------------------------------------------------------------------------------------------------------------- |
| `photo_id`     | The first 12 hex digits of the SHA-1 of the key.                                                                      |
| `source_key`   | The key.                                                                                                              |
| `title`        | The IPTC Object Name, then the XMP `dc:title`, then the EXIF Image Description, then a title made from the file name. |
| `description`  | The IPTC Caption, then the XMP `dc:description`, then `Photograph of <title>`.                                        |
| `species`      | The first keyword, else the title.                                                                                    |
| `species_slug` | The species in lowercase, with runs of characters other than `a-z` and `0-9` turned into `-`, else `fallback_slug`.   |
| `keywords`     | A JSON array of the IPTC Keywords, else of the XMP `dc:subject`, species first and without duplicates.                |
| `taken_at`     | The EXIF Date Time Original, else the current time.                                                                   |
| `camera`       | The EXIF Make and Model, when the photo has them.                                                                     |
| `lens`         | The EXIF Lens Model, when the photo has it.                                                                           |
| `width`        | The width in pixels, when the photo has it.                                                                           |
| `height`       | The height in pixels, when the photo has it.                                                                          |

A file that isn't a JPEG, or has no metadata, gets the fallbacks. The adapter reads the metadata itself, with no image library, and keeps what it read before any malformed metadata.

The map suits an [`aws_s3_image_transform`](adapter-kind-aws_s3_image_transform.md) adapter's `photo` and an [`aws_dynamodb_repository`](adapter-kind-aws_dynamodb_repository.md) adapter's items.

## Port

```terraform
resource "arch_port" "image_metadata" {
  name   = "ImageMetadata"
  domain = "catalog"
  methods = [
    {
      name    = "Describe"
      params  = [{ name = "bucket", type = "string" }, { name = "key", type = "string" }]
      returns = "map(string)"
    },
  ]
}
```

## Configuration

| Setting         | Default | Allowed values                                                                                                                    |
| --------------- | ------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `fallback_slug` | `bird`  | The `species_slug` of a species with no letters or digits from `a-z` and `0-9`: lowercase words of `a-z` and `0-9` joined by `-`. |

## Environment

The kind reads no variable of its own: `Describe` takes the bucket. The adapter signs with the [AWS credentials](adapter-kinds.md#aws-credentials) of the environment, which need `s3:GetObject` on the objects. `AWS_ENDPOINT_URL_S3` overrides the S3 endpoint, with path-style URLs.

## Generated code

- `adapters/PhotoMetadata.ts`: `class PhotoMetadata extends UnimplementedImageMetadata`, whose constructor takes `(env = process.env, fetchFn = fetch, now = () => new Date())`.
- `adapters/PhotoMetadata.spec.ts`: tests reading IPTC, XMP and EXIF, the fallbacks and malformed metadata offline, against a fake `fetch`.

The adapter uses `node:crypto`, so it doesn't run in browsers.

## Example

A `lambda_s3_event` entry of [`arch_composition_root`](../resources/composition_root.md) gives a use case the bucket and key of each uploaded object, to describe.

```terraform
resource "arch_adapter" "photo_metadata" {
  name   = "PhotoMetadata"
  domain = arch_port.image_metadata.domain
  port   = arch_port.image_metadata.name
  type   = "s3"
  kind   = "aws_s3_image_metadata"
  config = { fallback_slug = "bird" }
}

data "aws_iam_policy_document" "processor" {
  statement {
    actions   = ["s3:GetObject"]
    resources = ["${aws_s3_bucket.originals.arn}/*"]
  }
}
```

The tested example is [adapter_s3_image_metadata](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/adapter_s3_image_metadata).
