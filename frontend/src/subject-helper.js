/**
 * Search URL declared by an OPDS 2.0 subject entry.
 *
 * Subject entries carry `links[]` pointing at the gallery search for that
 * subject; `rel="search"` is preferred, any link with an href is a fallback.
 *
 * @param {any} subject Subject object from `metadata.subject`.
 * @returns {string} The link href, or "" when the entry has no usable link.
 */
export function subjectSearchHref(subject) {
  if (!subject || typeof subject !== "object") return "";
  const links = Array.isArray(subject.links) ? subject.links : [];
  const usable = links.filter(
    (link) => link && typeof link.href === "string" && link.href.trim(),
  );
  const search = usable.find((link) => link.rel === "search");
  return (search || usable[0])?.href || "";
}
