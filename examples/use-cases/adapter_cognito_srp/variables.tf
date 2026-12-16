variable "target_path" {
  type        = string
  description = "Path to the directory to scaffold the project in. It doesn't need to exist."
}

variable "install" {
  type        = bool
  description = "Whether to install the project's dependencies, which needs network access. The specs need @types/node to type check, and bundling needs esbuild."
  default     = true
}

variable "token_use" {
  type        = string
  description = "The token UploaderSrp resolves to: id or access."
  default     = "id"
}
