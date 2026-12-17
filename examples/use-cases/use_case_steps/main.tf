provider "arch" {
  target_path = var.target_path
  language    = var.language
}

resource "arch_project" "this" {
  module  = var.language == "typescript" ? "birds" : "example.com/birds"
  install = var.install
}

resource "arch_entity" "photo" {
  name   = "Photo"
  domain = "catalog"
  fields = [
    { name = "species", type = "string", optional = false },
  ]
  depends_on = [arch_project.this]
}

resource "arch_port" "photo_store" {
  name   = "PhotoStore"
  domain = arch_entity.photo.domain
  methods = [
    {
      name             = "FindByID"
      params           = [{ name = "id", type = "string" }]
      returns          = arch_entity.photo.name
      returns_optional = true
    },
    {
      name    = "CountViews"
      params  = [{ name = "id", type = "string" }]
      returns = "int"
    },
  ]
  depends_on = [arch_project.this]
}

data "arch_behavior_spec" "get_photo" {
  domain   = arch_port.photo_store.domain
  use_case = "GetPhoto"
  security_policy = {
    authentication = "none"
    tenant_scoped  = false
    audit_log      = false
  }
  contract = {
    inputs = {
      photo_id = { type = "string", required = true }
      viewer   = { type = "string", required = true }
    }
    outputs = {
      photo = { type = arch_entity.photo.name }
      views = { type = "int" }
    }
  }
  invariants = {
    photo_id_given = "size(photo_id) > 0"
  }
  scenarios = [
    {
      id   = "core_found"
      when = { photo_id = "p1", viewer = "ann" }
      then = { expect_success = "true" }
    },
    {
      id   = "core_banned"
      when = { photo_id = "p1", viewer = "banned" }
      then = { expect_error = "forbidden" }
    },
  ]
}

# GetPhoto fails banned viewers, finds the photo (failing with not_found when there is none) and
# counts its views. Without steps (with_steps = false) it has no Execute, Output or Error.
resource "arch_use_case" "get_photo" {
  name            = data.arch_behavior_spec.get_photo.use_case
  domain          = data.arch_behavior_spec.get_photo.domain
  spec_lock_id    = data.arch_behavior_spec.get_photo.spec_lock_id
  security_policy = data.arch_behavior_spec.get_photo.security_policy
  scenarios       = data.arch_behavior_spec.get_photo.scenarios
  contract        = data.arch_behavior_spec.get_photo.contract
  invariants      = data.arch_behavior_spec.get_photo.invariants
  dependencies = {
    photos = { port = arch_port.photo_store.name, method = "FindByID" }
    views  = { port = arch_port.photo_store.name, method = "CountViews" }
  }
  ports = var.with_steps ? { PhotoStore = arch_port.photo_store.methods } : null
  steps = var.with_steps ? [
    {
      name = "banned"
      when = "viewer == 'banned'"
      fail = { kind = "forbidden", message = "viewer is banned" }
    },
    {
      name       = "found"
      call       = "photos"
      args       = { id = "photo_id" }
      if_missing = { kind = "not_found", message = "no such photo" }
    },
    {
      name = "count"
      call = "views"
      args = { id = "photo_id" }
    },
  ] : null
  result = var.with_steps ? {
    photo = "found"
    views = "count + 1"
  } : null
}
