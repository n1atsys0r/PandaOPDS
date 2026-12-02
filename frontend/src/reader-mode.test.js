import test from "node:test";
import assert from "node:assert/strict";
import {
  isWebtoonTag,
  isWebtoonArchive,
  resolveInitialReaderMode,
} from "./reader-mode.js";

test("isWebtoonTag matches supported variants case-insensitively", () => {
  assert.equal(isWebtoonTag("other:webtoon"), true);
  assert.equal(isWebtoonTag("O:Webtoon"), true);
  assert.equal(isWebtoonTag("其他:条漫"), true);
  assert.equal(isWebtoonTag(" other : webtoon "), true);
  assert.equal(isWebtoonTag({ name: "其他:条漫" }), true);
  assert.equal(isWebtoonTag("other:full color"), false);
  assert.equal(isWebtoonTag("webtoon"), false);
  assert.equal(isWebtoonTag(null), false);
});

test("isWebtoonArchive detects webtoon from tags, subjects, and readingProgression", () => {
  assert.equal(
    isWebtoonArchive({ subjects: [{ name: "other:webtoon" }] }),
    true,
  );
  assert.equal(
    isWebtoonArchive({ tags: ["o:webtoon"] }),
    true,
  );
  assert.equal(
    isWebtoonArchive({ tags: { other: ["webtoon"] } }),
    true,
  );
  assert.equal(
    isWebtoonArchive({ metadata: { subject: [{ name: "其他:条漫" }] } }),
    true,
  );
  assert.equal(
    isWebtoonArchive({ reading_progression: "ttb" }),
    true,
  );
  assert.equal(
    isWebtoonArchive({ metadata: { readingProgression: "ttb" } }),
    true,
  );
  assert.equal(
    isWebtoonArchive({ subjects: [{ name: "other:mosaic censorship" }] }),
    false,
  );
  assert.equal(isWebtoonArchive(null), false);
});

test("resolveInitialReaderMode temporarily uses webtoon without mutating saved preference", () => {
  assert.equal(
    resolveInitialReaderMode("paged", { subjects: [{ name: "other:webtoon" }] }),
    "webtoon",
  );
  assert.equal(
    resolveInitialReaderMode("paged", { subjects: [{ name: "female:glasses" }] }),
    "paged",
  );
  assert.equal(
    resolveInitialReaderMode("webtoon", { subjects: [{ name: "female:glasses" }] }),
    "webtoon",
  );
});
