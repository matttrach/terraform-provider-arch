variable "target_path" {
  type        = string
  description = "Path to the billing service, which owns the port: a target repository checkout, or a directory inside one."
}

variable "language" {
  type        = string
  description = "Language of both services, 'go' or 'typescript'."
  default     = "go"
}

variable "payments_path" {
  type        = string
  description = "Path to the payments service, which implements and uses the billing service's port: a second repository."
}

variable "billing_module" {
  type        = string
  description = "How the payments service imports the billing service: its Go module path, or its npm package name."
}
