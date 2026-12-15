// The sitemap, /sitemap.xml: every page, and the full image on each photo's page, so search
// engines find the photos. SitePresenter writes it.
import { sitePresenter } from "../presenter.mjs";

export const GET = sitePresenter.sitemapXml;
