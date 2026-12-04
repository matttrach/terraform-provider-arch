variable "target_path" {
  type        = string
  description = "Path to the directory to scaffold the project in. It doesn't need to exist."
}

variable "install" {
  type        = bool
  description = "Whether to install the project's dependencies, which needs network access. The handler needs @types/node to type check, and bundling it needs esbuild."
  default     = true
}

variable "entry_kind" {
  type        = string
  description = "The kind of the Hello composition root's entry: lambda_http or cli."
  default     = "lambda_http"
}
