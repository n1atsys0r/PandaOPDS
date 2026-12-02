function normalizeTagString(item) {
  const raw = typeof item === "string" ? item : item?.name;
  if (typeof raw !== "string") return "";
  return raw.trim().toLowerCase();
}

export function isWebtoonTag(item) {
  const raw = normalizeTagString(item);
  if (!raw) return false;
  const colonIdx = raw.indexOf(":");
  if (colonIdx <= 0) return false;
  const ns = raw.slice(0, colonIdx).trim();
  const key = raw.slice(colonIdx + 1).trim();
  return (
    ((ns === "other" || ns === "o") && key === "webtoon") ||
    (ns === "其他" && key === "条漫")
  );
}

function collectTagCandidates(archive) {
  if (!archive || typeof archive !== "object") return [];
  const items = [];
  for (const list of [
    archive.subjects,
    archive.metadata?.subject,
  ]) {
    if (Array.isArray(list)) {
      items.push(...list);
    }
  }
  if (Array.isArray(archive.tags)) {
    items.push(...archive.tags);
  } else if (archive.tags && typeof archive.tags === "object") {
    for (const [ns, list] of Object.entries(archive.tags)) {
      if (!Array.isArray(list)) continue;
      for (const entry of list) {
        if (typeof entry === "string") {
          items.push(`${ns}:${entry}`);
        } else if (entry && typeof entry === "object") {
          items.push(entry.name ? entry : { ...entry, name: `${ns}:${entry.key || ""}` });
        }
      }
    }
  }
  return items;
}

export function isWebtoonArchive(archive) {
  if (!archive || typeof archive !== "object") return false;
  const progression = String(
    archive.reading_progression ||
      archive.readingProgression ||
      archive.metadata?.readingProgression ||
      "",
  )
    .trim()
    .toLowerCase();
  if (progression === "ttb") return true;
  return collectTagCandidates(archive).some(isWebtoonTag);
}

export function resolveInitialReaderMode(savedMode, archive) {
  if (isWebtoonArchive(archive)) return "webtoon";
  return savedMode === "webtoon" ? "webtoon" : "paged";
}
