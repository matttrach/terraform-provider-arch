provider "arch" {
  target_path = var.target_path
  language    = "typescript"
}

resource "arch_project" "this" {
  module  = "catalog"
  install = var.install
}

# Resizes photos in S3 into WebP variants. The aws_s3_image_transform kind implements Transform,
# so the port declares it with the kind's signature.
resource "arch_port" "image_resizer" {
  name   = "ImageResizer"
  domain = "catalog"
  methods = [
    {
      name = "Transform"
      params = [
        { name = "bucket", type = "string" },
        { name = "key", type = "string" },
        { name = "photo", type = "map(string)" },
      ]
      returns = "map(string)"
    },
  ]
  depends_on = [arch_project.this]
}

# With a kind, the adapter gets each photo with a signed S3 request, puts a WebP of it for each
# variant in the bucket named by PHOTO_IMAGES_BUCKET, and adapters/PhotoImages.spec.ts tests it
# offline. Without one (with_kind = false), it only extends UnimplementedImageResizer and its
# spec is removed.
resource "arch_adapter" "photo_images" {
  name   = "PhotoImages"
  domain = arch_port.image_resizer.domain
  port   = arch_port.image_resizer.name
  type   = "s3"
  kind   = var.with_kind ? "aws_s3_image_transform" : null
  config = var.with_kind ? {
    variants   = "thumb:400,medium:1200"
    quality    = "75"
    key_prefix = "images/"
  } : null
}
