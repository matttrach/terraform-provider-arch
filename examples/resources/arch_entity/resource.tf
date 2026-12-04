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

# A value object with constraints: it has no id, is immutable, compares by value, and its
# constructor rejects dimensions that are not positive.
resource "arch_entity" "dimensions" {
  name   = "Dimensions"
  domain = "catalog"
  kind   = "value_object"
  fields = [
    { name = "width", type = "int" },
    { name = "height", type = "int" },
  ]
  constraints = [
    { name = "positive", rule = "width > 0 && height > 0", message = "dimensions must be positive" },
  ]
}

# An entity with constraints gets Validate (validate in TypeScript), which reports the first
# constraint that does not hold as a SightingValidationError.
resource "arch_entity" "sighting" {
  name   = "Sighting"
  domain = "catalog"
  fields = [
    { name = "species", type = "string" },
    { name = "count", type = "int" },
  ]
  constraints = [
    { name = "species_set", rule = "size(species) > 0" },
    { name = "count_positive", rule = "count > 0" },
  ]
}
