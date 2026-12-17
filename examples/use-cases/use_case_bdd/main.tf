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
    {
      name   = "RecordView"
      params = [{ name = "id", type = "string" }]
    },
  ]
  depends_on = [arch_project.this]
}

# The core scenarios. given stubs the result of a step's call by the step's name; then holds
# expect_success, expect_error, or the value each scalar output must have.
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
      added = { type = "int" }
    }
  }
  invariants = {
    photo_id_given = "size(photo_id) > 0"
  }
  scenarios = [
    {
      id    = "core_found"
      given = { before = "41", after = "42" }
      when  = { photo_id = "p1", viewer = "ann" }
      # wrong_views expects a views count Execute doesn't return, so the generated test fails.
      then = { expect_success = "true", views = var.wrong_views ? "43" : "42", added = "1" }
    },
    {
      id   = "core_banned"
      when = { photo_id = "p1", viewer = "banned" }
      then = { expect_error = "forbidden" }
    },
    {
      id   = "core_invalid"
      when = { photo_id = "", viewer = "ann" }
      then = { expect_error = "photo_id_given" }
    },
  ]
}

data "arch_edge_scenarios" "get_photo" {
  spec_lock_id = data.arch_behavior_spec.get_photo.spec_lock_id
  scenarios = [
    {
      id    = "edge_missing"
      given = { found = "absent" }
      when  = { photo_id = "p2", viewer = "ann" }
      then  = { expect_error = "not_found" }
    },
    {
      id    = "edge_hidden"
      given = { before = "-1" }
      when  = { photo_id = "p1", viewer = "ann" }
      then  = { expect_error = "not_found" }
    },
    {
      id    = "edge_store_down"
      given = { touch = "error" }
      when  = { photo_id = "p1", viewer = "ann" }
      then  = { expect_error = "touch" }
    },
  ]
}

# GetPhoto fails banned viewers, finds the photo, counts its views before and after recording a
# view, and returns both counts. Each scenario becomes a test that runs Execute against the
# generated fake of PhotoStore, so a scenario Execute doesn't meet fails the apply.
resource "arch_use_case" "get_photo" {
  name            = data.arch_behavior_spec.get_photo.use_case
  domain          = data.arch_behavior_spec.get_photo.domain
  spec_lock_id    = data.arch_behavior_spec.get_photo.spec_lock_id
  security_policy = data.arch_behavior_spec.get_photo.security_policy
  scenarios       = data.arch_behavior_spec.get_photo.scenarios
  edge_lock_id    = data.arch_edge_scenarios.get_photo.edge_lock_id
  edge_scenarios  = data.arch_edge_scenarios.get_photo.scenarios
  contract        = data.arch_behavior_spec.get_photo.contract
  invariants      = data.arch_behavior_spec.get_photo.invariants
  dependencies = {
    photos = { port = arch_port.photo_store.name, method = "FindByID" }
    touch  = { port = arch_port.photo_store.name, method = "RecordView" }
    views  = { port = arch_port.photo_store.name, method = "CountViews" }
  }
  ports = { PhotoStore = arch_port.photo_store.methods }
  steps = [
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
      name = "before"
      call = "views"
      args = { id = "photo_id" }
    },
    {
      name = "hidden"
      when = "before < 0"
      fail = { kind = "not_found", message = "photo is hidden" }
    },
    {
      name = "touch"
      call = "touch"
      args = { id = "photo_id" }
    },
    {
      name = "after"
      call = "views"
      args = { id = "photo_id" }
    },
  ]
  result = {
    photo = "found"
    views = "after"
    added = "after - before"
  }
}
