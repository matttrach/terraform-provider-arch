output "adapter_id" {
  value = arch_adapter.photo_metadata.id
}

output "environment" {
  description = "The environment variables the adapter reads, by key: empty for this kind, null without one."
  value       = arch_adapter.photo_metadata.environment
}
