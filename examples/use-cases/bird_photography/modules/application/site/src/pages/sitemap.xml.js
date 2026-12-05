// The sitemap, /sitemap.xml: every page, and the full image on each photo's page, so search
// engines find the photos.
import { image, paths, photos } from "../photos.mjs";

// escape escapes the characters XML reserves.
function escape(text) {
  return text.replace(/[<>&'"]/g, (c) => `&#${c.charCodeAt(0)};`);
}

export function GET({ site }) {
  const images = new Map(
    photos.map((photo) => [
      `/birds/${photo.species_slug}/${photo.photo_id}/`,
      image(photo, "full").src,
    ]),
  );
  const urls = paths().map((path) => {
    const loc = `<loc>${escape(new URL(path, site).href)}</loc>`;
    const src = images.get(path);
    const img = src
      ? `<image:image><image:loc>${escape(new URL(src, site).href)}</image:loc></image:image>`
      : "";
    return `  <url>${loc}${img}</url>`;
  });
  const xml = [
    `<?xml version="1.0" encoding="UTF-8"?>`,
    `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:image="http://www.google.com/schemas/sitemap-image/1.1">`,
    ...urls,
    `</urlset>`,
    "",
  ].join("\n");
  return new Response(xml, { headers: { "Content-Type": "application/xml" } });
}
