variable "target_path" {
  type        = string
  description = "Path to the directory to scaffold the project in. It doesn't need to exist."
}

variable "language" {
  type        = string
  description = "Target language, 'go' or 'typescript'."
  default     = "go"
}

variable "install" {
  type        = bool
  description = "Whether to install the TypeScript project's dependencies, which needs network access."
  default     = true
}

variable "with_methods" {
  type        = bool
  description = "Whether PhotoStore has its methods."
  default     = true
}
