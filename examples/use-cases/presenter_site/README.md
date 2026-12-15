# Presenter Site Use Case

Scaffolds a TypeScript project with a `Photo` entity, a `ListPhotos` use case that lists a photo table's records as string maps, and a `GalleryPresenter` that turns that output into what a static site's pages print, so the pages hold no logic.

- `presenters/GalleryPresenter.ts` decodes each record into a `Photo` (decimal numbers, `keywords` from a JSON array), sorts them by `sort_by` and has a method per view, named after it in lower camel case. The view expressions are CEL over the entity (`photo`) and the site's URL (`site`), checked at plan time against the entity's field types.
- `home` (an `object` view) returns one row. `species_pages` groups the photos by species: each row is a `getStaticPaths` entry (`{ params, props }`) whose props hold the group's fields, read from its first photo, and its `items`, one per photo. `photo_pages` returns an entry per photo, with `ImageObject` JSON-LD in `props.jsonLd`, ready for a `<script type="application/ld+json">`.
- `sitemap_xml` returns the sitemap's `Response`: the home page, then each species page, then each photo page with its image. `robots_txt` returns robots.txt, allowing every crawler and pointing at the sitemap.
- `presenters/GalleryPresenter.spec.ts` tests every view against records made from the entity's fields, and that the presenter takes `ListPhotosOutput`, so the use case must be in the same target.
- With a source (`with_source = true`), `GalleryPresenter.fromSource()` reads the output from `photos.json`, relative to where the site builds, and the site's URL from `SITE_URL`, defaulting to `http://localhost:4321`. The `galleryPresenter` object holds a function per view that calls it, so a page's frontmatter is one line: `export const getStaticPaths = galleryPresenter.photoPages;`, and an endpoint's is `export const GET = galleryPresenter.sitemapXml;`.

Presenters are TypeScript only: the provider rejects one in a Go project at plan time. `fromSource` reads the file with Node's `fs`, so the project needs its dependencies installed (`install = true`) to type check.

Setting `with_source = false` removes `fromSource` and the `galleryPresenter` object, leaving the class and its views.

Tested by `test/presenter/site` (TypeScript).
