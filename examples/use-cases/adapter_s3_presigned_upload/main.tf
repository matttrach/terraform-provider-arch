provider "arch" {
  target_path = var.target_path
  language    = "typescript"
}

resource "arch_project" "this" {
  module  = "photos"
  install = var.install
}

# Signs the uploader in with SRP, for the page's sign-in form.
resource "arch_port" "uploader_sign_in" {
  name   = "UploaderSignIn"
  domain = "uploads"
  methods = [
    {
      name = "SignIn"
      params = [
        { name = "username", type = "string" },
        { name = "password", type = "string" },
      ]
      returns          = "string"
      returns_optional = true
    },
  ]
  depends_on = [arch_project.this]
}

resource "arch_adapter" "uploader_srp" {
  name   = "UploaderSrp"
  domain = arch_port.uploader_sign_in.domain
  port   = arch_port.uploader_sign_in.name
  type   = "cognito"
  kind   = "aws_cognito_srp"
}

# Sends a photo to the originals bucket. The aws_s3_presigned_upload kind implements Send, so the
# port declares it with the kind's signature.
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

# OriginalsSender asks the signer for a presigned POST with the uploader's token, then posts the
# photo to the bucket with it. adapters/OriginalsSender.spec.ts tests it offline.
resource "arch_adapter" "originals_sender" {
  name   = "OriginalsSender"
  domain = arch_port.photo_sender.domain
  port   = arch_port.photo_sender.name
  type   = "s3"
  kind   = "aws_s3_presigned_upload"
  config = { timeout_ms = tostring(var.timeout_ms) }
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
  invariants = {
    jpeg_only        = "content_type == 'image/jpeg'"
    file_name_length = "size(file_name) > 0 && size(file_name) <= 255"
    max_size         = "size > 0 && size <= 26214400"
  }
  scenarios = [
    {
      id    = "core_sent"
      given = { key = "uploads/1-horned-lark.jpg" }
      when = {
        token        = "t"
        file_name    = "horned-lark.jpg"
        content_type = "image/jpeg"
        size         = "1024"
        file_url     = "blob:horned-lark"
      }
      then = { expect_success = "true", key = "uploads/1-horned-lark.jpg" }
    },
    {
      id = "core_not_jpeg"
      when = {
        token        = "t"
        file_name    = "horned-lark.png"
        content_type = "image/png"
        size         = "1024"
        file_url     = "blob:horned-lark"
      }
      then = { expect_error = "jpeg_only" }
    },
    {
      id = "core_too_big"
      when = {
        token        = "t"
        file_name    = "horned-lark.jpg"
        content_type = "image/jpeg"
        size         = "26214401"
        file_url     = "blob:horned-lark"
      }
      then = { expect_error = "max_size" }
    },
    {
      id    = "core_signed_out"
      given = { key = "absent" }
      when = {
        token        = "expired"
        file_name    = "horned-lark.jpg"
        content_type = "image/jpeg"
        size         = "1024"
        file_url     = "blob:horned-lark"
      }
      then = { expect_error = "unauthorized" }
    },
  ]
}

# UploadPhoto checks the photo in the browser, then sends it. A token the signer refuses fails
# with unauthorized, which signs the page out and keeps the photo queued.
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

# UploadPage's browser entry signs the uploader in with UploaderSrp, then sends each dropped photo
# with OriginalsSender. It constructs both with the environment it reads from the page.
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
