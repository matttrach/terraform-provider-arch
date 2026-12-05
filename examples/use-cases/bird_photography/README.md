# Bird Photography Use Case

The end-to-end use case: it generates a TypeScript application from an empty directory and deploys it to AWS, with no hand-written application code. The full requirements are in `plans/use-cases/bird-photography.md`. It grows with each milestone. At the moment it serves a `Health` use case and a `RequestUpload` use case from two Lambda function URLs. Signed-in uploaders can upload originals to a private S3 bucket, and a third Lambda function describes each one from its embedded metadata, publishes WebP images of it to a second bucket, and records it in a DynamoDB table.

It has two inner modules:

- `modules/application` uses only the arch provider, plus `terraform_data` and `archive_file` to build:
  - `arch_project` scaffolds the project and installs its dependencies.
  - The `Health` use case has no inputs and returns `{ status = "ok" }`. The `Api` composition root wires it, and its `lambda_http` entry exports the handler.
  - The `UploadSigner` port and its `OriginalsUpload` adapter, of the `aws_s3_presign` kind, sign S3 presigned POST forms for JPEGs of up to 25 MiB under `uploads/`.
  - The `RequestUpload` use case takes `file_name` and `content_type`. Its invariants require `image/jpeg`, a name of 1 to 255 characters and a `.jpg` or `.jpeg` extension (either case). It returns the bucket's `url` and the form's `fields`. Its scenarios run against the generated fake of `UploadSigner`.
  - The `Uploads` composition root binds both of `RequestUpload`'s dependencies to `OriginalsUpload`, and its `lambda_http` entry exports a second handler, since an entry serves one use case.
  - The `TokenVerifier` port and its `UploaderAuth` adapter, of the `aws_cognito_auth` kind, verify the ID tokens of the uploaders' user pool. The `Uploads` entry sets `auth = UploaderAuth`, so a request without a valid `Authorization: Bearer <ID token>` header gets a 401. `RequestUpload`'s spec says `authentication = "jwt_bearer"`.
  - The `PhotoTable` port and its `PhotoRecords` adapter, of the `aws_dynamodb_repository` kind, read and write the photo table, keyed by `photo_id`.
  - The `ImageMetadata` port and its `PhotoMetadata` adapter, of the `aws_s3_image_metadata` kind, get an original from S3 and describe it from its IPTC, XMP or EXIF metadata: its `photo_id` (the first 12 hex digits of the SHA-1 of the key), `title`, `species` (the first keyword), `species_slug`, `keywords` and camera details. Missing metadata gets fallbacks, such as a title made from the file name.
  - The `ImageResizer` port and its `PhotoImages` adapter, of the `aws_s3_image_transform` kind, turn an original upright and resize it with sharp into `thumb` (400 px wide), `medium` (1200) and `full` (2400) WebP images with no metadata, so no GPS location is published. It puts them in the images bucket at `images/<species_slug>/<photo_id>-<variant>.webp`, and adds each one's key, width and height to the description. Its `dependencies` output names sharp, which it loads at run time.
  - The `ProcessPhoto` use case takes the `bucket` and `key` of an original, which must be under `uploads/`. It describes the photo with `ImageMetadata`, publishes its images with `ImageResizer`, puts the description with the images' keys and sizes in the table, and returns it as `photo`. The `Processor` composition root binds its three dependencies to `PhotoMetadata`, `PhotoImages` and `PhotoRecords`, and its `lambda_s3_event` entry runs it for each record of an S3 event notification. Its `dependencies` merge the adapters' `dependencies`, so its bundle command installs sharp for Lambda (Linux, arm64) beside the bundle.
  - `terraform_data` runs each composition root's `bundle.command` in the target whenever the command or the SHA-256 of one of its generated fragments changes. Destroying it removes that bundle's output, so destroy leaves the target empty.
  - `archive_file` zips each bundle's directory, `dist/<Name>`, with any packages installed beside the bundle, into `dist/<Name>.zip`.
- `modules/infrastructure` deploys the zips, one Lambda function each (`<name>-api`, `<name>-uploads` and `<name>-processor`):
  - An IAM role under `iam_path`, with `permissions_boundary`, that can write to its log group.
  - The log group `/aws/lambda/<name>-<function>`, created by Terraform so destroy removes it.
  - A `nodejs24.x` arm64 Lambda function: 256 MB with a 10 second timeout, except the processor, which gets 2048 MB and 60 seconds to resize large photos.
  - A public function URL (`authorization_type = "NONE"`) that allows cross-origin `GET` and `POST`, with the two permissions it needs: `lambda:InvokeFunctionUrl`, and `lambda:InvokeFunction` with `invoked_via_function_url`. The latter needs the AWS provider 6.28.0 or later. The processor has no URL: S3 invokes it.
  - The private originals bucket, `<name>-originals`, with all public access blocked and a CORS rule that lets browsers post forms to it.
  - The uploaders' Cognito user pool, `<name>-uploaders` (admin-created users only, Lite tier), and a client without a secret that allows the password and SRP flows. If `uploader` is given, it creates that user with a permanent password.
  - The uploads function's environment sets the variables the adapters' `environment` outputs name (`ORIGINALS_UPLOAD_BUCKET`, `UPLOADER_AUTH_USER_POOL_ID`, `UPLOADER_AUTH_CLIENT_ID`), and its role may `s3:PutObject` under `uploads/`, as the forms are signed with its credentials.
  - The photo table, `<name>-photos` (on demand, partition key `photo_id`). The processor's environment sets `PHOTO_RECORDS_TABLE` and `PHOTO_IMAGES_BUCKET`, and its role may `dynamodb:PutItem` on the table, `s3:GetObject` under `uploads/` in the originals bucket, and `s3:PutObject` under `images/` in the images bucket.
  - The private images bucket, `<name>-images`, with all public access blocked. The website will serve it through CloudFront.
  - A bucket notification that invokes the processor for each object created under `uploads/` ending in `.jpg` or `.jpeg` (either case), with the `aws_lambda_permission` that lets S3 invoke it.

The `Api` handler serves the same use case for every path, so `GET <function_url>/health` answers `{"status":"ok"}`. `POST <uploads_url>` with `{"file_name": "horned-lark.jpg", "content_type": "image/jpeg"}` with an uploader's ID token as a bearer token answers `{"url", "fields"}`. The e2e test gets the token by calling Cognito's `InitiateAuth` with `USER_PASSWORD_AUTH`. A browser posts the fields and then the file, as `multipart/form-data`, to the URL, and S3 answers 204. Shortly after, the `photos_table` output's table has an item for the photo: the e2e test uploads a JPEG with an IPTC title and keywords and an EXIF GPS location, and checks the item's `photo_id`, `title`, `species`, `species_slug`, `keywords`, size and image keys. The `images_bucket` output's bucket then has the photo's three WebP images, which the test checks are WebP, of the right widths, and carry no EXIF.

Every AWS provider gets `tags` as `default_tags`, including the `us_east_1` alias that CloudFront's certificate will need. The e2e permissions boundary denies creating resources without the tag `arch-e2e=true`, and only allows names starting with `arch-e2e-`.

Building needs Node 24 and npm, and network access for `npm install`. Deploying needs AWS credentials.

Tested end to end by `test/e2e` (`make teste2e`, or the E2E workflow), which deploys it to the AWS test account. See `docs/e2e-bootstrap.md`.
