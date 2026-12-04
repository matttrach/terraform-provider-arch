variable "target_path" {
  type        = string
  description = "Path to the directory to scaffold the project in. It doesn't need to exist."
}

variable "install" {
  type        = bool
  description = "Whether to install the project's dependencies, which needs network access. The aws_cognito_auth adapter needs @types/node to type check."
  default     = true
}

variable "with_auth" {
  type        = bool
  description = "Whether the Members entry requires a bearer token that MemberAuth verifies."
  default     = true
}
