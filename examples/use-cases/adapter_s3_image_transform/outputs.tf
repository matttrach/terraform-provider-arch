output "adapter_id" {
  value = arch_adapter.photo_images.id
}

output "environment" {
  description = "The environment variables the adapter reads, by key: the destination bucket's, null without a kind."
  value       = arch_adapter.photo_images.environment
}

output "dependencies" {
  description = "The npm packages the adapter loads at run time, by name: sharp, null without a kind."
  value       = arch_adapter.photo_images.dependencies
}
