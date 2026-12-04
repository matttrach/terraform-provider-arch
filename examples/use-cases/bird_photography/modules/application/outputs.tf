output "api" {
  description = "The API's Lambda bundle: the zip to deploy, its base64 SHA-256 and the handler."
  value = {
    zip_path   = data.archive_file.api.output_path
    zip_sha256 = data.archive_file.api.output_base64sha256
    handler    = arch_composition_root.api.bundle.handler
  }
}
