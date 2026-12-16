variable "name" {
  type        = string
  description = "Prefix for the name of every AWS resource."
}

variable "iam_path" {
  type        = string
  description = "The path of every IAM role."
}

variable "permissions_boundary" {
  type        = string
  description = "The ARN of the permissions boundary attached to every IAM role. Null for none."
  default     = null
}

variable "api" {
  type = object({
    zip_path   = string
    zip_sha256 = string
    handler    = string
  })
  description = "The API's Lambda bundle, from the application module."
}

variable "uploads" {
  type = object({
    zip_path    = string
    zip_sha256  = string
    handler     = string
    environment = map(string)
  })
  description = "The upload signer's Lambda bundle, and the environment variables its adapters read, by key, from the application module."
}

variable "processor" {
  type = object({
    zip_path    = string
    zip_sha256  = string
    handler     = string
    environment = map(string)
  })
  description = "The photo processor's Lambda bundle, and the environment variables its adapters read, by key, from the application module."
}

variable "site_source" {
  type = object({
    zip_path    = string
    zip_sha256  = string
    environment = map(string)
  })
  description = "The zip of the site's source and its base64 SHA-256, and the variables its Catalog program and upload page read (table, user_pool_id, client_id, signer_url), from the application module."
}

variable "uploader" {
  type = object({
    username = string
    password = string
  })
  description = "An uploader to create in the user pool, with a permanent password. Null for none."
  default     = null
  sensitive   = true
}

variable "domain" {
  type        = string
  description = "The domain to serve the site on, with a certificate for it. Null serves the site on CloudFront's default domain."
  default     = null
}

variable "hosted_zone_name" {
  type        = string
  description = "The Route53 public hosted zone the domain is in. Null when domain is null."
  default     = null
}
