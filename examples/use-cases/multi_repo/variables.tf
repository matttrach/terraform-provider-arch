variable "target_path" {
  type        = string
  description = "Path to the billing service: a target repository checkout, or a directory inside one."
}

variable "language" {
  type        = string
  description = "Language of the billing service, 'go' or 'typescript'."
  default     = "go"
}

variable "orders_path" {
  type        = string
  description = "Path to the orders service: a second repository, or a sibling directory in the same repository."
}

variable "orders_language" {
  type        = string
  description = "Language of the orders service, 'go' or 'typescript'."
  default     = "typescript"
}
