provider "arch" {
  target_path = var.target_path
  language    = var.language
}

# Scaffolds the target, which may not exist yet, as a new project.
resource "arch_project" "this" {
  module  = var.language == "typescript" ? "birds" : "example.com/birds"
  install = var.install
}

# Code generated into the project depends on it, so the project exists first and is removed last.
resource "arch_entity" "bird" {
  name       = "Bird"
  domain     = "catalog"
  depends_on = [arch_project.this]
}
