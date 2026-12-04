# Writes domain/billing/User.go (domain/billing/User.ts for TypeScript).
resource "arch_entity" "user" {
  name   = "User"
  domain = "billing"
}

# An entity with typed fields. Album references Photo, so Photo is generated first.
resource "arch_entity" "photo" {
  name   = "Photo"
  domain = "catalog"
  fields = [
    { name = "species", type = "string" },
    { name = "taken_at", type = "time" },
    { name = "caption", type = "string", optional = true },
  ]
}

resource "arch_entity" "album" {
  name   = "Album"
  domain = "catalog"
  fields = [
    { name = "title", type = "string" },
    { name = "photos", type = "list(${arch_entity.photo.name})" },
    { name = "tags", type = "map(string)", optional = true },
  ]
}
