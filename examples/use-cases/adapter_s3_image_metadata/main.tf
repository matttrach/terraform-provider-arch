provider "arch" {
  target_path = var.target_path
  language    = "typescript"
}

resource "arch_project" "this" {
  module  = "catalog"
  install = var.install
}

# Describes photos in S3 from their metadata. The aws_s3_image_metadata kind implements Describe,
# so the port declares it with the kind's signature.
resource "arch_port" "image_metadata" {
  name   = "ImageMetadata"
  domain = "catalog"
  methods = [
    {
      name    = "Describe"
      params  = [{ name = "bucket", type = "string" }, { name = "key", type = "string" }]
      returns = "map(string)"
    },
  ]
  depends_on = [arch_project.this]
}

# With a kind, the adapter gets each photo with a signed S3 request and reads its IPTC, XMP and
# EXIF metadata, and adapters/PhotoMetadata.spec.ts tests it offline. Without one
# (with_kind = false), it only extends UnimplementedImageMetadata and its spec is removed.
resource "arch_adapter" "photo_metadata" {
  name   = "PhotoMetadata"
  domain = arch_port.image_metadata.domain
  port   = arch_port.image_metadata.name
  type   = "s3"
  kind   = var.with_kind ? "aws_s3_image_metadata" : null
  config = var.with_kind ? {
    fallback_slug = "bird"
  } : null
}
