provider "arch" {
  target_path = var.target_path
  language    = "typescript"
}

resource "arch_project" "this" {
  module  = "photos"
  install = var.install
}

# Signs the uploader in. The aws_cognito_srp kind implements SignIn, so the port declares it with
# the kind's signature, which is also the one a browser entry's sign_in adapter needs.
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

# The adapter signs in with SRP, using fetch, BigInt and WebCrypto, so it runs in browsers, and
# adapters/UploaderSrp.spec.ts tests it offline against known answers.
resource "arch_adapter" "uploader_srp" {
  name   = "UploaderSrp"
  domain = arch_port.uploader_sign_in.domain
  port   = arch_port.uploader_sign_in.name
  type   = "cognito"
  kind   = "aws_cognito_srp"
  config = { token_use = var.token_use }
}

# A client for the photo API, which UploadPhoto calls with the uploader's token.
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

resource "arch_adapter" "photo_api" {
  name   = "PhotoApi"
  domain = arch_port.photo_api.domain
  port   = arch_port.photo_api.name
  type   = "http"
  kind   = "http_json"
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
      token     = { type = "string", required = true }
      file_name = { type = "string", required = true }
    }
    outputs = {
      key = { type = "string" }
    }
  }
  invariants = {
    name_given = "size(file_name) > 0"
  }
  scenarios = [
    {
      id   = "core_uploaded"
      when = { token = "t", file_name = "horned-lark.jpg" }
      then = { expect_success = "true" }
    },
  ]
}

# UploadPhoto posts the file's name and the token to the photo API, which answers with the key.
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
      args = { path = "'/photos/' + file_name", body = "token" }
    },
  ]
  result = {
    key = "posted"
  }
}

# UploadPage's browser entry signs the uploader in with UploaderSrp, which it constructs with the
# user pool and app client IDs read from the page, then runs UploadPhoto for each dropped file.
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
    sign_in  = arch_adapter.uploader_srp.name
  }
}
