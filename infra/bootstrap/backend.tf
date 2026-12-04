# Copyright matttrach 2026

terraform {
  backend "s3" {
    bucket = "arch-provider-870"
    key    = "bootstrap.tfstate"
    region = "us-east-1"
  }
}
