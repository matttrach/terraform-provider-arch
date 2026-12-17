provider "arch" {
  target_path = var.target_path
  language    = var.language
}

resource "arch_project" "this" {
  module  = var.language == "typescript" ? "birds" : "example.com/birds"
  install = var.install
}

# A photo of a bird: its id is read from the record's photo_id, and it must be at least 100
# pixels wide. arch_entity generates Photo.fromRecord (TypeScript) or PhotoFromRecord (Go), which
# decodes a record of strings into a Photo.
resource "arch_entity" "photo" {
  name   = "Photo"
  domain = "catalog"
  fields = [
    { name = "species", type = "string", optional = false },
    { name = "width", type = "int", optional = false },
    { name = "taken_at", type = "time", optional = true },
  ]
  constraints = [
    { name = "wide_enough", rule = "width >= 100", message = "a photo must be at least 100 pixels wide" },
  ]
  depends_on = [arch_project.this]
}

# PhotoSource describes an uploaded photo as a record of strings, as a metadata reader would.
resource "arch_port" "photo_source" {
  name   = "PhotoSource"
  domain = arch_entity.photo.domain
  methods = [
    {
      name    = "Describe"
      params  = [{ name = "key", type = "string" }]
      returns = "map(string)"
    },
  ]
  depends_on = [arch_project.this]
}

data "arch_behavior_spec" "import_photo" {
  domain   = arch_port.photo_source.domain
  use_case = "ImportPhoto"
  security_policy = {
    authentication = "none"
    tenant_scoped  = false
    audit_log      = false
  }
  contract = {
    inputs = {
      key = { type = "string", required = true }
    }
    outputs = {
      photo = { type = "map(string)" }
    }
  }
  # A given for a map(string) step is the JSON of its record.
  scenarios = [
    {
      id    = "core_imported"
      given = { described = jsonencode({ photo_id = "p1", species = "heron", width = "640", taken_at = "2026-05-01T06:30:00Z" }) }
      when  = { key = "uploads/heron.jpg" }
      then  = { expect_success = "true" }
    },
    {
      id    = "core_no_species"
      given = { described = jsonencode({ photo_id = "p2", width = "640" }) }
      when  = { key = "uploads/lark.jpg" }
      then  = var.mismatch ? { expect_success = "true" } : { expect_error = "valid_photo" }
    },
    {
      id    = "core_too_narrow"
      given = { described = jsonencode({ photo_id = "p3", species = "wren", width = "50" }) }
      when  = { key = "uploads/wren.jpg" }
      then  = { expect_error = "invalid_input" }
    },
    {
      id    = "core_bad_time"
      given = { described = jsonencode({ photo_id = "p4", species = "owl", width = "640", taken_at = "May 1st" }) }
      when  = { key = "uploads/owl.jpg" }
      then  = { expect_error = "valid_photo" }
    },
    {
      id    = "core_unreadable"
      given = { described = "error" }
      when  = { key = "uploads/heron.jpg" }
      then  = { expect_error = "described" }
    },
  ]
}

# ImportPhoto describes the photo, then checks the record is a valid Photo before returning it:
# a record that isn't fails Execute with invalid_input and the decoder's message, such as
# "described is not a valid Photo: missing species".
resource "arch_use_case" "import_photo" {
  name            = data.arch_behavior_spec.import_photo.use_case
  domain          = data.arch_behavior_spec.import_photo.domain
  spec_lock_id    = data.arch_behavior_spec.import_photo.spec_lock_id
  security_policy = data.arch_behavior_spec.import_photo.security_policy
  scenarios       = data.arch_behavior_spec.import_photo.scenarios
  contract        = data.arch_behavior_spec.import_photo.contract
  dependencies = {
    source = { port = arch_port.photo_source.name, method = "Describe" }
  }
  ports = { PhotoSource = arch_port.photo_source.methods }
  entities = {
    (arch_entity.photo.name) = {
      kind        = arch_entity.photo.kind
      id_key      = "photo_id"
      fields      = arch_entity.photo.fields
      constraints = arch_entity.photo.constraints
    }
  }
  steps = [
    {
      name = "described"
      call = "source"
      args = { key = "key" }
    },
    {
      name   = "valid_photo"
      check  = "described"
      entity = arch_entity.photo.name
    },
  ]
  result = {
    photo = "described"
  }
}
