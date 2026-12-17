---
page_title: "aws_s3_image_transform adapter kind"
subcategory: "Adapter kinds"
description: |-
  The aws_s3_image_transform adapter kind resizes photos in Amazon S3 into WebP variants for the web, with sharp.
---

# aws_s3_image_transform adapter kind

The `aws_s3_image_transform` kind generates an adapter that resizes photos in Amazon S3 into WebP variants for the web. `Transform(bucket, key, photo)` gets the object and, for each of `variants`:

1. turns it upright, from its EXIF orientation,
2. shrinks it to the variant's width, never enlarging it,
3. encodes it as WebP at `quality`, with no metadata, so no EXIF data or GPS location is published,
4. puts it in the destination bucket at `<key_prefix><species_slug>/<photo_id>-<variant>.webp`, with `Cache-Control: public, max-age=31536000, immutable`.

It resolves to `photo` with `<variant>_key`, `<variant>_width` and `<variant>_height` added for each variant, so a use case can record the result.

`photo_id` and `species_slug` come from `photo`, such as the map an [`aws_s3_image_metadata`](adapter-kind-aws_s3_image_metadata.md) adapter resolves to. A missing or unsafe `photo_id` is the first 12 hex digits of the SHA-1 of the key, and a missing or unsafe `species_slug` is `fallback_slug`.

## Port

```terraform
resource "arch_port" "image_resizer" {
  name   = "ImageResizer"
  domain = "catalog"
  methods = [
    {
      name = "Transform"
      params = [
        { name = "bucket", type = "string" },
        { name = "key", type = "string" },
        { name = "photo", type = "map(string)" },
      ]
      returns = "map(string)"
    },
  ]
}
```

## Configuration

| Setting         | Default                           | Allowed values                                                                                                                                                             |
| --------------- | --------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `variants`      | `thumb:400,medium:1200,full:2400` | At most 10 variants, separated by commas, each a name (lowercase letters, digits and `_`, starting with a letter) and a width from 1 to 16383 pixels, such as `thumb:400`. |
| `quality`       | `80`                              | The WebP quality: 1 to 100.                                                                                                                                                |
| `key_prefix`    | `images/`                         | The prefix of every key: letters, digits, `/`, `.`, `_` and `-`, not starting `/`.                                                                                         |
| `fallback_slug` | `bird`                            | The `species_slug` of a photo without a usable one: lowercase words of `a-z` and `0-9` joined by `-`.                                                                      |

## Environment

| Key      | Variable for the adapter `PhotoImages` | Value                                           |
| -------- | -------------------------------------- | ----------------------------------------------- |
| `bucket` | `PHOTO_IMAGES_BUCKET`                  | The name of the bucket the variants are put in. |

The adapter signs with the [AWS credentials](adapter-kinds.md#aws-credentials) of the environment, which need `s3:GetObject` on the originals and `s3:PutObject` on the destination bucket. `AWS_ENDPOINT_URL_S3` overrides the S3 endpoint, with path-style URLs.

## sharp

The adapter resizes with [sharp](https://sharp.pixelplumbing.com/), which it loads at run time, so a bundle leaves it out. The adapter's `dependencies` attribute lists it with its exact version: give it to the composition root's `dependencies`, and the bundle command installs it beside the bundle, for AWS Lambda on Linux arm64 (`architectures = ["arm64"]`). Zip the bundle's whole directory.

Large photos need memory: give the function at least 1024 MB.

## Generated code

- `adapters/PhotoImages.ts`: `class PhotoImages extends UnimplementedImageResizer`, whose constructor takes `(env = process.env, fetchFn = fetch, now = () => new Date(), resize)`, where `resize` calls sharp.
- `adapters/PhotoImages.spec.ts`: tests the keys, sizes and requests offline, against a fake `fetch` and a fake `resize`, so the spec doesn't need sharp.

The adapter uses `node:crypto`, so it doesn't run in browsers.

## Example

```terraform
resource "arch_adapter" "photo_images" {
  name   = "PhotoImages"
  domain = arch_port.image_resizer.domain
  port   = arch_port.image_resizer.name
  type   = "s3"
  kind   = "aws_s3_image_transform"
  config = {
    variants = "thumb:400,medium:1200"
    quality  = "75"
  }
}

resource "arch_composition_root" "processor" {
  # ...
  dependencies = arch_adapter.photo_images.dependencies
}

resource "aws_lambda_function" "processor" {
  # ...
  architectures = ["arm64"]
  memory_size   = 1024
  environment {
    variables = {
      (arch_adapter.photo_images.environment.bucket) = aws_s3_bucket.images.bucket
    }
  }
}
```

The tested example is [adapter_s3_image_transform](https://github.com/matttrach/terraform-provider-arch/tree/main/examples/use-cases/adapter_s3_image_transform).
