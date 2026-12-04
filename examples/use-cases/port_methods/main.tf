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

# A store of photos. Its methods interpolate the entity's name, so Photo is generated first. Without
# methods (with_methods = false) the port is an empty interface and has no fake.
resource "arch_port" "photo_store" {
  name   = "PhotoStore"
  domain = arch_entity.photo.domain
  methods = var.with_methods ? [
    {
      name   = "Save"
      params = [{ name = "photo", type = arch_entity.photo.name }]
    },
    {
      name             = "FindByID"
      params           = [{ name = "id", type = "string" }]
      returns          = arch_entity.photo.name
      returns_optional = true
    },
    {
      name    = "List"
      returns = "list(${arch_entity.photo.name})"
    },
  ] : null
  depends_on = [arch_project.this]
}

# The adapter embeds (Go) or extends (TypeScript) UnimplementedPhotoStore, so it compiles whatever
# methods the port has.
resource "arch_adapter" "photo_store_s3" {
  name   = "PhotoStoreS3"
  domain = arch_port.photo_store.domain
  port   = arch_port.photo_store.name
  type   = "s3"
}
