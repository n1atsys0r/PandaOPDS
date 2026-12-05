import test from "node:test";
import assert from "node:assert/strict";
import { pickTopNavigation } from "./explore-navigation.js";

const catalog = {
  navigation: [{ title: "Latest", href: "/opds/v2.0/gallery" }],
};
const navPage = {
  navigation: [{ title: "Pages", href: "/opds/v2.0/page/1" }],
};
const galleryFeed = {
  publications: [],
  links: [{ rel: "self", href: "/opds/v2.0/gallery?query=watched" }],
};

test("home renders the catalog's own navigation", () => {
  assert.deepEqual(
    pickTopNavigation({ catalog, routeFeed: galleryFeed }),
    catalog.navigation,
  );
});

test("a sub-route uses its own feed navigation", () => {
  assert.deepEqual(
    pickTopNavigation({
      activeRoute: { href: "/opds/v2.0/page/1" },
      catalog,
      routeFeed: navPage,
    }),
    navPage.navigation,
  );
});

test("a sub-route without navigation shows no top bar", () => {
  assert.deepEqual(
    pickTopNavigation({
      activeRoute: { href: "/opds/v2.0/gallery" },
      catalog,
      routeFeed: galleryFeed,
    }),
    [],
  );
  assert.deepEqual(
    pickTopNavigation({ activeRoute: { href: "/opds/v2.0/gallery" }, catalog }),
    [],
  );
});

test("a sub-route never borrows a previous document's navigation", () => {
  assert.deepEqual(
    pickTopNavigation({
      activeRoute: { href: "/opds/v2.0/gallery" },
      catalog,
      routeFeed: { navigation: [] },
    }),
    [],
  );
});
