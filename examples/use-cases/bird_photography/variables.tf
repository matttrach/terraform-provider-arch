variable "target_path" {
  type        = string
  description = "Path to the directory to generate the application in. It doesn't need to exist."
}

variable "name" {
  type        = string
  description = "Prefix for the name of every AWS resource, e.g. arch-e2e-<run id>. The e2e permissions boundary only allows names starting with arch-e2e-."
  validation {
    condition     = can(regex("^[a-z0-9-]{1,40}$", var.name))
    error_message = "The name must be 1 to 40 lowercase letters, digits or hyphens, so it fits in S3 bucket and Lambda function names."
  }
}

variable "aws_region" {
  type        = string
  description = "The AWS region to deploy to."
}

variable "tags" {
  type        = map(string)
  description = "Tags for every AWS resource, applied through the providers' default_tags. The e2e sweeper finds leftovers by them."
  default     = {}
}

variable "iam_path" {
  type        = string
  description = "The path of every IAM role the deployment creates."
  default     = "/arch-e2e/"
}

variable "permissions_boundary" {
  type        = string
  description = "The ARN of the permissions boundary attached to every IAM role the deployment creates. Null for none."
  default     = null
}

variable "uploader" {
  type = object({
    username = string
    password = string
  })
  description = "An uploader to create in the user pool, with a permanent password of at least 12 characters with a lowercase and an uppercase letter, a digit and a symbol. Null for none."
  default     = null
  sensitive   = true
}

variable "domain" {
  type        = string
  description = "The domain to serve the site on, e.g. photos.example.com, with a certificate for it. It must be in the hosted_zone_name zone. Null serves the site on CloudFront's default domain."
  default     = null
  validation {
    condition     = var.domain == null || can(regex("^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$", var.domain))
    error_message = "The domain must be lowercase, without a trailing dot."
  }
}

variable "hosted_zone_name" {
  type        = string
  description = "The Route53 public hosted zone the domain is in, e.g. example.com. Set it with domain, or leave both null."
  default     = null
  validation {
    condition     = (var.hosted_zone_name == null) == (var.domain == null)
    error_message = "Set domain and hosted_zone_name together, or neither."
  }
  validation {
    condition     = var.domain == null || var.hosted_zone_name == null || var.domain == var.hosted_zone_name || endswith(coalesce(var.domain, "-"), ".${coalesce(var.hosted_zone_name, "-")}")
    error_message = "The domain must be the hosted zone or a subdomain of it."
  }
}
