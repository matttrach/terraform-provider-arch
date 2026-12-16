output "composition_root_id" {
  value = arch_composition_root.upload_page.id
}

output "bundle" {
  description = "How to bundle the page for browsers."
  value       = arch_composition_root.upload_page.bundle
}

output "environment" {
  description = "The environment variables the PhotoApi adapter reads, by key."
  value       = arch_adapter.photo_api.environment
}
