// The photos the site is built from: photos.json, which the build writes with the generated
// Catalog program before it runs Astro. Each photo is a record of the photo table, whose values
// are strings: photo_id, title, species, species_slug, and the key, width and height of each
// image (thumb_key, medium_key, full_key, ...).
import { readFileSync } from "node:fs";

// The build runs in the site directory, beside photos.json.
export const photos = JSON.parse(
  readFileSync("photos.json", "utf8"),
).photos.sort((a, b) => (a.title ?? "").localeCompare(b.title ?? ""));

// species groups the photos by species_slug, sorted by species name.
export function species() {
  const groups = new Map();
  for (const photo of photos) {
    if (!groups.has(photo.species_slug)) {
      groups.set(photo.species_slug, {
        slug: photo.species_slug,
        name: photo.species,
        photos: [],
      });
    }
    groups.get(photo.species_slug).photos.push(photo);
  }
  return [...groups.values()].sort((a, b) => a.name.localeCompare(b.name));
}

// image returns the attributes of a photo's image variant (thumb, medium or full).
export function image(photo, variant) {
  return {
    src: `/${photo[`${variant}_key`]}`,
    width: photo[`${variant}_width`],
    height: photo[`${variant}_height`],
    alt: photo.title,
  };
}

// keywords returns a photo's keywords, which the record holds as a JSON array.
export function keywords(photo) {
  try {
    const list = JSON.parse(photo.keywords ?? "[]");
    return Array.isArray(list) ? list.map(String) : [];
  } catch {
    return [];
  }
}

// paths returns the path of every page: the home page, then each species page and its photos.
export function paths() {
  return [
    "/",
    ...species().flatMap((s) => [
      `/birds/${s.slug}/`,
      ...s.photos.map((photo) => `/birds/${s.slug}/${photo.photo_id}/`),
    ]),
  ];
}
