output "environment" {
  description = "The environment variables UploaderSrp reads, by key."
  value       = arch_adapter.uploader_srp.environment
}

output "bundle" {
  description = "How to bundle the page for browsers."
  value       = arch_composition_root.upload_page.bundle
}
