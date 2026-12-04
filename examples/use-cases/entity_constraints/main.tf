provider "arch" {
  target_path = var.target_path
  language    = var.language
}

resource "arch_project" "this" {
  module  = var.language == "typescript" ? "birds" : "example.com/birds"
  install = var.install
}

# The size of a photo, in pixels. A value object has no id, can't change once built, and is
# compared by value; its constructor rejects values that break a constraint.
resource "arch_entity" "dimensions" {
  name   = "Dimensions"
  domain = "catalog"
  kind   = "value_object"
  fields = [
    { name = "width", type = "int", optional = false },
    { name = "height", type = "int", optional = false },
  ]
  constraints = [
    { name = "positive", rule = "width > 0 && height > 0", message = "dimensions must be positive" },
    { name = "max_size", rule = "width <= 10000 && height <= 10000" },
  ]
  depends_on = [arch_project.this]
}

# A photo of a bird, which names its species and is at least 100 pixels wide. Validate reports
# the first constraint that does not hold.
resource "arch_entity" "photo" {
  name   = "Photo"
  domain = "catalog"
  fields = [
    { name = "species", type = "string", optional = false },
    { name = "width", type = "int", optional = false },
    { name = "size", type = arch_entity.dimensions.name, optional = true },
  ]
  constraints = var.with_constraints ? [
    { name = "species_set", rule = "size(species) > 0", message = null },
    { name = "wide_enough", rule = "width >= 100", message = "a photo must be at least 100 pixels wide" },
  ] : []
  depends_on = [arch_project.this]
}
