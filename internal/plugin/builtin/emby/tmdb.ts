// Optional TMDB v3 metadata enrichment for Emby items missing backdrop, overview, cast, or rating.

import {
  DEFAULT_TMDB_API,
  EmbyItem,
  EmbyPrefs,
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
  if (prefs.tmdbApiBase) {
    try {
      return normalizeBaseUrl(prefs.tmdbApiBase).baseUrl;
    } catch {
      return DEFAULT_TMDB_API;
    }
  }
  return DEFAULT_TMDB_API;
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

export async function enrichItemWithTmdb(item: EmbyItem, prefs: EmbyPrefs): Promise<TmdbEnrichment | null> {
  const apiKey = (host.secretGet(SEC_TMDB_KEY) || "").trim();
  if (!apiKey) return null;

  const isTv = item.Type === "Series" || item.Type === "Season" || item.Type === "Episode";
  const mediaType = isTv ? "tv" : "movie";
  let tmdbId = (item.ProviderIds?.Tmdb || item.ProviderIds?.tmdb || "").trim();
  const tmdbBase = resolveTmdbBase(prefs);
  const isBearer = apiKey.startsWith("eyJ") && apiKey.includes(".");
  if (!tmdbId) {
    const query = (item.Name || "").trim();
    if (!query) return null;
    try {
      const p = new URLSearchParams();
      p.set("language", "zh-CN");
      p.set("query", query);
      if (!isBearer) p.set("api_key", apiKey);
      if (item.ProductionYear && item.ProductionYear > 0) {
        p.set(isTv ? "first_air_date_year" : "year", String(item.ProductionYear));
      }
      const headers: Record<string, string> = { Accept: "application/json" };
      if (isBearer) headers["Authorization"] = `Bearer ${apiKey}`;
      const resp = await fetch(`${tmdbBase}/3/search/${mediaType}?${p.toString()}`, { method: "GET", headers });
      if (!resp.ok) return null;
      const results = ((await resp.json()) as { results?: Array<{ id?: number; name?: string; title?: string; first_air_date?: string; release_date?: string }> }).results || [];
      const year = String(item.ProductionYear || "");
      const matched = results.find((r) => {
        if (!r?.id) return false;
        const date = r.first_air_date || r.release_date || "";
        return !year || date.startsWith(year);
      }) || results.find((r) => r?.id);
      if (!matched?.id) return null;
      tmdbId = String(matched.id);
    } catch {
      return null;
    }
  }
  const cacheKey = `tmdb:v2:${mediaType}:${tmdbId}`;

  let data = parseJSON<TmdbPayload>(host.cacheGet(cacheKey));
  if (!data) {
    try {
      const base = tmdbBase;
      const params = new URLSearchParams();
      params.set("language", "zh-CN");
      params.set("append_to_response", "credits,translations,alternative_titles,images,watch/providers");
      params.set("include_image_language", "zh,en,null");
      if (!isBearer) {
        params.set("api_key", apiKey);
      }
      const headers: Record<string, string> = { Accept: "application/json" };
      if (isBearer) {
        headers["Authorization"] = `Bearer ${apiKey}`;
      }
      const url = `${base}/3/${mediaType}/${encodeURIComponent(tmdbId)}?${params.toString()}`;
      const resp = await fetch(url, { method: "GET", headers });
      if (resp.ok) {
        data = (await resp.json()) as TmdbPayload;
      }
      if (data) {
        host.cacheSet(cacheKey, JSON.stringify(data));
      }
    } catch {
      data = null;
    }
  }
  if (!data) {
    const htmlPlatforms = await fetchTmdbHtmlPlatforms(mediaType, tmdbId);
    return htmlPlatforms.length > 0
      ? {
          tmdbId,
          platforms: htmlPlatforms.map((p) => ({
            name: p.name,
            logoUrl: `https://image.tmdb.org/t/p/w92${p.filePath}`,
          })),
        }
      : null;
  }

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
