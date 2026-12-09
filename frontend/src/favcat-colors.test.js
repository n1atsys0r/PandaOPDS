import { test } from "node:test";
import assert from "node:assert/strict";
import {
  FAVCAT_SOLID_COLORS,
  FAVCAT_PALETTE,
  favoriteStateFromMeta,
  favoriteStateKnown,
  getFavcatSolidColor,
  getFavcatBadgeStyle,
  resolveFavcatId,
} from "./favcat-colors.js";

test("FAVCAT_SOLID_COLORS adapts favcat=0 for dark theme and keeps 10 colors", () => {
  assert.equal(FAVCAT_SOLID_COLORS.length, 10);
  assert.equal(FAVCAT_SOLID_COLORS[0], "#6b7280");
  assert.notEqual(FAVCAT_SOLID_COLORS[0], "#000000");
  assert.equal(FAVCAT_SOLID_COLORS[1], "#fc4e4f");
  assert.equal(FAVCAT_SOLID_COLORS[9], "#fe93ff");
});

test("getFavcatSolidColor returns correct color and falls back safely", () => {
  assert.equal(getFavcatSolidColor(0), "#6b7280");
  assert.equal(getFavcatSolidColor("0"), "#6b7280");
  assert.equal(getFavcatSolidColor(3), "#dde500");
  assert.equal(getFavcatSolidColor("7"), "#5050d7");
  assert.equal(getFavcatSolidColor(null), "#6b7280");
  assert.equal(getFavcatSolidColor(99), "#6b7280");
  assert.equal(getFavcatSolidColor("invalid"), "#6b7280");
});

test("FAVCAT_PALETTE and getFavcatBadgeStyle provide visible contrast for favcat=0", () => {
  assert.equal(FAVCAT_PALETTE.length, 10);
  const style0 = getFavcatBadgeStyle(0);
  assert.equal(style0.text, "#e5e5e5");
  assert.notEqual(style0.text, "#000000");
  assert.ok(style0.bg.includes("158, 158, 158"));
  assert.ok(style0.border.includes("158, 158, 158"));

  const style1 = getFavcatBadgeStyle(1);
  assert.equal(style1.text, "#fc4e4f");
  assert.ok(style1.bg.includes("252, 78, 79"));

  const fallback = getFavcatBadgeStyle(-1);
  assert.deepEqual(fallback, FAVCAT_PALETTE[0]);
});

test("resolveFavcatId resolves favcat=0 properly across multiple sources", () => {
  // 1. Direct number favcat = 0
  assert.equal(resolveFavcatId({ favcat: 0 }), 0);

  // 2. Direct string favcat = "0"
  assert.equal(resolveFavcatId({ favcat: "0" }), 0);

  // 3. Archive item favcat = 0
  assert.equal(resolveFavcatId({ archiveItem: { favcat: 0 } }), 0);

  // 4. BelongsTo collection link with favcat=0
  const pubWithBelongs = {
    belongsTo: {
      collection: {
        links: [{ href: "/opds/v2.0/gallery?favcat=0&query=favorites" }],
      },
    },
  };
  assert.equal(resolveFavcatId(pubWithBelongs), 0);

  // 5. Favorite override takes precedence
  const overrideActive0 = { isFavorited: true, favcat: 0 };
  assert.equal(resolveFavcatId({ favcat: 3 }, overrideActive0), 0);

  const overrideActive2 = { isFavorited: true, favcat: 2 };
  assert.equal(resolveFavcatId({ favcat: 0 }, overrideActive2), 2);

  const overrideRemoved = { isFavorited: false, favcat: null };
  assert.equal(resolveFavcatId({ favcat: 0 }, overrideRemoved), null);

  // 6. Generic favorited flag falls back to folder 0
  assert.equal(resolveFavcatId({ favorited: true }), 0);
  assert.equal(resolveFavcatId({ is_favorited: true }), 0);

  // 7. Null / unfavorited
  assert.equal(resolveFavcatId(null), null);
  assert.equal(resolveFavcatId({}), null);
});

test("favoriteStateFromMeta separates a proven answer from an unknown one", () => {
  assert.equal(favoriteStateFromMeta({ "x:favorite": true }), true);
  assert.equal(favoriteStateFromMeta({ "x:favorite": false }), false);
  assert.equal(favoriteStateFromMeta({}), null);
  assert.equal(favoriteStateFromMeta(undefined), null);
  assert.equal(favoriteStateFromMeta({ "x:favorite": "false" }), null);
});

test("resolveFavcatId prefers the detail document answer over stale favorites", () => {
  // Detail document proved the folder.
  assert.equal(
    resolveFavcatId({
      raw: { metadata: { "x:favorite": true, "x:favcat": 6 } },
    }),
    6,
  );
  // Favorited with an unnamed folder still shows the default folder.
  assert.equal(
    resolveFavcatId({ raw: { metadata: { "x:favorite": true } } }),
    0,
  );
  // An explicit "not favorited" beats a folder left over from a favorites feed.
  assert.equal(
    resolveFavcatId({ favcat: 4, raw: { metadata: { "x:favorite": false } } }),
    null,
  );
  // ...and beats a folder derived from a local archive record.
  assert.equal(
    resolveFavcatId({
      archiveItem: { is_favorited: true, favcat: 2 },
      raw: { metadata: { "x:favorite": false } },
    }),
    null,
  );
  // No explicit answer keeps the pre-existing inference order.
  assert.equal(resolveFavcatId({ archiveItem: { favcat: 2 } }), 2);
  assert.equal(
    resolveFavcatId({
      raw: {
        metadata: {
          belongsTo: {
            collection: {
              links: [{ href: "/opds/v2.0/gallery?favcat=5&query=favorites" }],
            },
          },
        },
      },
    }),
    5,
  );
  // A favorite override still wins over the document.
  assert.equal(
    resolveFavcatId(
      { raw: { metadata: { "x:favorite": true, "x:favcat": 1 } } },
      { isFavorited: true, favcat: 8 },
    ),
    8,
  );
  assert.equal(
    resolveFavcatId(
      { raw: { metadata: { "x:favorite": true, "x:favcat": 1 } } },
      { isFavorited: false, favcat: null },
    ),
    null,
  );
});

test("favoriteStateKnown gates the reopen without losing a proven answer", () => {
  const detail = {
    gid: 11,
    token: "cc",
    detailLoaded: true,
    raw: { metadata: { "x:favorite": true, "x:favcat": 2 } },
  };
  assert.equal(favoriteStateKnown(detail), true);

  // Reopening rebuilds the publication by spreading the previous one; the answer
  // must survive that copy, otherwise the dialog would show "not favorited".
  const reopened = { ...detail, detailLoaded: true };
  assert.equal(favoriteStateKnown(reopened), true);
  assert.equal(resolveFavcatId(reopened), 2);

  // A loaded document that never answered the state must be read again.
  assert.equal(
    favoriteStateKnown({ detailLoaded: true, raw: { metadata: {} } }),
    false,
  );
  assert.equal(favoriteStateKnown({ detailLoaded: true }), false);
  // An explicit "not favorited" is an answer, not a missing value.
  assert.equal(
    favoriteStateKnown({
      detailLoaded: true,
      raw: { metadata: { "x:favorite": false } },
    }),
    true,
  );
});
