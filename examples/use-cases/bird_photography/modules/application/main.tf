resource "arch_project" "this" {
  module = "birds"
  # The lambda_http entry needs Node's types, and the bundle needs esbuild.
  install = true
}

data "arch_behavior_spec" "health" {
  domain   = "health"
  use_case = "Health"
  security_policy = {
    authentication = "none"
    tenant_scoped  = false
    audit_log      = false
  }
  contract = {
    inputs = {}
    outputs = {
      status = { type = "string" }
    }
  }
  scenarios = [
    {
      id   = "core_healthy"
      when = {}
      then = { expect_success = "true" }
    },
  ]
}

# Health answers that the application is running. The API's function URL serves it for any
# path, so the e2e test calls <url>/health.
resource "arch_use_case" "health" {
  name            = data.arch_behavior_spec.health.use_case
  domain          = data.arch_behavior_spec.health.domain
  spec_lock_id    = data.arch_behavior_spec.health.spec_lock_id
  security_policy = data.arch_behavior_spec.health.security_policy
  scenarios       = data.arch_behavior_spec.health.scenarios
  contract        = data.arch_behavior_spec.health.contract
  result = {
    status = "'ok'"
  }
  depends_on = [arch_project.this]
}

# Api wires the use cases, and its lambda_http entry exports the handler Lambda runs.
resource "arch_composition_root" "api" {
  name      = "Api"
  use_cases = [{ name = arch_use_case.health.name }]
  entry     = { kind = "lambda_http", use_case = arch_use_case.health.name }
}

# UploadSigner signs browser uploads of originals. The aws_s3_presign kind implements both
# methods, so the port declares them with the kind's signatures.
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
  depends_on = [arch_project.this]
}

# OriginalsUpload signs presigned POST forms for the originals bucket, which the infrastructure
# names in the variables of its environment output. Originals are JPEGs of up to 25 MiB.
resource "arch_adapter" "originals_upload" {
  name   = "OriginalsUpload"
  domain = arch_port.upload_signer.domain
  port   = arch_port.upload_signer.name
  type   = "s3"
  kind   = "aws_s3_presign"
  config = {
    content_types   = "image/jpeg"
    max_bytes       = "26214400"
    expires_seconds = "900"
    key_prefix      = "uploads/"
  }
}

# TokenVerifier verifies the photographer's sign-in. The aws_cognito_auth kind implements Verify,
# so the port declares it with the kind's signature.
resource "arch_port" "token_verifier" {
  name   = "TokenVerifier"
  domain = "uploads"
  methods = [
    {
      name             = "Verify"
      params           = [{ name = "token", type = "string" }]
      returns          = "map(string)"
      returns_optional = true
    },
  ]
  depends_on = [arch_project.this]
}

# UploaderAuth verifies the ID tokens of the uploaders' Cognito user pool, which the
# infrastructure names in the variables of its environment output.
resource "arch_adapter" "uploader_auth" {
  name   = "UploaderAuth"
  domain = arch_port.token_verifier.domain
  port   = arch_port.token_verifier.name
  type   = "cognito"
  kind   = "aws_cognito_auth"
  config = { token_use = "id" }
}

data "arch_behavior_spec" "request_upload" {
  domain   = arch_port.upload_signer.domain
  use_case = "RequestUpload"
  security_policy = {
    authentication = "jwt_bearer"
    tenant_scoped  = false
    audit_log      = false
  }
  contract = {
    inputs = {
      file_name    = { type = "string", required = true }
      content_type = { type = "string", required = true }
    }
    outputs = {
      url    = { type = "string" }
      fields = { type = "map(string)" }
    }
  }
  invariants = {
    jpeg_only        = "content_type == 'image/jpeg'"
    file_name_length = "size(file_name) > 0 && size(file_name) <= 255"
    jpeg_extension   = "file_name.endsWith('.jpg') || file_name.endsWith('.jpeg') || file_name.endsWith('.JPG') || file_name.endsWith('.JPEG')"
  }
  scenarios = [
    {
      id    = "core_signed"
      given = { bucket_url = "https://originals.example/", signed = "present" }
      when  = { file_name = "horned-lark.jpg", content_type = "image/jpeg" }
      then  = { expect_success = "true", url = "https://originals.example/" }
    },
    {
      id   = "core_not_jpeg"
      when = { file_name = "horned-lark.jpg", content_type = "image/png" }
      then = { expect_error = "jpeg_only" }
    },
    {
      id   = "core_wrong_extension"
      when = { file_name = "horned-lark.png", content_type = "image/jpeg" }
      then = { expect_error = "jpeg_extension" }
    },
  ]
}

data "arch_edge_scenarios" "request_upload" {
  spec_lock_id = data.arch_behavior_spec.request_upload.spec_lock_id
  scenarios = [
    {
      id   = "edge_empty_name"
      when = { file_name = "", content_type = "image/jpeg" }
      then = { expect_error = "file_name_length" }
    },
    {
      id    = "edge_signer_down"
      given = { bucket_url = "https://originals.example/", signed = "error" }
      when  = { file_name = "horned-lark.JPEG", content_type = "image/jpeg" }
      then  = { expect_error = "signed" }
    },
  ]
}

# RequestUpload checks that the upload is a JPEG, then answers the URL and fields of a presigned
# POST form that uploads it to the originals bucket.
resource "arch_use_case" "request_upload" {
  name            = data.arch_behavior_spec.request_upload.use_case
  domain          = data.arch_behavior_spec.request_upload.domain
  spec_lock_id    = data.arch_behavior_spec.request_upload.spec_lock_id
  security_policy = data.arch_behavior_spec.request_upload.security_policy
  scenarios       = data.arch_behavior_spec.request_upload.scenarios
  edge_lock_id    = data.arch_edge_scenarios.request_upload.edge_lock_id
  edge_scenarios  = data.arch_edge_scenarios.request_upload.scenarios
  contract        = data.arch_behavior_spec.request_upload.contract
  invariants      = data.arch_behavior_spec.request_upload.invariants
  dependencies = {
    upload_url = { port = arch_port.upload_signer.name, method = "PostUrl" }
    presign    = { port = arch_port.upload_signer.name, method = "PresignPost" }
  }
  ports = { UploadSigner = arch_port.upload_signer.methods }
  steps = [
    {
      name = "bucket_url"
      call = "upload_url"
    },
    {
      name = "signed"
      call = "presign"
      args = { file_name = "file_name", content_type = "content_type" }
    },
  ]
  result = {
    url    = "bucket_url"
    fields = "signed"
  }
}

# Uploads serves RequestUpload from its own Lambda function, since a lambda_http entry serves one
# use case. Both of its dependencies are bound to OriginalsUpload. Only a signed-in uploader may
# ask: UploaderAuth verifies the request's bearer token, and the entry responds 401 without one.
resource "arch_composition_root" "uploads" {
  name = "Uploads"
  use_cases = [
    {
      name = arch_use_case.request_upload.name
      bindings = {
        upload_url = arch_adapter.originals_upload.name
        presign    = arch_adapter.originals_upload.name
      }
    },
  ]
  entry = {
    kind     = "lambda_http"
    use_case = arch_use_case.request_upload.name
    auth     = arch_adapter.uploader_auth.name
  }
}

# UploaderSignIn signs the photographer in on the upload page. The aws_cognito_srp kind
# implements SignIn, so the port declares it with the kind's signature, which is also the one a
# browser entry's sign_in adapter needs.
resource "arch_port" "uploader_sign_in" {
  name   = "UploaderSignIn"
  domain = "uploads"
  methods = [
    {
      name             = "SignIn"
      params           = [{ name = "username", type = "string" }, { name = "password", type = "string" }]
      returns          = "string"
      returns_optional = true
    },
  ]
  depends_on = [arch_project.this]
}

# UploaderSrp signs the photographer in to the uploaders' user pool with SRP, from the browser,
# and resolves to the ID token UploaderAuth verifies. The infrastructure names the pool and its
# client in the variables of the site's environment.
resource "arch_adapter" "uploader_srp" {
  name   = "UploaderSrp"
  domain = arch_port.uploader_sign_in.domain
  port   = arch_port.uploader_sign_in.name
  type   = "cognito"
  kind   = "aws_cognito_srp"
  config = { token_use = "id" }
}

# PhotoSender sends a photo from the upload page. The aws_s3_presigned_upload kind implements
# Send, so the port declares it with the kind's signature.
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
  depends_on = [arch_project.this]
}

# OriginalsSender asks the Uploads function to sign a POST with the photographer's ID token, then
# posts the photo to the originals bucket with it. The infrastructure names the Uploads function's
# URL in the variables of the site's environment.
resource "arch_adapter" "originals_sender" {
  name   = "OriginalsSender"
  domain = arch_port.photo_sender.domain
  port   = arch_port.photo_sender.name
  type   = "s3"
  kind   = "aws_s3_presigned_upload"
}

data "arch_behavior_spec" "upload_photo" {
  domain   = arch_port.photo_sender.domain
  use_case = "UploadPhoto"
  security_policy = {
    authentication = "jwt_bearer"
    tenant_scoped  = false
    audit_log      = false
  }
  contract = {
    inputs = {
      token        = { type = "string", required = true }
      file_name    = { type = "string", required = true }
      content_type = { type = "string", required = true }
      size         = { type = "int", required = true }
      file_url     = { type = "string", required = true }
    }
    outputs = {
      key = { type = "string" }
    }
  }
  # The rules RequestUpload and the presigned POST enforce, checked in the browser first, so a
  # photo that breaks one fails without a request.
  invariants = {
    jpeg_only        = "content_type == 'image/jpeg'"
    file_name_length = "size(file_name) > 0 && size(file_name) <= 255"
    jpeg_extension   = "file_name.endsWith('.jpg') || file_name.endsWith('.jpeg') || file_name.endsWith('.JPG') || file_name.endsWith('.JPEG')"
    max_size         = "size > 0 && size <= 26214400"
  }
  scenarios = [
    {
      id    = "core_sent"
      given = { key = "uploads/1-horned-lark.jpg" }
      when  = { token = "t", file_name = "horned-lark.jpg", content_type = "image/jpeg", size = "1024", file_url = "blob:horned-lark" }
      then  = { expect_success = "true", key = "uploads/1-horned-lark.jpg" }
    },
    {
      id   = "core_not_jpeg"
      when = { token = "t", file_name = "horned-lark.jpg", content_type = "image/png", size = "1024", file_url = "blob:horned-lark" }
      then = { expect_error = "jpeg_only" }
    },
    {
      id   = "core_wrong_extension"
      when = { token = "t", file_name = "horned-lark.png", content_type = "image/jpeg", size = "1024", file_url = "blob:horned-lark" }
      then = { expect_error = "jpeg_extension" }
    },
    {
      id   = "core_too_big"
      when = { token = "t", file_name = "horned-lark.jpg", content_type = "image/jpeg", size = "26214401", file_url = "blob:horned-lark" }
      then = { expect_error = "max_size" }
    },
    {
      id    = "core_signed_out"
      given = { key = "absent" }
      when  = { token = "expired", file_name = "horned-lark.jpg", content_type = "image/jpeg", size = "1024", file_url = "blob:horned-lark" }
      then  = { expect_error = "unauthorized" }
    },
  ]
}

# UploadPhoto checks the photo in the browser, then sends it, and answers the key of the original
# it uploaded. A token the Uploads function refuses fails with unauthorized, which signs the page
# out and keeps the photo queued.
resource "arch_use_case" "upload_photo" {
  name            = data.arch_behavior_spec.upload_photo.use_case
  domain          = data.arch_behavior_spec.upload_photo.domain
  spec_lock_id    = data.arch_behavior_spec.upload_photo.spec_lock_id
  security_policy = data.arch_behavior_spec.upload_photo.security_policy
  scenarios       = data.arch_behavior_spec.upload_photo.scenarios
  contract        = data.arch_behavior_spec.upload_photo.contract
  invariants      = data.arch_behavior_spec.upload_photo.invariants
  dependencies = {
    send = { port = arch_port.photo_sender.name, method = "Send" }
  }
  ports = { PhotoSender = arch_port.photo_sender.methods }
  steps = [
    {
      name = "key"
      call = "send"
      args = {
        token        = "token"
        file_name    = "file_name"
        content_type = "content_type"
        file_url     = "file_url"
      }
      if_missing = { kind = "unauthorized", message = "sign in again" }
    },
  ]
  result = {
    key = "key"
  }
}

# UploadPage runs UploadPhoto in the browser, once for each dropped photo, after UploaderSrp signs
# the photographer in. The site's upload page prints its attributes at build time and mounts it.
resource "arch_composition_root" "upload_page" {
  name = "UploadPage"
  use_cases = [
    {
      name     = arch_use_case.upload_photo.name
      bindings = { send = arch_adapter.originals_sender.name }
    },
  ]
  entry = {
    kind     = "browser"
    use_case = arch_use_case.upload_photo.name
    sign_in  = arch_adapter.uploader_srp.name
  }
}

# PhotoTable stores a record of each photo as a string map. The aws_dynamodb_repository kind
# implements Put, Get and List, so the port declares all three with the kind's signatures.
resource "arch_port" "photo_table" {
  name   = "PhotoTable"
  domain = "photos"
  methods = [
    {
      name   = "Put"
      params = [{ name = "item", type = "map(string)" }]
    },
    {
      name             = "Get"
      params           = [{ name = "id", type = "string" }]
      returns          = "map(string)"
      returns_optional = true
    },
    {
      name    = "List"
      returns = "list(map(string))"
    },
  ]
  depends_on = [arch_project.this]
}

# PhotoRecords reads and writes the photo table, whose partition key is photo_id. The
# infrastructure names the table in the variable of its environment output.
resource "arch_adapter" "photo_records" {
  name   = "PhotoRecords"
  domain = arch_port.photo_table.domain
  port   = arch_port.photo_table.name
  type   = "dynamodb"
  kind   = "aws_dynamodb_repository"
  config = { key = "photo_id" }
}

# ImageMetadata describes an uploaded original from the metadata embedded in it. The
# aws_s3_image_metadata kind implements Describe, so the port declares it with the kind's
# signature.
resource "arch_port" "image_metadata" {
  name   = "ImageMetadata"
  domain = "photos"
  methods = [
    {
      name    = "Describe"
      params  = [{ name = "bucket", type = "string" }, { name = "key", type = "string" }]
      returns = "map(string)"
    },
  ]
  depends_on = [arch_project.this]
}

# PhotoMetadata reads each original from S3 and describes it: its photo_id (from the key), title,
# species, species_slug and keywords (from IPTC, else XMP, else EXIF, else the file name), and
# the camera details. It reads no variables of its own; the bucket comes with the event.
resource "arch_adapter" "photo_metadata" {
  name   = "PhotoMetadata"
  domain = arch_port.image_metadata.domain
  port   = arch_port.image_metadata.name
  type   = "s3"
  kind   = "aws_s3_image_metadata"
  config = { fallback_slug = "bird" }
}

# PhotoDescription is the description the PhotoMetadata adapter gives of an original, keyed by
# its photo_id. ProcessPhoto checks each description is one before it resizes the original: its
# species slug, which names the images' folder, can't hold a path.
resource "arch_entity" "photo_description" {
  name   = "PhotoDescription"
  domain = arch_port.image_metadata.domain
  fields = [
    { name = "source_key", type = "string" },
    { name = "title", type = "string" },
    { name = "description", type = "string", optional = true },
    { name = "species", type = "string" },
    { name = "species_slug", type = "string" },
    { name = "keywords", type = "list(string)" },
    { name = "taken_at", type = "string" },
    { name = "camera", type = "string", optional = true },
    { name = "lens", type = "string", optional = true },
    { name = "width", type = "int", optional = true },
    { name = "height", type = "int", optional = true },
  ]
  constraints = [
    { name = "safe_slug", rule = "!species_slug.contains('/') && !species_slug.contains('..')", message = "a species slug can't hold a path" },
  ]
  depends_on = [arch_project.this]
}

# ImageResizer publishes web images of an original. The aws_s3_image_transform kind implements
# Transform, so the port declares it with the kind's signature.
resource "arch_port" "image_resizer" {
  name   = "ImageResizer"
  domain = "photos"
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
  depends_on = [arch_project.this]
}

# PhotoImages turns each original upright, resizes it into WebP thumb, medium and full variants
# with no metadata (so no GPS location is published), and puts them in the images bucket at
# images/<species_slug>/<photo_id>-<variant>.webp. It loads sharp at run time, which the
# processor's bundle installs from the adapter's dependencies. The infrastructure names the
# images bucket in the variable of its environment output.
resource "arch_adapter" "photo_images" {
  name   = "PhotoImages"
  domain = arch_port.image_resizer.domain
  port   = arch_port.image_resizer.name
  type   = "s3"
  kind   = "aws_s3_image_transform"
  config = {
    variants      = "thumb:400,medium:1200,full:2400"
    quality       = "80"
    key_prefix    = "images/"
    fallback_slug = "bird"
  }
}

# SiteBuilder rebuilds the static site from the photo table. The aws_codebuild_trigger kind
# implements Start, so the port declares it with the kind's signature.
resource "arch_port" "site_builder" {
  name   = "SiteBuilder"
  domain = "photos"
  methods = [
    {
      name    = "Start"
      returns = "map(string)"
    },
  ]
  depends_on = [arch_project.this]
}

# SiteBuild starts a build of the site's CodeBuild project, unless one of its 5 newest builds is
# in progress and hasn't reached the BUILD phase, where the buildspec lists the photos, so a batch
# of uploads starts one build. A build at or past BUILD may have listed them before this photo, so
# SiteBuild waits up to 600 seconds for it to end and then starts one more, and no photo is left
# unpublished. The project runs one build at a time, so of the processors waiting, only one starts
# it. The infrastructure names the project in the variable of its environment output, and gives
# the processor a timeout longer than the wait.
resource "arch_adapter" "site_build" {
  name   = "SiteBuild"
  domain = arch_port.site_builder.domain
  port   = arch_port.site_builder.name
  type   = "codebuild"
  kind   = "aws_codebuild_trigger"
  config = {
    check_builds = "5"
    read_phase   = "BUILD"
    wait_seconds = "600"
  }
}

locals {
  # The description of an upload and its images, as the metadata and resizer adapters give them,
  # for ProcessPhoto's scenarios.
  lark_metadata = {
    photo_id     = "a1b2c3d4e5f6"
    source_key   = "uploads/horned-lark.jpg"
    title        = "Horned Lark"
    description  = "Photograph of Horned Lark"
    species      = "Horned Lark"
    species_slug = "horned-lark"
    keywords     = jsonencode(["Horned Lark"])
    taken_at     = "2024-05-01T07:15:00"
    width        = "1600"
    height       = "1200"
  }
  lark_images = merge(local.lark_metadata, {
    thumb_key     = "images/horned-lark/a1b2c3d4e5f6-thumb.webp"
    thumb_width   = "400"
    thumb_height  = "300"
    medium_key    = "images/horned-lark/a1b2c3d4e5f6-medium.webp"
    medium_width  = "1200"
    medium_height = "900"
    full_key      = "images/horned-lark/a1b2c3d4e5f6-full.webp"
    full_width    = "1600"
    full_height   = "1200"
  })
}

data "arch_behavior_spec" "process_photo" {
  domain   = arch_port.photo_table.domain
  use_case = "ProcessPhoto"
  security_policy = {
    authentication = "none"
    tenant_scoped  = false
    audit_log      = false
  }
  contract = {
    inputs = {
      bucket = { type = "string", required = true }
      key    = { type = "string", required = true }
    }
    outputs = {
      photo = { type = "map(string)" }
    }
  }
  invariants = {
    upload_key = "key.startsWith('uploads/')"
  }
  # The metadata and images givens are the JSON of their records, which the check steps decode.
  scenarios = [
    {
      id    = "core_recorded"
      given = { metadata = jsonencode(local.lark_metadata), images = jsonencode(local.lark_images) }
      when  = { bucket = "originals", key = "uploads/horned-lark.jpg" }
      then  = { expect_success = "true" }
    },
    {
      id    = "core_unreadable"
      given = { metadata = "error" }
      when  = { bucket = "originals", key = "uploads/horned-lark.jpg" }
      then  = { expect_error = "metadata" }
    },
    {
      id    = "core_bad_metadata"
      given = { metadata = jsonencode(merge(local.lark_metadata, { species = "" })) }
      when  = { bucket = "originals", key = "uploads/horned-lark.jpg" }
      then  = { expect_error = "valid_metadata" }
    },
    {
      id    = "core_unsafe_slug"
      given = { metadata = jsonencode(merge(local.lark_metadata, { species_slug = "../horned-lark" })) }
      when  = { bucket = "originals", key = "uploads/horned-lark.jpg" }
      then  = { expect_error = "invalid_input" }
    },
    {
      id    = "core_unresizable"
      given = { metadata = jsonencode(local.lark_metadata), images = "error" }
      when  = { bucket = "originals", key = "uploads/horned-lark.jpg" }
      then  = { expect_error = "images" }
    },
    {
      id    = "core_unsized"
      given = { metadata = jsonencode(local.lark_metadata), images = jsonencode(merge(local.lark_images, { thumb_width = "" })) }
      when  = { bucket = "originals", key = "uploads/horned-lark.jpg" }
      then  = { expect_error = "valid_photo" }
    },
    {
      id    = "core_unbuildable"
      given = { metadata = jsonencode(local.lark_metadata), images = jsonencode(local.lark_images), build = "error" }
      when  = { bucket = "originals", key = "uploads/horned-lark.jpg" }
      then  = { expect_error = "build" }
    },
    {
      id   = "core_outside_uploads"
      when = { bucket = "originals", key = "horned-lark.jpg" }
      then = { expect_error = "upload_key" }
    },
  ]
}

# ProcessPhoto describes an uploaded original from its metadata, checks the description is a
# PhotoDescription, publishes its web images, checks the description with the images' keys and
# sizes is a Photo, records it in the photo table, keyed by its photo_id, and then starts a
# rebuild of the site unless one is in progress. A record that fails a check fails ProcessPhoto with
# invalid_input before anything is published or recorded from it.
resource "arch_use_case" "process_photo" {
  name            = data.arch_behavior_spec.process_photo.use_case
  domain          = data.arch_behavior_spec.process_photo.domain
  spec_lock_id    = data.arch_behavior_spec.process_photo.spec_lock_id
  security_policy = data.arch_behavior_spec.process_photo.security_policy
  scenarios       = data.arch_behavior_spec.process_photo.scenarios
  contract        = data.arch_behavior_spec.process_photo.contract
  invariants      = data.arch_behavior_spec.process_photo.invariants
  dependencies = {
    images  = { port = arch_port.image_metadata.name, method = "Describe" }
    resizer = { port = arch_port.image_resizer.name, method = "Transform" }
    photos  = { port = arch_port.photo_table.name, method = "Put" }
    site    = { port = arch_port.site_builder.name, method = "Start" }
  }
  ports = {
    ImageMetadata = arch_port.image_metadata.methods
    ImageResizer  = arch_port.image_resizer.methods
    PhotoTable    = arch_port.photo_table.methods
    SiteBuilder   = arch_port.site_builder.methods
  }
  entities = {
    (arch_entity.photo_description.name) = {
      kind        = arch_entity.photo_description.kind
      id_key      = "photo_id"
      fields      = arch_entity.photo_description.fields
      constraints = arch_entity.photo_description.constraints
    }
    (arch_entity.photo.name) = {
      kind        = arch_entity.photo.kind
      id_key      = "photo_id"
      fields      = arch_entity.photo.fields
      constraints = arch_entity.photo.constraints
    }
  }
  steps = [
    {
      name = "metadata"
      call = "images"
      args = { bucket = "bucket", key = "key" }
    },
    {
      name   = "valid_metadata"
      check  = "metadata"
      entity = arch_entity.photo_description.name
    },
    {
      name = "images"
      call = "resizer"
      args = { bucket = "bucket", key = "key", photo = "metadata" }
    },
    {
      name   = "valid_photo"
      check  = "images"
      entity = arch_entity.photo.name
    },
    {
      name = "recorded"
      call = "photos"
      args = { item = "images" }
    },
    {
      name = "build"
      call = "site"
    },
  ]
  result = {
    photo = "images"
  }
}

# Processor runs ProcessPhoto for each original the originals bucket notifies it of, with its
# lambda_s3_event entry. Its bundle installs the npm packages the adapters load at run time.
resource "arch_composition_root" "processor" {
  name = "Processor"
  use_cases = [
    {
      name = arch_use_case.process_photo.name
      bindings = {
        images  = arch_adapter.photo_metadata.name
        resizer = arch_adapter.photo_images.name
        photos  = arch_adapter.photo_records.name
        site    = arch_adapter.site_build.name
      }
    },
  ]
  entry = { kind = "lambda_s3_event", use_case = arch_use_case.process_photo.name }
  dependencies = merge(
    arch_adapter.photo_records.dependencies,
    arch_adapter.photo_metadata.dependencies,
    arch_adapter.photo_images.dependencies,
    arch_adapter.site_build.dependencies,
  )
}

locals {
  # Each Lambda function's composition root, and the fragments whose changes rebuild its bundle.
  bundles = {
    api = {
      root      = arch_composition_root.api
      fragments = concat(arch_use_case.health.fragments, arch_composition_root.api.fragments)
    }
    uploads = {
      root = arch_composition_root.uploads
      fragments = concat(
        arch_port.upload_signer.fragments,
        arch_adapter.originals_upload.fragments,
        arch_port.token_verifier.fragments,
        arch_adapter.uploader_auth.fragments,
        arch_use_case.request_upload.fragments,
        arch_composition_root.uploads.fragments,
      )
    }
    processor = {
      root = arch_composition_root.processor
      fragments = concat(
        arch_port.photo_table.fragments,
        arch_adapter.photo_records.fragments,
        arch_port.image_metadata.fragments,
        arch_adapter.photo_metadata.fragments,
        arch_entity.photo_description.fragments,
        arch_entity.photo.fragments,
        arch_port.image_resizer.fragments,
        arch_adapter.photo_images.fragments,
        arch_port.site_builder.fragments,
        arch_adapter.site_build.fragments,
        arch_use_case.process_photo.fragments,
        arch_composition_root.processor.fragments,
      )
    }
  }
}

# Builds each bundle with the command its composition root gives, whenever the generated code
# or the command changes. Removing one removes its output, which arch doesn't manage, so destroy
# leaves no build output.
resource "terraform_data" "bundle" {
  for_each = local.bundles
  input = {
    target_path = var.target_path
    command     = each.value.root.bundle.command
    out_file    = each.value.root.bundle.out_file
    dir         = "dist/${each.value.root.name}"
    zip         = "dist/${each.value.root.name}.zip"
  }
  triggers_replace = concat([each.value.root.bundle.command], [for fragment in each.value.fragments : fragment.sha256])

  provisioner "local-exec" {
    command     = self.input.command
    working_dir = self.input.target_path
  }

  provisioner "local-exec" {
    when        = destroy
    command     = "rm -rf ${self.input.dir} ${self.input.zip} && (rmdir dist 2>/dev/null || true)"
    working_dir = self.input.target_path
  }
}

# Reads each bundle once it is built: at apply on the first run, and at plan afterwards. The
# whole bundle directory is zipped, with the packages installed beside the bundle.
data "archive_file" "bundle" {
  for_each    = terraform_data.bundle
  type        = "zip"
  source_dir  = "${each.value.output.target_path}/${each.value.output.dir}"
  output_path = "${each.value.output.target_path}/${each.value.output.zip}"
}

# The site's source, which the infrastructure uploads for its CodeBuild project to build: the
# site directory, made with the file provider, with the Catalog program, the SitePresenter and
# UploadPage bundles and the buildspec.
# Removing it removes the zip, after the bundles are removed, so destroy leaves no build output.
resource "terraform_data" "site_source" {
  input = {
    target_path = var.target_path
    zip         = "dist/site-source.zip"
  }

  provisioner "local-exec" {
    when        = destroy
    command     = "rm -f ${self.input.zip} && (rmdir dist 2>/dev/null || true)"
    working_dir = self.input.target_path
  }

  depends_on = [terraform_data.bundle]
}

data "arch_behavior_spec" "list_photos" {
  domain   = arch_port.photo_table.domain
  use_case = "ListPhotos"
  security_policy = {
    authentication = "none"
    tenant_scoped  = false
    audit_log      = false
  }
  contract = {
    inputs = {}
    outputs = {
      photos = { type = "list(map(string))" }
    }
  }
  scenarios = [
    {
      id   = "core_listed"
      when = {}
      then = { expect_success = "true" }
    },
    {
      id    = "core_unreadable"
      given = { photos = "error" }
      when  = {}
      then  = { expect_error = "photos" }
    },
  ]
}

# ListPhotos lists the photo table's records, the data the site is built from.
resource "arch_use_case" "list_photos" {
  name            = data.arch_behavior_spec.list_photos.use_case
  domain          = data.arch_behavior_spec.list_photos.domain
  spec_lock_id    = data.arch_behavior_spec.list_photos.spec_lock_id
  security_policy = data.arch_behavior_spec.list_photos.security_policy
  scenarios       = data.arch_behavior_spec.list_photos.scenarios
  contract        = data.arch_behavior_spec.list_photos.contract
  dependencies = {
    photos = { port = arch_port.photo_table.name, method = "List" }
  }
  ports = {
    PhotoTable = arch_port.photo_table.methods
  }
  steps = [
    {
      name = "photos"
      call = "photos"
    },
  ]
  result = {
    photos = "photos"
  }
}

# Photo is a photo table record as the site reads it. The processor records every value as a
# string, after checking the record decodes into a Photo; the presenter decodes the sizes as
# numbers and keywords from its JSON array with the same decoder, Photo.fromRecord.
resource "arch_entity" "photo" {
  name   = "Photo"
  domain = arch_port.photo_table.domain
  fields = [
    { name = "title", type = "string" },
    { name = "description", type = "string", optional = true },
    { name = "species", type = "string" },
    { name = "species_slug", type = "string" },
    { name = "keywords", type = "list(string)" },
    { name = "taken_at", type = "string", optional = true },
    { name = "thumb_key", type = "string" },
    { name = "thumb_width", type = "int" },
    { name = "thumb_height", type = "int" },
    { name = "medium_key", type = "string" },
    { name = "medium_width", type = "int" },
    { name = "medium_height", type = "int" },
    { name = "full_key", type = "string" },
    { name = "full_width", type = "int" },
    { name = "full_height", type = "int" },
  ]
  depends_on = [arch_project.this]
}

# SitePresenter turns ListPhotos' photos, sorted by title, into what the site's pages print, so
# the pages only loop and print. Its views feed Astro's getStaticPaths ({ params, props }), and
# the sitemap and robots.txt endpoints return its responses. At build time it reads photos.json,
# which the buildspec writes with Catalog, and the site's URL from SITE_URL. A photo missing a
# required value, or with one that isn't a number or a JSON list, fails the build, naming it.
resource "arch_presenter" "site" {
  name     = "SitePresenter"
  use_case = arch_use_case.list_photos.name
  output   = "photos"
  entity = {
    name   = arch_entity.photo.name
    domain = arch_entity.photo.domain
    fields = arch_entity.photo.fields
    id     = "photo_id"
  }
  sort_by = "photo.title"
  source = {
    json_file    = "photos.json"
    site_url_env = "SITE_URL"
    site_url     = "http://localhost:4321"
  }
  views = [
    # The home page's title, description and address.
    {
      name = "home"
      kind = "object"
      fields = {
        title       = "'Bird Photography'"
        description = "'Bird photographs, by species.'"
        canonical   = "site + '/'"
      }
    },
    # The home page's tiles: one per species, with its first photo.
    {
      name     = "species_tiles"
      group_by = "photo.species_slug"
      sort_by  = "photo.species"
      fields = {
        href         = "'/birds/' + photo.species_slug + '/'"
        name         = "photo.species"
        image_src    = "'/' + photo.thumb_key"
        image_width  = "photo.thumb_width"
        image_height = "photo.thumb_height"
        image_alt    = "photo.title"
      }
    },
    # A page per species, /birds/<species_slug>/, with every photo of the species.
    {
      name     = "species_pages"
      group_by = "photo.species_slug"
      sort_by  = "photo.species"
      params   = { species = "photo.species_slug" }
      fields = {
        title       = "photo.species"
        description = "'Photographs of the ' + photo.species + '.'"
        canonical   = "site + '/birds/' + photo.species_slug + '/'"
      }
      items = {
        href         = "'/birds/' + photo.species_slug + '/' + photo.id + '/'"
        label        = "photo.title"
        image_src    = "'/' + photo.medium_key"
        image_width  = "photo.medium_width"
        image_height = "photo.medium_height"
        image_alt    = "photo.title"
      }
    },
    # A page per photo, /birds/<species_slug>/<photo_id>/, with the photo at full size and
    # ImageObject structured data so search engines can index the image.
    {
      name   = "photo_pages"
      params = { species = "photo.species_slug", photo = "photo.id" }
      fields = {
        title        = "photo.title"
        description  = "photo.description"
        canonical    = "site + '/birds/' + photo.species_slug + '/' + photo.id + '/'"
        image_src    = "'/' + photo.full_key"
        image_width  = "photo.full_width"
        image_height = "photo.full_height"
        image_alt    = "photo.title"
        image_url    = "site + '/' + photo.full_key"
        species_href = "'/birds/' + photo.species_slug + '/'"
        species_name = "photo.species"
        keywords     = "photo.keywords.join(', ')"
      }
      json_ld = {
        kind = "schema_org_image_object"
        fields = {
          name            = "photo.title"
          caption         = "photo.description != '' ? photo.description : photo.title"
          description     = "photo.description != '' ? photo.description : photo.title"
          content_url     = "site + '/' + photo.full_key"
          thumbnail_url   = "site + '/' + photo.thumb_key"
          url             = "site + '/birds/' + photo.species_slug + '/' + photo.id + '/'"
          encoding_format = "'image/webp'"
          width           = "photo.full_width"
          height          = "photo.full_height"
          keywords        = "photo.keywords.join(', ')"
          date_created    = "photo.taken_at"
        }
      }
    },
    # Every page, and the full image on each photo's page, so search engines find the photos.
    {
      name = "sitemap_xml"
      kind = "sitemap_xml"
      sources = [
        { view = "home", loc = "canonical" },
        { view = "species_pages", loc = "canonical" },
        { view = "photo_pages", loc = "canonical", image = "image_url" },
      ]
    },
    # Every crawler may index the whole site, and the sitemap lists its pages.
    {
      name   = "robots_txt"
      kind   = "robots_txt"
      fields = { sitemap = "site + '/sitemap.xml'" }
    },
  ]
}

# Catalog runs ListPhotos from the command line, printing the photos as JSON, so the site's build
# reads the table with generated code.
resource "arch_composition_root" "catalog" {
  name = "Catalog"
  use_cases = [
    {
      name     = arch_use_case.list_photos.name
      bindings = { photos = arch_adapter.photo_records.name }
    },
  ]
  entry = { kind = "cli", use_case = arch_use_case.list_photos.name }
}

# The site directory, which the site's build runs in. Destroy removes it with what's in it.
resource "file_local_directory" "site" {
  path        = "${var.target_path}/site"
  permissions = "0755"
  depends_on  = [arch_project.this]
}

# Bundles Catalog into one file that plain node runs, and copies it into the site directory,
# whenever the generated code or the command changes.
resource "terraform_data" "catalog" {
  input = {
    target_path = var.target_path
    command     = arch_composition_root.catalog.bundle.command
    out_file    = arch_composition_root.catalog.bundle.out_file
    dir         = "dist/${arch_composition_root.catalog.name}"
    site_file   = "${file_local_directory.site.path}/catalog.mjs"
  }
  triggers_replace = concat([arch_composition_root.catalog.bundle.command], [
    for fragment in concat(
      arch_port.photo_table.fragments,
      arch_adapter.photo_records.fragments,
      arch_use_case.list_photos.fragments,
      arch_composition_root.catalog.fragments,
    ) : fragment.sha256
  ])

  provisioner "local-exec" {
    command     = "${self.input.command} && cp ${self.input.out_file} ${self.input.site_file}"
    working_dir = self.input.target_path
  }

  provisioner "local-exec" {
    when        = destroy
    command     = "rm -rf ${self.input.dir} ${self.input.site_file} && (rmdir dist 2>/dev/null || true)"
    working_dir = self.input.target_path
  }
}

# The site's buildspec. CodeBuild gives the build its role's credentials through the container
# credentials endpoint, which the generated adapters read. It writes photos.json with Catalog,
# builds the Astro site from it, indexes the pages for search with Pagefind, syncs the pages to
# the site bucket (leaving the processor's images/ alone) and invalidates CloudFront's cache. The
# infrastructure sets SITE_URL, which the sitemap and the structured data use, SITE_BUCKET and
# SITE_DISTRIBUTION_ID.
resource "file_local" "buildspec" {
  directory   = file_local_directory.site.path
  name        = "buildspec.yml"
  permissions = "0644"
  contents    = <<-EOT
    version: 0.2
    env:
      variables:
        ASTRO_TELEMETRY_DISABLED: "1"
    phases:
      install:
        runtime-versions:
          nodejs: 24
      build:
        commands:
          - node catalog.mjs '{}' > photos.json
          - npm install --no-audit --no-fund
          - npm run build
          - npx pagefind --site dist
          - aws s3 sync dist/ "s3://$SITE_BUCKET/" --delete --exclude "images/*"
          - aws cloudfront create-invalidation --distribution-id "$SITE_DISTRIBUTION_ID" --paths "/*"
  EOT
}

locals {
  # The Astro site's source files, under site/ in this module.
  site_files = fileset("${path.module}/site", "**")
}

# The site's source directories down to birds/[species]. One directory resource makes them all,
# and its destroy removes site/src, the first directory it made, after the files in it are removed.
resource "file_local_directory" "site_pages" {
  path        = "${file_local_directory.site.path}/src/pages/birds/[species]"
  permissions = "0755"
}

# The upload page's directory, beside birds/. It is made after the pages directory, so it is the
# only directory it makes, and it is removed before it.
resource "file_local_directory" "upload_page" {
  path        = "${file_local_directory.site.path}/src/pages/upload"
  permissions = "0755"
  depends_on  = [file_local_directory.site_pages]
}

# Writes the Astro site's source files into the site directory.
resource "file_local" "site" {
  for_each    = local.site_files
  directory   = dirname("${file_local_directory.site.path}/${each.value}")
  name        = basename(each.value)
  permissions = "0644"
  contents    = file("${path.module}/site/${each.value}")
  depends_on  = [file_local_directory.site_pages, file_local_directory.upload_page]
}

# Bundles SitePresenter, with the Photo entity it decodes into, into one ES module the site's
# pages import, and copies it into the site's source, whenever the generated code changes.
resource "terraform_data" "site_presenter" {
  input = {
    target_path = var.target_path
    command = join(" ", [
      "npx --no esbuild presenters/${arch_presenter.site.name}.ts --bundle --platform=node --target=node24",
      "--format=esm --outfile=dist/${arch_presenter.site.name}/presenter.mjs",
    ])
    out_file  = "dist/${arch_presenter.site.name}/presenter.mjs"
    dir       = "dist/${arch_presenter.site.name}"
    site_file = "${file_local_directory.site.path}/src/presenter.mjs"
  }
  triggers_replace = [
    for fragment in concat(arch_entity.photo.fragments, arch_presenter.site.fragments) : fragment.sha256
  ]

  provisioner "local-exec" {
    command     = "${self.input.command} && cp ${self.input.out_file} ${self.input.site_file}"
    working_dir = self.input.target_path
  }

  provisioner "local-exec" {
    when        = destroy
    command     = "rm -rf ${self.input.dir} ${self.input.site_file} && (rmdir dist 2>/dev/null || true)"
    working_dir = self.input.target_path
  }

  # site/src, which the pages directory makes, holds the bundle, and is removed after it.
  depends_on = [file_local_directory.site_pages]
}

# Bundles UploadPage's browser entry, with the adapters it constructs, into one ES module for
# browsers, and copies it into the site's source, whenever the generated code or the command
# changes. The upload page imports attributes from it at build time, and its client script
# imports mount, which Astro bundles for the browser.
resource "terraform_data" "site_upload" {
  input = {
    target_path = var.target_path
    command     = arch_composition_root.upload_page.bundle.command
    out_file    = arch_composition_root.upload_page.bundle.out_file
    dir         = "dist/${arch_composition_root.upload_page.name}"
    site_file   = "${file_local_directory.site.path}/src/upload.mjs"
  }
  triggers_replace = concat([arch_composition_root.upload_page.bundle.command], [
    for fragment in concat(
      arch_port.uploader_sign_in.fragments,
      arch_adapter.uploader_srp.fragments,
      arch_port.photo_sender.fragments,
      arch_adapter.originals_sender.fragments,
      arch_use_case.upload_photo.fragments,
      arch_composition_root.upload_page.fragments,
    ) : fragment.sha256
  ])

  provisioner "local-exec" {
    command     = "${self.input.command} && cp ${self.input.out_file} ${self.input.site_file}"
    working_dir = self.input.target_path
  }

  provisioner "local-exec" {
    when        = destroy
    command     = "rm -rf ${self.input.dir} ${self.input.site_file} && (rmdir dist 2>/dev/null || true)"
    working_dir = self.input.target_path
  }

  # site/src, which the pages directory makes, holds the bundle, and is removed after it.
  depends_on = [file_local_directory.site_pages]
}

data "archive_file" "site_source" {
  type        = "zip"
  source_dir  = file_local_directory.site.path
  output_path = "${terraform_data.site_source.output.target_path}/${terraform_data.site_source.output.zip}"
  excludes    = ["photos.json", "node_modules/**", "dist/**", ".astro/**"]
  depends_on  = [terraform_data.catalog, terraform_data.site_presenter, terraform_data.site_upload, file_local.buildspec, file_local.site]
}
