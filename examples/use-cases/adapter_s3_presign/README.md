# Adapter S3 Presign Use Case

Scaffolds a TypeScript project with an `UploadSigner` port, and an `OriginalsUpload` adapter of the `aws_s3_presign` kind, which signs browser uploads to an S3 bucket instead of leaving the port's methods unimplemented.

- The kind implements `PostUrl() -> string` and `PresignPost(file_name string, content_type string) -> map(string)`, so the port declares both with those signatures. A port that declares one differently fails staging with TS2416, and one that lacks one fails with TS4113.
- `postUrl` resolves to the bucket's URL, `https://<bucket>.s3.<region>.amazonaws.com/`. `presignPost` resolves to the fields of an S3 presigned POST form (`Content-Type`, `bucket`, `X-Amz-*`, `key`, `Policy` and `X-Amz-Signature`). A browser posts them as `multipart/form-data` to the URL, with the file last.
- The key is `<key_prefix><timestamp>-<file name>`, with the file name reduced to its base name and characters other than letters, digits, `.`, `_` and `-` replaced with `-`.
- The policy allows only the given content type, a size from 1 byte to `max_bytes`, and expires after `expires_seconds`. A content type that isn't in `content_types` rejects.
- The adapter signs with AWS Signature Version 4 using `node:crypto`, with no AWS SDK. It reads the bucket from `ORIGINALS_UPLOAD_BUCKET`, and the credentials and region from `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN` and `AWS_REGION`, which AWS Lambda sets. The credentials need `s3:PutObject` on the keys.
- The `environment` output maps the kind's keys to the variables the adapter reads (`{ bucket = "ORIGINALS_UPLOAD_BUCKET" }`), so the infrastructure can set them.
- `config` settings and their defaults: `content_types` (a comma separated list, `image/jpeg`), `max_bytes` (`26214400`), `expires_seconds` (`900`) and `key_prefix` (`uploads/`). The provider checks them at plan time.
- `adapters/OriginalsUpload.spec.ts` tests the adapter offline, including a known-answer test of the signature.

Kinds are TypeScript only, and need the project's dependencies installed (`install = true`): the adapter uses Node's types.

Setting `with_kind = false` turns the adapter back into a class that only extends `UnimplementedUploadSigner`, removes its spec, and sets `environment` to null.

Tested by `test/adapter/s3_presign` (TypeScript).
