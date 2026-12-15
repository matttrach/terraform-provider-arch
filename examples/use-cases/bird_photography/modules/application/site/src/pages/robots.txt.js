// robots.txt: every crawler may index the whole site, and the sitemap lists its pages.
// SitePresenter writes it.
import { sitePresenter } from "../presenter.mjs";

export const GET = sitePresenter.robotsTxt;
