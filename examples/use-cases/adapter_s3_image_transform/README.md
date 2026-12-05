# Adapter S3 Image Transform Use Case

Scaffolds a TypeScript project with an `ImageResizer` port, and a `PhotoImages` adapter of the `aws_s3_image_transform` kind. Instead of leaving the port's method unimplemented, the adapter resizes photos in S3 into WebP variants for the web.

- The kind implements `Transform(bucket string, key string, photo map(string)) -> map(string)`, so the port declares it with that signature. A port that declares it differently fails staging with TS2416.
- `transform` gets the photo with a signed S3 GetObject request, and for each variant:
  - turns it upright from its EXIF orientation, shrinks it to the variant's width (never enlarging it) and encodes it as WebP at `quality`, with no metadata, so no EXIF or GPS location is published;
  - puts it in the bucket named by `PHOTO_IMAGES_BUCKET` at `<key_prefix><species_slug>/<photo_id>-<variant>.webp`, with `Cache-Control: public, max-age=31536000, immutable`.
- It resolves to `photo` with `<variant>_key`, `<variant>_width` and `<variant>_height` added for each variant, so a use case can record the result. `photo_id` and `species_slug` come from `photo`, such as the record of an `aws_s3_image_metadata` adapter. A missing or unsafe `photo_id` is the first 12 hex digits of the SHA-1 of the key, and a missing or unsafe `species_slug` is `fallback_slug`.
- The adapter resizes with [sharp](https://sharp.pixelplumbing.com/), which it loads at run time instead of having it bundled. The `dependencies` output (`{"sharp" = "<version>"}`) is what to pass to `arch_composition_root`'s `dependencies`, whose `bundle.command` then installs sharp for Lambda (Linux, arm64) into `dist/<Name>/node_modules`. Zip that whole directory. The target itself doesn't depend on sharp: its spec resizes with a fake.
- The adapter signs with AWS Signature Version 4 using `node:crypto`, with no AWS SDK. It reads the credentials and region from `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN` and `AWS_REGION`, which AWS Lambda sets. `AWS_ENDPOINT_URL_S3` overrides the endpoint, with path-style URLs. The credentials need `s3:GetObject` on the originals and `s3:PutObject` on the destination bucket. Give the function at least 1024 MB of memory for large photos.
- `config` settings and their defaults: `variants` (`thumb:400,medium:1200,full:2400`), `quality` (`80`), `key_prefix` (`images/`) and `fallback_slug` (`bird`). The provider checks them at plan time. This example makes two variants at quality 75.
- `adapters/PhotoImages.spec.ts` tests the adapter offline, with a fake S3 and a fake resize, including known-answer tests of the signatures.

Kinds are TypeScript only. They need the project's dependencies installed (`install = true`) because the adapter uses Node's types.

Setting `with_kind = false` turns the adapter back into a class that only extends `UnimplementedImageResizer`, removes its spec, and sets `environment` and `dependencies` to null.

Tested by `test/adapter/s3_image_transform` (TypeScript).
