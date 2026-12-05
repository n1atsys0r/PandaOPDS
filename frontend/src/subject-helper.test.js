import test from "node:test";
import assert from "node:assert/strict";
import { subjectSearchHref } from "./subject-helper.js";

test("subjectSearchHref prefers the search link", () => {
  assert.equal(
    subjectSearchHref({
      name: "female:netorare",
      links: [
        { rel: "alternate", href: "https://example.test/other" },
        { rel: "search", href: "/opds/v2.0/gallery?query=female%3Anetorare" },
      ],
    }),
    "/opds/v2.0/gallery?query=female%3Anetorare",
  );
});

test("subjectSearchHref falls back to the first usable link", () => {
  assert.equal(
    subjectSearchHref({
      name: "category:Manga",
      links: [
        { rel: "related" },
        { rel: "related", href: "" },
        { href: "/opds/v2.0/gallery?category=Manga" },
      ],
    }),
    "/opds/v2.0/gallery?category=Manga",
  );
});

test("subjectSearchHref ignores entries without links", () => {
  assert.equal(subjectSearchHref({ name: "artist:alice" }), "");
  assert.equal(subjectSearchHref({ name: "artist:alice", links: [] }), "");
  assert.equal(subjectSearchHref(null), "");
  assert.equal(subjectSearchHref("artist:alice"), "");
});
