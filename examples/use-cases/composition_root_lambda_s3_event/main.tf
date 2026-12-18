provider "arch" {
  target_path = var.target_path
  language    = "typescript"
}

resource "arch_project" "this" {
  module  = "photos"
  install = var.install
}

# Stores photos as string maps. The aws_dynamodb_repository kind implements Put, Get and List, so
# the port declares all three with the kind's signatures.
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

# Reads and writes a DynamoDB table whose partition key is photo_id, with the DynamoDB JSON API
# signed by node:crypto. The infrastructure names the table in the variable of the environment
# output.
resource "arch_adapter" "photo_table" {
  name   = "PhotoTable"
  domain = arch_port.photo_table.domain
  port   = arch_port.photo_table.name
  type   = "dynamodb"
  kind   = "aws_dynamodb_repository"
  config = { key = "photo_id" }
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
      photo_id = { type = "string" }
    }
  }
  invariants = {
    upload_key = "key.startsWith('uploads/')"
  }
  scenarios = [
    {
      id   = "core_recorded"
      when = { bucket = "originals", key = "uploads/horned-lark.jpg" }
      then = { expect_success = "true", photo_id = "uploads/horned-lark.jpg" }
    },
    {
      id   = "core_outside_uploads"
      when = { bucket = "originals", key = "horned-lark.jpg" }
      then = { expect_error = "upload_key" }
    },
  ]
}

# ProcessPhoto records an uploaded object in the photo table. The item is a map literal of the
# inputs, keyed by photo_id.
resource "arch_use_case" "process_photo" {
  name            = data.arch_behavior_spec.process_photo.use_case
  domain          = data.arch_behavior_spec.process_photo.domain
  spec_lock_id    = data.arch_behavior_spec.process_photo.spec_lock_id
  security_policy = data.arch_behavior_spec.process_photo.security_policy
  scenarios       = data.arch_behavior_spec.process_photo.scenarios
  contract        = data.arch_behavior_spec.process_photo.contract
  invariants      = data.arch_behavior_spec.process_photo.invariants
  dependencies = {
    table = { port = arch_port.photo_table.name, method = "Put" }
  }
  ports = { PhotoTable = arch_port.photo_table.methods }
  steps = [
    {
      name = "recorded"
      call = "table"
      args = { item = "{'photo_id': key, 'source_key': key, 'bucket': bucket}" }
    },
  ]
  result = {
    photo_id = "key"
  }
}

# Processor binds ProcessPhoto's table to PhotoTable, and its lambda_s3_event entry exports a
# handler that runs ProcessPhoto for each record of an S3 event notification.
resource "arch_composition_root" "processor" {
  name = "Processor"
  use_cases = [
    {
      name     = arch_use_case.process_photo.name
      bindings = { table = arch_adapter.photo_table.name }
    },
  ]
  entry = { kind = "lambda_s3_event", use_case = arch_use_case.process_photo.name }
}
