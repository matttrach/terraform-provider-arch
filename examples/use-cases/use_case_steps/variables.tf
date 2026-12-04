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

variable "with_steps" {
  type        = bool
  description = "Whether GetPhoto has steps and a result, so it generates Execute."
  default     = true
}
