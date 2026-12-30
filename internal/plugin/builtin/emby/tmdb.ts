// Optional TMDB v3 metadata enrichment for Emby items missing backdrop, overview, cast, or rating.

import {
  DEFAULT_TMDB_API,
  EmbyItem,
  EmbyPrefs,
  getPrefs,
  normalizeBaseUrl,
  parseJSON,
  SEC_TMDB_KEY,
} from "./api.ts";

declare const host: {
  secretGet(key: string): string | undefined;
  cacheGet(key: string): string;
  cacheSet(key: string, val: string): void;
};

export interface TmdbEnrichment {
  backdropUrl?: string;
  overview?: string;
  communityRating?: number;
  directors?: string[];
  actors?: string[];
  localizedTitle?: string;
  originalTitle?: string;
  englishTitle?: string;
  titleLogoUrl?: string;
  platforms?: Array<{ name: string; logoUrl?: string }>;
  tmdbId?: string;
}

interface TmdbPayload {
  title?: string;
  name?: string;
  original_title?: string;
  original_name?: string;
  original_language?: string;
  backdrop_path?: string;
  overview?: string;
  vote_average?: number;
  created_by?: Array<{ name?: string }>;
  translations?: {
    translations?: Array<{
      iso_639_1?: string;
      iso_3166_1?: string;
      data?: { title?: string; name?: string };
    }>;
  };
  alternative_titles?: {
    titles?: Array<{ iso_3166_1?: string; title?: string }>;
  };
  images?: {
    logos?: Array<{ file_path?: string; iso_639_1?: string; vote_average?: number }>;
  };
  networks?: Array<{ name?: string; logo_path?: string }>;
  "watch/providers"?: {
    results?: Record<string, {
      flatrate?: Array<{ provider_name?: string; logo_path?: string }>;
      rent?: Array<{ provider_name?: string; logo_path?: string }>;
      buy?: Array<{ provider_name?: string; logo_path?: string }>;
    }>;
  };
  credits?: {
    cast?: Array<{ name?: string }>;
    crew?: Array<{ name?: string; job?: string }>;
  };
}

function resolveTmdbBase(prefs: EmbyPrefs): string {
  const raw = (prefs.tmdbApiBase || DEFAULT_TMDB_API).trim();
  // Do not silently redirect an invalid custom endpoint to the public API.
  // Settings have already approved its origin; this only validates the path.
  if (raw.length > 2048 || !/^https?:\/\//i.test(raw) || /[\s\\?#%]/.test(raw)) {
    throw new Error("tmdb_invalid_base");
  }
  try {
    const url = new URL(raw);
    if (url.username || url.password || !url.hostname || url.search || url.hash ||
        !/^(?:\/[A-Za-z0-9_-]+)*\/*$/.test(url.pathname) || /(?:^|\/)\.{1,2}(?:\/|$)/.test(raw)) {
      throw new Error("tmdb_invalid_base");
    }
    // Accept either an origin/prefix or an already-v3 base, never append /3/3.
    const base = normalizeBaseUrl(raw).baseUrl.replace(/\/3$/, "");
    return `${base}/3`;
  } catch {
    throw new Error("tmdb_invalid_base");
  }
}

const MAX_TMDB_METADATA_BYTES = 2 * 1024 * 1024;
const TMDB_TIMEOUT_MS = 15000;

function tmdbCredential(): { token: string; bearer: boolean } {
  const raw = (host.secretGet(SEC_TMDB_KEY) || "").trim();
  const explicitBearer = /^Bearer(?:\s|$)/i.test(raw);
  const token = explicitBearer ? raw.replace(/^Bearer\s*/i, "").trim() : raw;
  if (!token) throw new Error("tmdb_not_configured");
  if (/\s/.test(token)) throw new Error("tmdb_request_failed");
  return { token, bearer: explicitBearer || (token.startsWith("eyJ") && token.includes(".")) };
}

function tmdbSafeFailure(err: unknown, timedOut: boolean): Error {
  if (timedOut) return new Error("tmdb_timeout");
  if (err instanceof Error) {
    if (/^tmdb_(?:http_[1-5][0-9]{2}|not_configured|invalid_base|invalid_path|invalid_params|invalid_json|response_too_large|request_failed)$/.test(err.message)) {
      return new Error(err.message);
    }
    if (err.name === "TimeoutError") return new Error("tmdb_timeout");
    if (err.name === "AbortError") return new Error("tmdb_canceled");
    // Inspect only for a known runtime category, never return the message/cause.
    const cause = (err as Error & { cause?: unknown }).cause;
    const reason = `${err.message} ${cause instanceof Error ? cause.message : typeof cause === "string" ? cause : ""}`;
    if (reason.includes('redirect mode is "error"')) return new Error("tmdb_redirect_blocked");
    if (/not allowed|origin.*(?:denied|blocked)/i.test(reason)) return new Error("tmdb_origin_blocked");
  }
  return new Error("tmdb_request_failed");
}

// Delegated v3 metadata requests reuse the existing secret and approved origin.
// Neither callers nor returned data can select another origin or see the key.
export async function requestTMDB(path: string, params: Record<string, unknown> = {}): Promise<Record<string, unknown> | unknown[]> {
  return requestTMDBWithPrefs(path, params, getPrefs());
}

async function requestTMDBWithPrefs(path: string, params: Record<string, unknown>, prefs: EmbyPrefs): Promise<Record<string, unknown> | unknown[]> {
  if (typeof path !== "string" || path.length > 2048 || path !== path.trim() ||
      !/^\/[A-Za-z0-9_-]+(?:\/[A-Za-z0-9_-]+)*$/.test(path)) {
    throw new Error("tmdb_invalid_path");
  }
  if (!params || typeof params !== "object" || Array.isArray(params) || Object.keys(params).length > 64) {
    throw new Error("tmdb_invalid_params");
  }
  const query = new URLSearchParams();
  query.set("language", "zh-CN");
  for (const [name, value] of Object.entries(params)) {
    const rangeFilter = /^\/discover\/(?:movie|tv)$/.test(path) && /^(?:air_date|first_air_date|primary_release_date|vote_count)\.(?:gte|lte)$/.test(name);
    if ((!rangeFilter && !/^[a-z][a-z0-9_]*$/.test(name)) || name.length > 64 || name !== name.trim() ||
        /^(api_key|access_token|authorization|auth|token|session_id|request_token)$/.test(name)) {
      throw new Error("tmdb_invalid_params");
    }
    if (value === null || value === undefined) continue;
    if (!["string", "number", "boolean"].includes(typeof value) ||
        (typeof value === "number" && !Number.isFinite(value)) || String(value).length > 4096) {
      throw new Error("tmdb_invalid_params");
    }
    query.set(name, String(value));
  }
  const { token: apiKey, bearer } = tmdbCredential();
  const base = resolveTmdbBase(prefs);
  const headers: Record<string, string> = { Accept: "application/json" };
  if (bearer) {
    headers.Authorization = `Bearer ${apiKey}`;
  } else {
    query.set("api_key", apiKey);
  }
  const signal = AbortSignal.timeout(TMDB_TIMEOUT_MS);
  try {
    // The runtime's existing fetch applies configured-origin checks. Do not
    // grant origins here, follow redirects, or accept a URL from the caller.
    const response = await fetch(`${base}${path}?${query.toString()}`, {
      method: "GET", headers, redirect: "error", credentials: "omit", signal,
    });
    if (!response.ok) throw new Error(`tmdb_http_${response.status}`);
    if (!response.body) throw new Error("tmdb_invalid_json");
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    const chunks: string[] = [];
    let total = 0;
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        total += value.byteLength;
        if (total > MAX_TMDB_METADATA_BYTES) {
          await reader.cancel();
          throw new Error("tmdb_response_too_large");
        }
        chunks.push(decoder.decode(value, { stream: true }));
      }
      chunks.push(decoder.decode());
    } finally {
      reader.releaseLock();
    }
    let data: unknown;
    try {
      data = JSON.parse(chunks.join(""));
    } catch {
      throw new Error("tmdb_invalid_json");
    }
    if (!data || typeof data !== "object") throw new Error("tmdb_invalid_json");
    // An upstream error/proxy can echo the request even with status 200. Reject
    // such responses while the credential is still confined to the script.
    const serialized = JSON.stringify(data);
    if (serialized.includes(apiKey) || serialized.includes(encodeURIComponent(apiKey)) ||
        serialized.includes(JSON.stringify(apiKey).slice(1, -1))) {
      throw new Error("tmdb_request_failed");
    }
    return data as Record<string, unknown> | unknown[];
  } catch (err) {
    throw tmdbSafeFailure(err, signal.aborted);
  }
}

export function needsTmdbEnrichment(item: EmbyItem): boolean {
  const hasBackdrop =
    (Array.isArray(item.BackdropImageTags) && item.BackdropImageTags.length > 0) ||
    (Array.isArray(item.ParentBackdropImageTags) && item.ParentBackdropImageTags.length > 0);
  const hasOverview = Boolean((item.Overview || "").trim());
  const hasPeople = Array.isArray(item.People) && item.People.length > 0;
  const hasRating = typeof item.CommunityRating === "number" && item.CommunityRating > 0;
  return !hasBackdrop || !hasOverview || !hasPeople || !hasRating;
}

async function fetchTmdbHtmlPlatforms(
  mediaType: "tv" | "movie",
  tmdbId: string,
): Promise<Array<{ name: string; filePath: string }>> {
  const cacheKey = `tmdb:html:platforms:${mediaType}:${tmdbId}`;
  const cached = parseJSON<Array<{ name: string; filePath: string }>>(host.cacheGet(cacheKey));
  if (Array.isArray(cached)) return cached;
  try {
    const url = `https://www.themoviedb.org/${mediaType}/${encodeURIComponent(tmdbId)}?language=zh-CN`;
    const resp = await fetch(url, {
      method: "GET",
      headers: {
        Accept: "text/html,application/xhtml+xml",
        "Accept-Language": "zh-CN,zh;q=0.9,en;q=0.8",
      },
    });
    if (!resp.ok) return [];
    const html = await resp.text();
    const out: Array<{ name: string; filePath: string }> = [];
    const seen = new Set<string>();
    const re = /<img[^>]+src="https?:\/\/media\.themoviedb\.org\/t\/p\/h30\/([^"]+)"[^>]*alt="查看更多\s+([^"]+?)\s+的节目[^"]*"/g;
    let m: RegExpExecArray | null;
    while ((m = re.exec(html))) {
      const filePath = `/${m[1]}`;
      const name = m[2].trim();
      if (!name || seen.has(name.toLowerCase())) continue;
      seen.add(name.toLowerCase());
      out.push({ name, filePath });
    }
    host.cacheSet(cacheKey, JSON.stringify(out));
    return out;
  } catch {
    return [];
  }
}

function tmdbNumericID(raw: unknown): string {
  if ((typeof raw !== "string" && typeof raw !== "number") || !/^[0-9]+$/.test(String(raw))) return "";
  const id = Number(raw);
  return Number.isSafeInteger(id) && id > 0 && id <= 4294967295 ? String(id) : "";
}

function tmdbMatchTitle(raw: unknown): string {
  return typeof raw === "string" ? raw.normalize("NFKC").toLowerCase().replace(/[\s:：·・\-—–]+/g, "") : "";
}

function matchedTmdbSearchID(item: EmbyItem, results: unknown, mediaType: "tv" | "movie", year: number): string {
  if (!Array.isArray(results)) return "";
  const titles = new Set([tmdbMatchTitle(item.Name), tmdbMatchTitle(item.OriginalTitle)].filter(Boolean));
  const matches = new Set<string>();
  for (const value of results) {
    if (!value || typeof value !== "object") continue;
    const result = value as Record<string, unknown>;
    const id = tmdbNumericID(result.id);
    if (!id || (result.media_type && result.media_type !== mediaType)) continue;
    const date = mediaType === "tv" ? result.first_air_date : result.release_date;
    if (typeof date !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(date) || Number(date.slice(0, 4)) !== year) continue;
    const names = mediaType === "tv" ? [result.name, result.original_name] : [result.title, result.original_title];
    if (!names.some((name) => titles.has(tmdbMatchTitle(name)))) continue;
    matches.add(id);
  }
  // A title/year collision is not evidence of identity; never choose the first.
  return matches.size === 1 ? [...matches][0] : "";
}

export async function enrichItemWithTmdb(item: EmbyItem, prefs: EmbyPrefs): Promise<TmdbEnrichment | null> {
  // Their ProviderIds.Tmdb/name identify an episode or season, not a TV series.
  // Callers must first resolve and validate the actual parent Series object.
  if (item.Type === "Episode" || item.Type === "Season") return null;
  const isTv = item.Type === "Series";
  const mediaType = isTv ? "tv" : "movie";
  const providerID = (item.ProviderIds?.Tmdb || item.ProviderIds?.tmdb || "").trim();
  let tmdbId = tmdbNumericID(providerID);
  if (providerID && !tmdbId) return null;
  let tmdbBase: string;
  try {
    tmdbCredential();
    tmdbBase = resolveTmdbBase(prefs);
  } catch {
    return null; // optional enrichment cannot invalidate usable native metadata
  }
  if (!tmdbId) {
    const query = (item.Name || "").trim();
    const year = item.ProductionYear || 0;
    if (!query || !Number.isInteger(year) || year < 1870 || year > 2200) return null;
    try {
      const payload = await requestTMDBWithPrefs(`/search/${mediaType}`, {
        query, [isTv ? "first_air_date_year" : "year"]: year,
      }, prefs);
      tmdbId = matchedTmdbSearchID(item, (payload as Record<string, unknown>).results, mediaType, year);
      if (!tmdbId) return null;
    } catch {
      return null;
    }
  }
  const cacheKey = `tmdb:v3:${tmdbBase}:${mediaType}:${tmdbId}`;

  let data = parseJSON<TmdbPayload>(host.cacheGet(cacheKey));
  if (!data) {
    try {
      const payload = await requestTMDBWithPrefs(`/${mediaType}/${tmdbId}`, {
        append_to_response: "credits,translations,alternative_titles,images,watch/providers",
        include_image_language: "zh,en,null",
      }, prefs);
      if (Array.isArray(payload)) return null;
      if (payload.id !== undefined && tmdbNumericID(payload.id) !== tmdbId) return null;
      data = payload as TmdbPayload;
      host.cacheSet(cacheKey, JSON.stringify(data));
    } catch {
      return null;
    }
  }
  if (!data) return null;

  const out: TmdbEnrichment = {};
  out.tmdbId = tmdbId;
  if (data.backdrop_path) {
    const cleanPath = data.backdrop_path.startsWith("/") ? data.backdrop_path : `/${data.backdrop_path}`;
    out.backdropUrl = `https://image.tmdb.org/t/p/w1280${cleanPath}`;
  }
  if (typeof data.overview === "string" && data.overview.trim()) {
    out.overview = data.overview.trim();
  }
  if (typeof data.vote_average === "number" && data.vote_average > 0) {
    out.communityRating = Math.round(data.vote_average * 10) / 10;
  }
  const localized = (data.title || data.name || "").trim();
  if (localized) out.localizedTitle = localized;
  const original = (data.original_title || data.original_name || "").trim();
  if (original) out.originalTitle = original;

  const trs = Array.isArray(data.translations?.translations) ? data.translations!.translations! : [];
  const tr =
    trs.find((t) => t.iso_639_1 === "en" && t.iso_3166_1 === "US") ||
    trs.find((t) => t.iso_639_1 === "en");
  const alts = Array.isArray(data.alternative_titles?.titles) ? data.alternative_titles!.titles! : [];
  const alt = alts.find((t) => t.iso_3166_1 === "US") || alts[0];
  const english =
    (tr?.data?.title || tr?.data?.name || alt?.title || (data.original_language === "en" ? original : "") || "").trim();
  if (english) out.englishTitle = english;

  const logos = Array.isArray(data.images?.logos) ? data.images!.logos!.slice() : [];
  const rankLang = (code?: string) => (code === "zh" ? 0 : code === "en" ? 1 : 2);
  logos.sort((a, b) => rankLang(a.iso_639_1) - rankLang(b.iso_639_1) || (b.vote_average || 0) - (a.vote_average || 0));
  const logoPath = logos.find((l) => l && l.file_path)?.file_path || "";
  if (logoPath) {
    out.titleLogoUrl = `https://image.tmdb.org/t/p/original${logoPath.startsWith("/") ? logoPath : `/${logoPath}`}`;
  }

  const platforms: Array<{ name: string; logoUrl?: string }> = [];
  const seenPlatforms = new Set<string>();
  const addPlatform = (name?: string, logoPath?: string) => {
    const cleanName = (name || "").trim();
    if (!cleanName || seenPlatforms.has(cleanName.toLowerCase())) return;
    seenPlatforms.add(cleanName.toLowerCase());
    platforms.push({
      name: cleanName,
      logoUrl: logoPath
        ? `https://image.tmdb.org/t/p/w92${logoPath.startsWith("/") ? logoPath : `/${logoPath}`}`
        : undefined,
    });
  };
  if (Array.isArray(data.networks)) {
    for (const network of data.networks) addPlatform(network?.name, network?.logo_path);
  }
  const providerResults = data["watch/providers"]?.results || {};
  const regions = ["CN", "HK", "TW", "US", "JP"];
  for (const region of regions) {
    const area = providerResults[region] || providerResults[region.toLowerCase()];
    for (const provider of area?.flatrate || []) {
      addPlatform(provider?.provider_name, provider?.logo_path);
    }
  }
  if (platforms.length === 0) {
    for (const region of regions) {
      const area = providerResults[region] || providerResults[region.toLowerCase()];
      for (const provider of [...(area?.rent || []), ...(area?.buy || [])]) {
        addPlatform(provider?.provider_name, provider?.logo_path);
      }
    }
  }
  if (platforms.length === 0) {
    for (const p of await fetchTmdbHtmlPlatforms(mediaType, tmdbId)) addPlatform(p.name, p.filePath);
  }
  if (platforms.length > 0) out.platforms = platforms;

  const directors: string[] = [];
  if (Array.isArray(data.credits?.crew)) {
    for (const c of data.credits!.crew!) {
      if (c && c.job === "Director" && c.name && !directors.includes(c.name)) {
        directors.push(c.name);
      }
    }
  }
  if (directors.length === 0 && Array.isArray(data.created_by)) {
    for (const c of data.created_by) {
      if (c && c.name && !directors.includes(c.name)) {
        directors.push(c.name);
      }
    }
  }
  if (directors.length > 0) {
    out.directors = directors;
  }

  const actors: string[] = [];
  if (Array.isArray(data.credits?.cast)) {
    for (const c of data.credits!.cast!.slice(0, 12)) {
      if (c && c.name && !actors.includes(c.name)) {
        actors.push(c.name);
      }
    }
  }
  if (actors.length > 0) {
    out.actors = actors;
  }

  return out;
}
