variable "target_path" {
  type        = string
  description = "Path to the directory to scaffold the project in. It doesn't need to exist."
}

variable "install" {
  type        = bool
  description = "Whether to install the project's dependencies, which needs network access. The cli entry needs @types/node to type check."
  default     = true
}

variable "with_entry" {
  type        = bool
  description = "Whether the Hello composition root has a cli entry that runs Greet."
  default     = true
}
