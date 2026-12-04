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
