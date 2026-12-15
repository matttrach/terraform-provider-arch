provider "arch" {
  target_path = var.target_path
  language    = "typescript"
}

provider "aws" {
  region = var.aws_region
  default_tags {
    tags = var.tags
  }
}

# CloudFront only accepts ACM certificates from us-east-1. Every AWS provider gets the same
# default_tags, so nothing the deployment creates escapes the e2e sweeper.
provider "aws" {
  alias  = "us_east_1"
  region = "us-east-1"
  default_tags {
    tags = var.tags
  }
}

# The application module generates the application's code with the arch provider, and builds
# the Lambda bundle from it. Nothing in it is written by hand.
module "application" {
  source      = "./modules/application"
  target_path = var.target_path
}

# The infrastructure module deploys the bundle the application module built.
module "infrastructure" {
  source = "./modules/infrastructure"
  providers = {
    aws           = aws
    aws.us_east_1 = aws.us_east_1
  }
  name                 = var.name
  iam_path             = var.iam_path
  permissions_boundary = var.permissions_boundary
  api                  = module.application.api
  uploads              = module.application.uploads
  processor            = module.application.processor
  site_source          = module.application.site_source
  uploader             = var.uploader
  domain               = var.domain
  hosted_zone_name     = var.hosted_zone_name
}
