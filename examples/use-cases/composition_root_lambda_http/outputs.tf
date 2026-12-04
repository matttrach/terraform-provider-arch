output "composition_root_id" {
  value = arch_composition_root.hello.id
}

output "bundle" {
  description = "How to bundle the handler for Lambda; null when the entry isn't lambda_http."
  value       = arch_composition_root.hello.bundle
}
