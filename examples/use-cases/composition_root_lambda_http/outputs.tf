output "composition_root_id" {
  value = arch_composition_root.hello.id
}

output "bundle" {
  description = "How to bundle the handler for Lambda; without a handler for a cli entry."
  value       = arch_composition_root.hello.bundle
}
