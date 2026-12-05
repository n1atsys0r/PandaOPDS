/**
 * Top-level navigation items for the WebUI explore page.
 *
 * The document actually being rendered is the only source of truth: the home
 * screen renders the root catalog, while a drilled-down sub-route renders its
 * own feed. Acquisition feeds carry no `navigation`, so such a sub-route shows
 * no top bar instead of reusing the catalog's pills.
 *
 * @param {{ activeRoute?: any, catalog?: any, routeFeed?: any }} docs
 * @returns {Array<any>} Raw `navigation` entries (possibly empty).
 */
export function pickTopNavigation({
  activeRoute = null,
  catalog = null,
  routeFeed = null,
} = {}) {
  const doc = activeRoute ? routeFeed : catalog;
  return Array.isArray(doc?.navigation) ? doc.navigation : [];
}
