provider "arch" {
  target_path = var.target_path
  language    = var.language
}

resource "arch_entity" "user" {
  name   = "User"
  domain = "billing"
}

resource "arch_entity" "extra" {
  for_each = var.extra_entities
  name     = each.value
  domain   = "billing"
}
