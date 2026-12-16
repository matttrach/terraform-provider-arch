# Writes presenters/SitePresenter.ts and its spec, presenters/SitePresenter.spec.ts, for a
# TypeScript project. ListPhotos returns its records as photos, a list(map(string)); each is
# decoded into a Photo, and a record missing a required value fails the site's build. Photo has
# the string fields species, species_slug, title and full_key, and keywords, a list(string).
resource "arch_presenter" "site" {
  name     = "SitePresenter"
  use_case = arch_use_case.list_photos.name
  output   = "photos"
  entity = {
    name   = arch_entity.photo.name
    domain = arch_entity.photo.domain
    fields = arch_entity.photo.fields
    id     = "photo_id"
  }
  sort_by = "photo.title"
  # The site reads photos.json at build time; SITE_URL overrides site_url.
  source = {
    json_file    = "photos.json"
    site_url_env = "SITE_URL"
    site_url     = "http://localhost:4321"
  }
  views = [
    # One page per species: export const getStaticPaths = sitePresenter.speciesPages;
    {
      name     = "species_pages"
      group_by = "photo.species_slug"
      params   = { species = "photo.species_slug" }
      fields = {
        title     = "photo.species"
        canonical = "site + '/birds/' + photo.species_slug + '/'"
      }
      items = {
        href  = "'/birds/' + photo.species_slug + '/' + photo.id + '/'"
        label = "photo.title"
      }
    },
    # One page per photo, with schema.org ImageObject JSON-LD.
    {
      name   = "photo_pages"
      params = { species = "photo.species_slug", photo = "photo.id" }
      fields = {
        title     = "photo.title"
        canonical = "site + '/birds/' + photo.species_slug + '/' + photo.id + '/'"
        image_src = "'/' + photo.full_key"
      }
      json_ld = {
        kind = "schema_org_image_object"
        fields = {
          name        = "photo.title"
          content_url = "site + '/' + photo.full_key"
          keywords    = "photo.keywords.join(', ')"
        }
      }
    },
    # export const GET = sitePresenter.sitemapXml; in src/pages/sitemap.xml.js lists every
    # page's canonical URL.
    {
      name = "sitemap_xml"
      kind = "sitemap_xml"
      sources = [
        { view = "species_pages", loc = "canonical" },
        { view = "photo_pages", loc = "canonical" },
      ]
    },
    {
      name   = "robots_txt"
      kind   = "robots_txt"
      fields = { sitemap = "site + '/sitemap.xml'" }
    },
  ]
}
