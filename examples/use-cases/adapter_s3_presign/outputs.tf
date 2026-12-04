output "adapter_id" {
  value = arch_adapter.originals_upload.id
}

output "environment" {
  description = "The environment variables the adapter reads, by key; null without a kind."
  value       = arch_adapter.originals_upload.environment
}
