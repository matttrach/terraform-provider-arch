provider "arch" {
  target_path = var.target_path
  language    = var.language
}

resource "arch_project" "this" {
  module  = var.language == "typescript" ? "birds" : "example.com/birds"
  install = var.install
}

# A photo of a bird. The rating field is added by the second apply of the test.
resource "arch_entity" "photo" {
  name   = "Photo"
  domain = "catalog"
  fields = concat([
    { name = "species", type = "string", optional = false },
    { name = "taken_at", type = "time", optional = false },
    { name = "width", type = "int", optional = false },
    { name = "aspect_ratio", type = "double", optional = false },
    { name = "public", type = "bool", optional = false },
    { name = "caption", type = "string", optional = true },
    ], var.with_rating ? [
    { name = "rating", type = "int", optional = true },
  ] : [])
  depends_on = [arch_project.this]
}

# An album references photos by interpolating their entity's name, so Photo is generated first.
resource "arch_entity" "album" {
  name   = "Album"
  domain = "catalog"
  fields = [
    { name = "title", type = "string", optional = false },
    { name = "photos", type = "list(${arch_entity.photo.name})", optional = false },
    { name = "cover", type = arch_entity.photo.name, optional = true },
    { name = "tags", type = "map(string)", optional = true },
  ]
  depends_on = [arch_project.this]
}
