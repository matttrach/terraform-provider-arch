# Adapter S3 Presigned Upload Use Case

Scaffolds a TypeScript project with a `PhotoSender` port, an `OriginalsSender` adapter of the `aws_s3_presigned_upload` kind, an `UploaderSrp` adapter of the `aws_cognito_srp` kind, an `UploadPhoto` use case that sends a photo, and an `UploadPage` composition root whose `browser` entry signs the uploader in with `UploaderSrp` before it runs `UploadPhoto` with `OriginalsSender`.

- The kind implements `Send(token string, file_name string, content_type string, file_url string) -> optional string`, so the port declares it with that signature. A port that declares it differently fails staging with TS2416.
- `send` asks a signer for a presigned POST: it posts `{"file_name", "content_type"}` as JSON to the signer URL with the uploader's token as a bearer token. The signer answers `{"url", "fields"}`. The adapter then reads the photo from `file_url` (a `blob:` URL from the page, for example) and posts it to the bucket as a form, with the signer's fields first and the file last. It resolves to the object key the signer chose (the `key` field).
- It resolves to `undefined` when the signer refuses the token (401), which the use case turns into an `unauthorized` error with `if_missing`. A signer that refuses the file (400), any other signer or S3 error (with S3's `Code` and `Message`), a file it can't read and a timeout reject.
- One deadline covers the whole send (the signer, reading the file and the upload): `timeout_ms`, 120000 by default and at most 900000.
- It uses `fetch`, `FormData` and `AbortSignal` alone, so it imports nothing, runs in browsers, and needs no AWS SDK and no AWS credentials: the signer holds them.
- It reads the signer URL from `ORIGINALS_SENDER_SIGNER_URL`. The `environment` output maps the kinds' keys to their variables, so the infrastructure can set them. The page constructs both adapters with the environment it reads from its root element, and `attributes` carries the three variables there.
- `adapters/OriginalsSender.spec.ts` tests the adapter offline, with a fake `fetch`.

Kinds are TypeScript only, and need the project's dependencies installed (`install = true`).

Setting `timeout_ms` changes the deadline.

Tested by `test/adapter/s3_presigned_upload` (TypeScript).
