const inflight = new Map();
const fulfilled = new Map();
const CACHE_TTL_MS = 5 * 60 * 1000;
const CACHE_LIMIT = 256;

function galleryKey(gid, token) {
  return `${Number(gid)}:${String(token).toLowerCase()}`;
}

export function loadGalleryMetadata(api, gid, token, now = Date.now) {
  if (!(Number(gid) > 0) || !token) return Promise.resolve(null);
  const key = galleryKey(gid, token);
  const cached = fulfilled.get(key);
  if (cached && cached.expiresAt > now()) {
    fulfilled.delete(key);
    fulfilled.set(key, cached);
    return Promise.resolve(cached.data);
  }
  if (cached) fulfilled.delete(key);
  if (inflight.has(key)) return inflight.get(key);

  const href = `/opds/v2.0/gallery/${encodeURIComponent(Number(gid))}/${encodeURIComponent(token)}/publication`;
  const task = Promise.resolve()
    .then(() => api(href, {
      headers: {
        Accept: "application/opds+json",
        "Cache-Control": "no-cache",
      },
    }))
    .then((response) => {
      const data = response?.data;
      if (!data || !data.metadata || typeof data.metadata !== "object") {
        throw new Error("Gallery metadata response is incomplete");
      }
      fulfilled.set(key, { data, expiresAt: now() + CACHE_TTL_MS });
      while (fulfilled.size > CACHE_LIMIT) {
        fulfilled.delete(fulfilled.keys().next().value);
      }
      return data;
    })
    .finally(() => inflight.delete(key));
  inflight.set(key, task);
  return task;
}

const CATEGORY_NAME_RE = /^(?:category|分类)\s*[:：]\s*(.+)$/i;
const UPLOADER_NAME_RE = /^(?:uploader|上传者)\s*[:：]\s*(.+)$/i;

// Native gallery category. Categories are ordinary subjects: the name carries the
// display form (translated when enabled), while the subject's search link always
// keeps the native `category=<name>` term, which is what we read here first.
export function subjectCategory(subjects) {
  const list = Array.isArray(subjects) ? subjects : [];
  for (const subject of list) {
    const match = String(subject?.name || "").match(CATEGORY_NAME_RE);
    if (!match) continue;
    const href = subject?.links?.[0]?.href;
    if (typeof href === "string") {
      const param = href.match(/[?&]category=([^&]+)/);
      if (param) return safeDecode(param[1]);
    }
    return match[1].trim();
  }
  return "";
}

// Uploader name from the `uploader:<name>`/`上传者:<name>` subject added by the
// server; it is a plain subject, so only the name prefix carries the identity.
export function subjectUploader(subjects) {
  for (const subject of Array.isArray(subjects) ? subjects : []) {
    const match = String(subject?.name || "").match(UPLOADER_NAME_RE);
    if (match) return match[1].trim();
  }
  return "";
}

function safeDecode(value) {
  try {
    return decodeURIComponent(value.replace(/\+/g, " "));
  } catch {
    return value;
  }
}

function mergeSubjects(existing, incoming) {
  const subjects = [...(Array.isArray(existing) ? existing : [])];
  for (const subject of Array.isArray(incoming) ? incoming : []) {
    if (!subject?.name) continue;
    const index = subjects.findIndex((item) => item?.name === subject.name);
    if (index < 0) subjects.push(subject);
    else {
      const style = subject["x:style"] || subjects[index]["x:style"];
      subjects[index] = {
        ...subjects[index],
        ...subject,
        ...(style ? { "x:style": style } : {}),
      };
    }
  }
  return subjects;
}

export const LANGUAGE_DISPLAY_NAMES = {
  // Japanese
  japanese: "日本語",
  ja: "日本語",
  日文: "日本語",
  日语: "日本語",
  日本語: "日本語",
  日本语: "日本語",

  // English
  english: "English",
  en: "English",
  英文: "English",
  英语: "English",

  // Chinese
  chinese: "中文",
  zh: "中文",
  "zh-hans": "中文",
  "zh-hant": "中文",
  "zh-cn": "中文",
  "zh-tw": "中文",
  "zh-hk": "中文",
  中文: "中文",
  汉语: "中文",
  國語: "中文",
  国语: "中文",

  // Korean
  korean: "韩语",
  ko: "韩语",
  韩文: "韩语",
  韩语: "韩语",
  한국어: "韩语",

  // European languages
  spanish: "Español",
  es: "Español",
  "es-419": "Español",
  西班牙语: "Español",

  french: "Français",
  fr: "Français",
  法语: "Français",

  german: "Deutsch",
  de: "Deutsch",
  德语: "Deutsch",

  russian: "Русский",
  ru: "Русский",
  俄语: "Русский",

  italian: "Italiano",
  it: "Italiano",
  意大利语: "Italiano",

  portuguese: "Português",
  pt: "Português",
  葡萄牙语: "Português",
  "pt-br": "Português",
  brazilian: "Português",

  // Other languages
  thai: "ไทย",
  th: "ไทย",
  泰语: "ไทย",

  vietnamese: "Tiếng Việt",
  vi: "Tiếng Việt",
  越南语: "Tiếng Việt",

  indonesian: "Indonesia",
  id: "Indonesia",
  印尼语: "Indonesia",

  polish: "Polski",
  pl: "Polski",
  波兰语: "Polski",

  dutch: "Nederlands",
  nl: "Nederlands",
  荷兰语: "Nederlands",

  swedish: "Svenska",
  sv: "Svenska",
  瑞典语: "Svenska",

  turkish: "Türkçe",
  tr: "Türkçe",
  土耳其语: "Türkçe",

  ukrainian: "Українська",
  uk: "Українська",
  乌克兰语: "Українська",

  arabic: "العربية",
  ar: "العربية",
  czech: "Čeština",
  cs: "Čeština",
  danish: "Dansk",
  da: "Dansk",
  finnish: "Suomi",
  fi: "Suomi",
  greek: "Ελληνικά",
  el: "Ελληνικά",
  hebrew: "עברית",
  he: "עברית",
  hungarian: "Magyar",
  hu: "Magyar",
  norwegian: "Norsk",
  no: "Norsk",
  persian: "فارسی",
  fa: "فارسی",
};

export function formatLanguage(value, pub = null) {
  let raw = Array.isArray(value) ? value[0] : value;
  if ((!raw || typeof raw !== "string" || !raw.trim()) && pub) {
    const tags = Array.isArray(pub.tags) ? pub.tags : [];
    for (const t of tags) {
      if (typeof t === "string") {
        const parts = t.split(":");
        if (parts[0]?.toLowerCase() === "language" && parts[1]) {
          raw = parts[1];
          break;
        }
      } else if (t && typeof t === "object") {
        if (t.namespace?.toLowerCase() === "language" && t.key) {
          raw = t.key;
          break;
        }
        if (typeof t.name === "string") {
          const parts = t.name.split(":");
          if (parts[0]?.toLowerCase() === "language" && parts[1]) {
            raw = parts[1];
            break;
          }
        }
      }
    }
    if (!raw && Array.isArray(pub.subjects)) {
      for (const s of pub.subjects) {
        if (typeof s?.name === "string") {
          const parts = s.name.split(":");
          if (parts[0]?.toLowerCase() === "language" && parts[1]) {
            raw = parts[1];
            break;
          }
        }
      }
    }
  }

  if (!raw || typeof raw !== "string") return "";
  const cleaned = raw.trim().toLowerCase();
  if (
    cleaned === "translated" ||
    cleaned === "rewrite" ||
    cleaned === "raw" ||
    cleaned === "翻译" ||
    cleaned === "改图"
  ) {
    return "";
  }
  if (LANGUAGE_DISPLAY_NAMES[cleaned]) {
    return LANGUAGE_DISPLAY_NAMES[cleaned];
  }
  const prefix = cleaned.split("-")[0];
  if (LANGUAGE_DISPLAY_NAMES[prefix]) {
    return LANGUAGE_DISPLAY_NAMES[prefix];
  }
  return raw.trim();
}

function languageValue(language, fallback = "") {
  return formatLanguage(language) || formatLanguage(fallback) || fallback;
}

export function mergeGalleryMetadata(pub, data) {
  if (!pub || !data?.metadata) return pub;
  const metadata = data.metadata;
  const original = pub.raw || {};
  const originalMetadata = original.metadata || {};
  const subjects = mergeSubjects(pub.subjects, metadata.subject);
  const authors = Array.isArray(metadata.authors)
    ? metadata.authors.map((author) => author?.name).filter(Boolean).join(", ")
    : Array.isArray(metadata.author)
      ? metadata.author.map((author) => author?.name).filter(Boolean).join(", ")
      : typeof metadata.author === "string"
        ? metadata.author
        : pub.authors;
  const ratingValue =
    typeof metadata.rating === "object"
      ? metadata.rating?.value
      : (metadata["x:rating"] ?? metadata.rating);
  const sizeBytes = Number(metadata["x:sizeBytes"] || pub.sizeBytes || 0);
  const upstream = (data.links || []).find(
    (link) => link.rel === "alternate" && link.type === "text/html",
  )?.href;
  const mergedMetadata = mergePublicationMetadata(originalMetadata, metadata);
  // Keep reading identity/page data supplied by the local manifest intact.
  if (pub.pageCount > 0) mergedMetadata.numberOfPages = pub.pageCount;
  if (originalMetadata.identifier) mergedMetadata.identifier = originalMetadata.identifier;

  Object.assign(pub, {
    title: metadata.title || pub.title,
    titleJpn: metadata["x:titleJpn"] || pub.titleJpn || "",
    authors: authors || pub.authors || "",
    category: subjectCategory(subjects) || pub.category || "",
    subjects,
    language: languageValue(metadata.language, pub.language || ""),
    rating: Number(ratingValue || pub.rating || 0),
    uploader: subjectUploader(subjects) || pub.uploader || "",
    publishTime: metadata.published || pub.publishTime || "",
    sizeBytes,
    fileSize: pub.fileSize || "",
    reviews: Array.isArray(metadata["x:reviews"]) && metadata["x:reviews"].length > 0
      ? metadata["x:reviews"]
      : pub.reviews || [],
    upstreamUrl: upstream || pub.upstreamUrl || "",
    belongsTo: metadata.belongsTo || pub.belongsTo,
    favcat: resolveMetadataFavcat(mergedMetadata, pub.favcat),
    raw: { ...original, metadata: mergedMetadata },
    galleryDetailsLoaded: true,
  });
  return pub;
}

// resolveMetadataFavcat turns merged metadata into the folder a caller may show.
// An explicit "not favorited" wins over any folder inherited from a stale feed.
function resolveMetadataFavcat(metadata, fallback) {
  if (metadata["x:favorite"] === false) return null;
  if (metadata["x:favcat"] != null) {
    const cat = Number(metadata["x:favcat"]);
    if (Number.isInteger(cat) && cat >= 0 && cat <= 9) return cat;
  }
  return fallback ?? null;
}

const SUPPLEMENTAL_FIELDS = [
  "title", "titleJpn", "authors", "category", "rating", "sizeBytes",
  "fileSize", "uploader", "publishTime", "language", "subjects", "reviews",
  "upstreamUrl", "raw", "galleryDetailsLoaded",
];

// mergePublicationMetadata layers a newly read document over the previous one.
// Favorite state is the one field that must not inherit a stale value: when the
// new document answers it, an older folder either matches or is gone.
export function mergePublicationMetadata(previous, incoming) {
  const merged = { ...(previous || {}), ...(incoming || {}) };
  if (incoming && "x:favorite" in incoming) {
    // Folder 0 is a real folder, so compare against null rather than falsiness.
    if (incoming["x:favorite"] === false || incoming["x:favcat"] == null) {
      delete merged["x:favcat"];
    }
  }
  return merged;
}

export function captureGalleryMetadata(pub) {
  if (!pub?.galleryDetailsLoaded) return null;
  return Object.fromEntries(SUPPLEMENTAL_FIELDS.map((key) => [key, pub[key]]));
}

export function restoreGalleryMetadata(pub, snapshot) {
  if (!pub || !snapshot) return pub;
  const currentRaw = pub.raw || {};
  Object.assign(pub, snapshot);
  const metadataRaw = pub.raw || {};
  pub.raw = {
    ...metadataRaw,
    ...currentRaw,
    metadata: {
      ...(metadataRaw.metadata || {}),
      ...(currentRaw.metadata || {}),
    },
  };
  // Local reading data always owns the page count, regardless of which request
  // completed first or what page count the supplemental response contained.
  if (Number(pub.pageCount) > 0) {
    const raw = pub.raw || {};
    pub.raw = {
      ...raw,
      metadata: { ...(raw.metadata || {}), numberOfPages: Number(pub.pageCount) },
    };
  }
  return pub;
}

export function ensureGalleryMetadata(api, pub) {
  if (!pub?.gid || !pub?.token || pub.galleryDetailsLoaded) {
    return Promise.resolve(pub || null);
  }
  return loadGalleryMetadata(api, pub.gid, pub.token).then((data) =>
    mergeGalleryMetadata(pub, data),
  );
}
