variable "target_path" {
  type        = string
  description = "Path to the directory to scaffold the project in. It doesn't need to exist."
}

variable "install" {
  type        = bool
  description = "Whether to install the project's dependencies, which needs network access. The aws_s3_image_transform adapter needs @types/node to type check."
  default     = true
}

variable "with_kind" {
  type        = bool
  description = "Whether the PhotoImages adapter has the aws_s3_image_transform kind."
  default     = true
}
