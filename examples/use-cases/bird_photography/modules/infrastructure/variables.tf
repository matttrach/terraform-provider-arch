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
