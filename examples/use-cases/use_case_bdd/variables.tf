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

variable "wrong_views" {
  type        = bool
  description = "Whether core_found expects a views count Execute doesn't return, which fails the apply."
  default     = false
}
