# Adapter S3 Image Metadata Use Case

Scaffolds a TypeScript project with an `ImageMetadata` port, and a `PhotoMetadata` adapter of the `aws_s3_image_metadata` kind. Instead of leaving the port's method unimplemented, the adapter describes JPEG photos in S3 from their embedded metadata.

- The kind implements `Describe(bucket string, key string) -> map(string)`, so the port declares it with that signature. A port that declares it differently fails staging with TS2416.
- `describe` gets the photo with a signed S3 GetObject request and reads its IPTC (Photoshop APP13), XMP and EXIF metadata and its size. The record it resolves to has:
  - `photo_id`: the first 12 hex digits of the SHA-1 of the key;
  - `source_key`;
  - `title`: the IPTC Object Name, else the XMP `dc:title`, else the EXIF Image Description, else a title made from the file name (`uploads/1733356800000-horned_lark.jpg` is `Horned Lark`);
  - `description`: the IPTC Caption, else the XMP `dc:description`, else `Photograph of <title>`;
  - `species`: the first keyword, else the title;
  - `species_slug`: the species in lowercase with runs of other characters than `a-z` and `0-9` turned into `-`, or `fallback_slug` if nothing is left;
  - `keywords`: a JSON array of the species and the IPTC Keywords (else the XMP `dc:subject`), without duplicates;
  - `taken_at`: the EXIF date the photo was taken, else the current time;
  - `camera`, `lens`, `width` and `height` when the photo has them.
- Malformed metadata doesn't fail: the adapter keeps what it read before it, and a file that isn't a JPEG gets the fallbacks.
- The adapter signs with AWS Signature Version 4 using `node:crypto`, with no AWS SDK and no image library. It reads the credentials and region from `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN` and `AWS_REGION`, which AWS Lambda sets. `AWS_ENDPOINT_URL_S3` overrides the endpoint, with path-style URLs. The credentials need `s3:GetObject` on the keys.
- The bucket is a parameter, so the kind reads no variables of its own, and the `environment` output is an empty map.
- `config` settings and their defaults: `fallback_slug` (`bird`). The provider checks it at plan time.
- `adapters/PhotoMetadata.spec.ts` tests the adapter offline, against JPEGs it builds, including a known-answer test of the signature.

Kinds are TypeScript only. They need the project's dependencies installed (`install = true`) because the adapter uses Node's types.

Setting `with_kind = false` turns the adapter back into a class that only extends `UnimplementedImageMetadata`, removes its spec, and sets `environment` to null.

Tested by `test/adapter/s3_image_metadata` (TypeScript).
