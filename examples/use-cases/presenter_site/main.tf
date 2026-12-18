provider "arch" {
  target_path = var.target_path
  language    = "typescript"
}

resource "arch_project" "this" {
  module  = "gallery"
  install = var.install
}

# The photo the presenter decodes each record into. Only description is optional, so a record
# without one decodes to "".
resource "arch_entity" "photo" {
  name   = "Photo"
  domain = "photos"
  fields = [
    { name = "title", type = "string" },
    { name = "description", type = "string", optional = true },
    { name = "species", type = "string" },
    { name = "species_slug", type = "string" },
    { name = "keywords", type = "list(string)" },
    { name = "full_key", type = "string" },
    { name = "full_width", type = "int" },
    { name = "full_height", type = "int" },
    { name = "thumb_key", type = "string" },
    { name = "thumb_width", type = "int" },
    { name = "thumb_height", type = "int" },
  ]
  depends_on = [arch_project.this]
}

resource "arch_port" "photo_table" {
  name   = "PhotoTable"
  domain = arch_entity.photo.domain
  methods = [
    {
      name    = "List"
      returns = "list(map(string))"
    },
  ]
  depends_on = [arch_project.this]
}

data "arch_behavior_spec" "list_photos" {
  domain   = arch_port.photo_table.domain
  use_case = "ListPhotos"
  security_policy = {
    authentication = "none"
    tenant_scoped  = false
    audit_log      = false
  }
  contract = {
    inputs = {}
    outputs = {
      photos = { type = "list(map(string))" }
    }
  }
  scenarios = [
    {
      id   = "core_listed"
      when = {}
      then = { expect_success = "true" }
    },
  ]
}

# ListPhotos lists the photo table's records as string maps, the output the presenter takes.
resource "arch_use_case" "list_photos" {
  name            = data.arch_behavior_spec.list_photos.use_case
  domain          = data.arch_behavior_spec.list_photos.domain
  spec_lock_id    = data.arch_behavior_spec.list_photos.spec_lock_id
  security_policy = data.arch_behavior_spec.list_photos.security_policy
  scenarios       = data.arch_behavior_spec.list_photos.scenarios
  contract        = data.arch_behavior_spec.list_photos.contract
  dependencies = {
    photos = { port = arch_port.photo_table.name, method = "List" }
  }
  ports = {
    PhotoTable = arch_port.photo_table.methods
  }
  steps = [
    {
      name = "photos"
      call = "photos"
    },
  ]
  result = {
    photos = "photos"
  }
}

# GalleryPresenter turns ListPhotos' photos into what a static site's pages print: each view is
# a method returning rows a page loops over, or getStaticPaths entries ({ params, props }) when it
# has params. presenters/GalleryPresenter.spec.ts tests every view against records made from the
# entity's fields. With a source (with_source = true), the site reads the output from
# photos.json at build time, and its pages import the galleryPresenter object.
resource "arch_presenter" "site" {
  name     = "GalleryPresenter"
  use_case = arch_use_case.list_photos.name
  output   = "photos"
  entity = {
    name   = arch_entity.photo.name
    domain = arch_entity.photo.domain
    fields = arch_entity.photo.fields
    id     = "photo_id"
  }
  sort_by = "photo.title"
  source = var.with_source ? {
    json_file    = "photos.json"
    site_url_env = "SITE_URL"
    site_url     = "http://localhost:4321"
  } : null
  views = [
    {
      name   = "home"
      kind   = "object"
      fields = { canonical = "site + '/'" }
    },
    {
      name     = "species_pages"
      group_by = "photo.species_slug"
      sort_by  = "photo.species"
      params   = { species = "photo.species_slug" }
      fields = {
        title     = "photo.species"
        canonical = "site + '/birds/' + photo.species_slug + '/'"
      }
      items = {
        href      = "'/birds/' + photo.species_slug + '/' + photo.id + '/'"
        label     = "photo.title"
        image_src = "'/' + photo.thumb_key"
      }
    },
    {
      name   = "photo_pages"
      params = { species = "photo.species_slug", photo = "photo.id" }
      fields = {
        title        = "photo.title"
        canonical    = "site + '/birds/' + photo.species_slug + '/' + photo.id + '/'"
        image_src    = "'/' + photo.full_key"
        image_width  = "photo.full_width"
        image_height = "photo.full_height"
        keywords     = "photo.keywords.join(', ')"
        image_url    = "site + '/' + photo.full_key"
      }
      json_ld = {
        kind = "schema_org_image_object"
        fields = {
          name          = "photo.title"
          caption       = "photo.description != '' ? photo.description : photo.title"
          content_url   = "site + '/' + photo.full_key"
          thumbnail_url = "site + '/' + photo.thumb_key"
          url           = "site + '/birds/' + photo.species_slug + '/' + photo.id + '/'"
          width         = "photo.full_width"
          height        = "photo.full_height"
          keywords      = "photo.keywords.join(', ')"
        }
      }
    },
    {
      name = "sitemap_xml"
      kind = "sitemap_xml"
      sources = [
        { view = "home", loc = "canonical" },
        { view = "species_pages", loc = "canonical" },
        { view = "photo_pages", loc = "canonical", image = "image_url" },
      ]
    },
    {
      name   = "robots_txt"
      kind   = "robots_txt"
      fields = { sitemap = "site + '/sitemap.xml'" }
    },
  ]
}
