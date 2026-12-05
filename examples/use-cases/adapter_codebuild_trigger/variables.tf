variable "target_path" {
  type        = string
  description = "Path to the directory to scaffold the project in. It doesn't need to exist."
}

variable "install" {
  type        = bool
  description = "Whether to install the project's dependencies, which needs network access. The aws_codebuild_trigger adapter needs @types/node to type check."
  default     = true
}

variable "with_kind" {
  type        = bool
  description = "Whether the SiteBuild adapter has the aws_codebuild_trigger kind."
  default     = true
}
