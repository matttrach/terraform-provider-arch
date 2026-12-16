output "api" {
  description = "The API's Lambda bundle: the zip to deploy, its base64 SHA-256 and the handler."
  value = {
    zip_path   = data.archive_file.bundle["api"].output_path
    zip_sha256 = data.archive_file.bundle["api"].output_base64sha256
    handler    = arch_composition_root.api.bundle.handler
  }
}

output "uploads" {
  description = "The upload signer's Lambda bundle, and the environment variables its adapters read, by key (bucket, user_pool_id, client_id)."
  value = {
    zip_path   = data.archive_file.bundle["uploads"].output_path
    zip_sha256 = data.archive_file.bundle["uploads"].output_base64sha256
    handler    = arch_composition_root.uploads.bundle.handler
    environment = merge(
      arch_adapter.originals_upload.environment,
      arch_adapter.uploader_auth.environment,
    )
  }
}

output "processor" {
  description = "The photo processor's Lambda bundle, and the environment variables its adapters read, by key (table, bucket, project)."
  value = {
    zip_path   = data.archive_file.bundle["processor"].output_path
    zip_sha256 = data.archive_file.bundle["processor"].output_base64sha256
    handler    = arch_composition_root.processor.bundle.handler
    environment = merge(
      arch_adapter.photo_records.environment,
      arch_adapter.photo_metadata.environment,
      arch_adapter.photo_images.environment,
      arch_adapter.site_build.environment,
    )
  }
}

output "site_source" {
  description = "The zip of the site's source, for its CodeBuild project to build, its base64 SHA-256, and the variables its build reads, by key: the Catalog program's (table) and the upload page's (user_pool_id, client_id, signer_url)."
  value = {
    zip_path   = data.archive_file.site_source.output_path
    zip_sha256 = data.archive_file.site_source.output_base64sha256
    environment = merge(
      arch_adapter.photo_records.environment,
      arch_adapter.uploader_srp.environment,
      arch_adapter.originals_sender.environment,
    )
  }
}
