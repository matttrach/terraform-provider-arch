# Scaffolds the provider's target_path as a new project in the provider's language:
# go.mod for Go; package.json, tsconfig.json and test/ for TypeScript.
resource "arch_project" "this" {
  module = "example.com/birds"
}

# Generate code into the project only once it exists.
resource "arch_entity" "bird" {
  name       = "Bird"
  domain     = "catalog"
  depends_on = [arch_project.this]
}
