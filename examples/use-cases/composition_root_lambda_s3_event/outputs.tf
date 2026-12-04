output "composition_root_id" {
  value = arch_composition_root.processor.id
}

output "bundle" {
  description = "How to bundle the handler for Lambda."
  value       = arch_composition_root.processor.bundle
}

output "environment" {
  description = "The environment variables the PhotoTable adapter reads, by key."
  value       = arch_adapter.photo_table.environment
}
