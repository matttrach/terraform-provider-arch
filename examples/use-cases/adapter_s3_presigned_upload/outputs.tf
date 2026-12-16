output "environment" {
  description = "The environment variables the page's adapters read, by key, for both the UploaderSrp and OriginalsSender adapters."
  value       = merge(arch_adapter.uploader_srp.environment, arch_adapter.originals_sender.environment)
}

output "bundle" {
  description = "How to bundle the page for browsers."
  value       = arch_composition_root.upload_page.bundle
}
