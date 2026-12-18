provider "arch" {
  target_path = var.target_path
  language    = "typescript"
}

resource "arch_project" "this" {
  module  = "photos"
  install = var.install
}

# A client for the photo API. The http_json kind implements Get and Post, so the port declares both
# with the kind's signatures.
resource "arch_port" "photo_api" {
  name   = "PhotoApi"
  domain = "photos"
  methods = [
    {
      name             = "Get"
      params           = [{ name = "path", type = "string" }]
      returns          = "string"
      returns_optional = true
    },
    {
      name    = "Post"
      params  = [{ name = "path", type = "string" }, { name = "body", type = "string" }]
      returns = "string"
    },
  ]
  depends_on = [arch_project.this]
}

# Calls the API with fetch, so it runs in browsers. The infrastructure names the API's base URL in
# the variable of the environment output.
resource "arch_adapter" "photo_api" {
  name   = "PhotoApi"
  domain = arch_port.photo_api.domain
  port   = arch_port.photo_api.name
  type   = "http"
  kind   = "http_json"
  config = { timeout_ms = "5000" }
}

# Signs the uploader in. A sign_in adapter's port declares SignIn(username, password) returning an
# optional token: undefined for a wrong username or password.
resource "arch_port" "uploader_sign_in" {
  name   = "UploaderSignIn"
  domain = "photos"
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

# Without a kind, the adapter extends UnimplementedUploaderSignIn and is written by hand.
resource "arch_adapter" "uploader" {
  name   = "Uploader"
  domain = arch_port.uploader_sign_in.domain
  port   = arch_port.uploader_sign_in.name
  type   = "cognito"
}

data "arch_behavior_spec" "upload_photo" {
  domain   = arch_port.photo_api.domain
  use_case = "UploadPhoto"
  security_policy = {
    authentication = "none"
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
    jpeg_only = "content_type == 'image/jpeg'"
  }
  scenarios = [
    {
      id = "core_uploaded"
      when = {
        token        = "t"
        file_name    = "horned-lark.jpg"
        content_type = "image/jpeg"
        size         = "1024"
        file_url     = "blob:horned-lark"
      }
      then = { expect_success = "true" }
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
  ]
}

# UploadPhoto posts the file's name to the photo API, which answers with the key of the photo.
resource "arch_use_case" "upload_photo" {
  name            = data.arch_behavior_spec.upload_photo.use_case
  domain          = data.arch_behavior_spec.upload_photo.domain
  spec_lock_id    = data.arch_behavior_spec.upload_photo.spec_lock_id
  security_policy = data.arch_behavior_spec.upload_photo.security_policy
  scenarios       = data.arch_behavior_spec.upload_photo.scenarios
  contract        = data.arch_behavior_spec.upload_photo.contract
  invariants      = data.arch_behavior_spec.upload_photo.invariants
  dependencies = {
    api = { port = arch_port.photo_api.name, method = "Post" }
  }
  ports = { PhotoApi = arch_port.photo_api.methods }
  steps = [
    {
      name = "posted"
      call = "api"
      args = { path = "'/photos/' + file_name", body = "content_type" }
    },
  ]
  result = {
    key = "posted"
  }
}

# UploadPage binds UploadPhoto's api to PhotoApi, and its browser entry generates a page that signs
# the uploader in with Uploader and runs UploadPhoto for each file dropped on it.
resource "arch_composition_root" "upload_page" {
  name = "UploadPage"
  use_cases = [
    {
      name     = arch_use_case.upload_photo.name
      bindings = { api = arch_adapter.photo_api.name }
    },
  ]
  entry = {
    kind     = "browser"
    use_case = arch_use_case.upload_photo.name
    sign_in  = arch_adapter.uploader.name
  }
}
