variable "target_path" {
  type        = string
  description = "Path to the directory to scaffold the project in. It doesn't need to exist."
}

variable "install" {
  type        = bool
  description = "Whether to install the project's dependencies, which needs network access. The specs need @types/node to type check, and bundling needs esbuild."
  default     = true
}

variable "timeout_ms" {
  type        = number
  description = "How long OriginalsSender's send may take, in milliseconds."
  default     = 120000
}
