# Copyright (c) HashiCorp, Inc.

terraform {
  required_providers {
    arch = {
      source  = "registry.terraform.io/matttrach/arch"
      version = "0.1.0"
    }
  }
}

provider "arch" {
  target_path = "./my-target-repo"
}

resource "arch_entity" "user" {
  name   = "User"
  domain = "billing"
}
