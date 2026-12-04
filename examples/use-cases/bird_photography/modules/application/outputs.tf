output "api" {
  description = "The API's Lambda bundle: the zip to deploy, its base64 SHA-256 and the handler."
  value = {
    zip_path   = data.archive_file.bundle["api"].output_path
    zip_sha256 = data.archive_file.bundle["api"].output_base64sha256
    handler    = arch_composition_root.api.bundle.handler
  }
}

output "uploads" {
  description = "The upload signer's Lambda bundle, and the environment variables its adapter reads, by key (bucket)."
  value = {
    zip_path    = data.archive_file.bundle["uploads"].output_path
    zip_sha256  = data.archive_file.bundle["uploads"].output_base64sha256
    handler     = arch_composition_root.uploads.bundle.handler
    environment = arch_adapter.originals_upload.environment
  }
}
