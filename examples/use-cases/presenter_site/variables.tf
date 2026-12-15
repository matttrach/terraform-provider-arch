variable "target_path" {
  type        = string
  description = "Path to the directory to scaffold the project in. It doesn't need to exist."
}

variable "install" {
  type        = bool
  description = "Whether to install the project's dependencies, which needs network access. The presenter's fromSource reads its JSON file with Node's fs, so it needs @types/node to type check."
  default     = true
}

variable "with_source" {
  type        = bool
  description = "Whether the presenter has a source, so it gets fromSource and the sitePresenter object a site's pages import."
  default     = true
}
