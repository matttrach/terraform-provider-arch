output "function_url" {
  description = "The public URL of the API's Lambda function. GET <url>/health answers {\"status\":\"ok\"}."
  value       = module.infrastructure.function_url
}

output "uploads_url" {
  description = "The public URL of the upload signer's Lambda function. POST {\"file_name\", \"content_type\"} with an uploader's ID token as a bearer token answers the url and fields of a presigned POST form."
  value       = module.infrastructure.uploads_url
}

output "originals_bucket" {
  description = "The name of the bucket originals are uploaded to."
  value       = module.infrastructure.originals_bucket
}

output "images_bucket" {
  description = "The name of the bucket with each photo's WebP images, at images/<species_slug>/<photo_id>-<thumb|medium|full>.webp, with no metadata. Uploading a JPEG under uploads/ in the originals bucket publishes them."
  value       = module.infrastructure.images_bucket
}

output "photos_table" {
  description = "The name of the DynamoDB table with a record of each photo, keyed by photo_id. Uploading a JPEG under uploads/ in the originals bucket records it."
  value       = module.infrastructure.photos_table
}

output "user_pool_id" {
  description = "The ID of the uploaders' Cognito user pool."
  value       = module.infrastructure.user_pool_id
}

output "user_pool_client_id" {
  description = "The ID of the client uploaders sign in with. POSTs to uploads_url need its ID token as a bearer token."
  value       = module.infrastructure.user_pool_client_id
}

output "build_project" {
  description = "The name of the site's CodeBuild project. Uploading a JPEG under uploads/ in the originals bucket starts a build of it, unless one is in progress."
  value       = module.infrastructure.build_project
}

output "site_url" {
  description = "The site's URL. Each site build publishes a page per species at /birds/<species_slug>/ and per photo at /birds/<species_slug>/<photo_id>/."
  value       = module.infrastructure.site_url
}

output "upload_page_url" {
  description = "The site's upload page, where an uploader signs in and drops JPEG photos. The site is built once at apply, so the page is up once that build finishes."
  value       = module.infrastructure.upload_page_url
}
