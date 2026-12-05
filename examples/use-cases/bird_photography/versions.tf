terraform {
  required_version = ">= 1.16.0"
  required_providers {
    arch = {
      source  = "matttrach/arch"
      version = ">= 0.0.1"
    }
    aws = {
      source = "hashicorp/aws"
      # 6.28.0 added invoked_via_function_url, which a public function URL needs.
      version = ">= 6.28.0"
    }
    archive = {
      source  = "hashicorp/archive"
      version = ">= 2.7.0"
    }
    file = {
      source  = "rancher/file"
      version = ">= 2.4.16"
    }
  }
}
