import type { EmbyItem, EmbyItemsResponse, EmbyLibraryPref, RequestConnection } from "./api.ts";

export interface LibraryIdentityRef {
  key: string;
  kind: "movie" | "tv";
  tmdb_id?: string;
  imdb_id?: string;
  douban_id?: string;
}
export interface LibraryMatchRequest { scope?: string; refs: LibraryIdentityRef[] }
interface MatchDependencies<Card> {
  capture(): RequestConnection | null;
  current(conn: RequestConnection): void;
  libraries(): EmbyLibraryPref[];
  request(conn: RequestConnection, path: string, options: { query: Record<string, string | number | boolean> }): Promise<EmbyItemsResponse>;
  mapCard(conn: RequestConnection, item: EmbyItem): Card;
  fields: string;
}

const tmdb = (raw: unknown): string => typeof raw === "string" && /^[0-9]{1,19}$/.test(raw) ? raw.replace(/^0+/, "") : "";
const imdb = (raw: unknown): string => typeof raw === "string" && /^tt[0-9]{7,10}$/.test(raw) && !/^tt0+$/.test(raw) ? raw : "";
function providerProof(item: EmbyItem, name: string): { value: string; present: boolean; invalid: boolean } {
  let value = "", present = false, invalid = false;
  for (const [key, raw] of Object.entries(item.ProviderIds || {})) {
    if (key.toLowerCase() !== name) continue;
    present = true;
    const candidate = name === "imdb" ? imdb(raw) : tmdb(raw);
    if (!candidate) invalid = true;
    if (value && candidate && value !== candidate) invalid = true;
    if (candidate) value = candidate;
  }
  return { value: invalid ? "" : value, present, invalid };
}
function provider(item: EmbyItem, name: string): string { return providerProof(item, name).value; }

// Douban subjects can also identify TV works. This integration deliberately
// admits only observed movie IDs; no episode/series or title-search conversion.
export function nativeMovieDoubanID(item: EmbyItem): string {
  return item.Type === "Movie" ? provider(item, "douban") : "";
}

// Only an in-memory, short-lived identity cache. Never host.cacheSet/kvSet:
// neither native item IDs nor native artwork/user state belongs to public cache.
export function createLibraryMatcher<Card>(deps: MatchDependencies<Card>) {
  let contextKey = "";
  const cache = new Map<string, { at: number; result: any }>();
  return async (req: LibraryMatchRequest) => {
    if (!req || !Array.isArray(req.refs) || req.refs.length < 1 || req.refs.length > 24 ||
        (req.scope !== undefined && (typeof req.scope !== "string" || req.scope.length > 256 || req.scope.trim() !== req.scope))) throw new Error("library_match_invalid");
    const seen = new Set<string>();
    for (const ref of req.refs) {
      if (!ref || typeof ref.key !== "string" || !ref.key || ref.key.length > 200 || ref.key.trim() !== ref.key || seen.has(ref.key) ||
          (ref.kind !== "movie" && ref.kind !== "tv") || (!ref.tmdb_id && !ref.imdb_id && !ref.douban_id) ||
          (ref.tmdb_id !== undefined && (!tmdb(ref.tmdb_id) || tmdb(ref.tmdb_id) !== ref.tmdb_id)) ||
          (ref.imdb_id !== undefined && !imdb(ref.imdb_id)) ||
          (ref.douban_id !== undefined && (ref.kind !== "movie" || !tmdb(ref.douban_id) || tmdb(ref.douban_id) !== ref.douban_id))) throw new Error("library_match_invalid");
      seen.add(ref.key);
    }
    const conn = deps.capture();
    if (!conn || (req.scope && req.scope !== conn.requestScope)) throw new Error("library_match_connection_changed");
    const libraries = deps.libraries().filter((lib) => lib.enabled).slice().sort((a, b) => a.id.localeCompare(b.id));
    const revision = JSON.stringify(libraries.map((lib) => [lib.id, lib.collectionType]));
    const check = () => {
      deps.current(conn);
      const now = deps.libraries().filter((lib) => lib.enabled).slice().sort((a, b) => a.id.localeCompare(b.id));
      if (JSON.stringify(now.map((lib) => [lib.id, lib.collectionType])) !== revision) throw new Error("library_match_libraries_changed");
    };
    const currentKey = conn.requestScope + ":" + revision;
    if (currentKey !== contextKey) { cache.clear(); contextKey = currentKey; }
    const cacheKey = JSON.stringify(req.refs);
    const saved = cache.get(cacheKey);
    if (saved && Date.now() - saved.at < 30000) { check(); return JSON.parse(JSON.stringify(saved.result)); }
    const kinds = [...new Set(req.refs.map((ref) => ref.kind))];
    const tasks = libraries.flatMap((lib) => kinds.map((kind) => ({ lib, kind })));
    const responses: Array<{ kind: string; items: EmbyItem[] }> = new Array(tasks.length);
    let next = 0, partial = false, successful = 0;
    await Promise.all(Array.from({ length: Math.min(2, tasks.length) }, async () => {
      for (;;) {
        const index = next++;
        if (index >= tasks.length) break;
        const { lib, kind } = tasks[index];
        const identities = [...new Set(req.refs.filter((ref) => ref.kind === kind).flatMap((ref) =>
          [...(ref.tmdb_id ? ["tmdb." + ref.tmdb_id] : []), ...(ref.imdb_id ? ["imdb." + ref.imdb_id] : []), ...(ref.douban_id ? ["douban." + ref.douban_id] : [])]))];
        try {
          const response = await deps.request(conn, `/Users/${encodeURIComponent(conn.userId)}/Items`, { query: {
            ParentId: lib.id, Recursive: true, IncludeItemTypes: kind === "movie" ? "Movie" : "Series",
            AnyProviderIdEquals: identities.join(","), Fields: deps.fields, StartIndex: 0, Limit: 100,
            GroupItemsIntoCollections: false,
          } });
          check();
          if (!Array.isArray(response?.Items)) { partial = true; responses[index] = { kind, items: [] }; continue; }
          const raw = response.Items;
          const total = response.TotalRecordCount;
          if (raw.length > 100 || (typeof total === "number" ? total > raw.length : raw.length >= 100)) partial = true;
          responses[index] = { kind, items: raw.slice(0, 100) };
          successful++;
        } catch {
          check();
          partial = true;
          responses[index] = { kind, items: [] };
        }
      }
    }));
    check();
    if (tasks.length && successful === 0) throw new Error("library_match_unavailable");
    const matches = req.refs.map((ref) => {
      const byID = new Map<string, EmbyItem>();
      let conflict = false;
      for (const response of responses) {
        if (response.kind !== ref.kind) continue;
        for (const item of response.items) {
          if (!item || typeof item.Id !== "string" || !item.Id.trim() || item.Type !== (ref.kind === "movie" ? "Movie" : "Series")) continue;
          const proofs = [
            { wanted: ref.tmdb_id, actual: providerProof(item, "tmdb") },
            { wanted: ref.imdb_id, actual: providerProof(item, "imdb") },
            { wanted: ref.douban_id, actual: providerProof(item, "douban") },
          ];
          if (!proofs.some((proof) => proof.wanted && proof.wanted === proof.actual.value)) continue;
          if (proofs.some((proof) => proof.wanted && proof.actual.present && (proof.actual.invalid || proof.wanted !== proof.actual.value))) { conflict = true; continue; }
          byID.set(item.Id, item);
        }
      }
      const items = [...byID.values()].sort((a, b) => a.Id.localeCompare(b.Id));
      if (items.length > 12) partial = true;
      return { key: ref.key, status: items.length ? "exact" : conflict ? "conflict" : partial ? "incomplete" : "unmatched",
        cards: items.slice(0, 12).map((item) => {
          // Preserve the exact, case-insensitive provider proof in the host
          // projection without mutating the native response or item cache.
          const ids = { ...(item.ProviderIds || {}) };
          for (const key of Object.keys(ids)) if (["tmdb", "imdb", "douban"].includes(key.toLowerCase())) delete ids[key];
          const t = provider(item, "tmdb"), i = provider(item, "imdb");
          const d = nativeMovieDoubanID(item);
          if (t) ids.Tmdb = t;
          if (i) ids.Imdb = i;
          if (d) ids.Douban = d;
          return deps.mapCard(conn, { ...item, ProviderIds: ids });
        }) };
    });
    const result = { scope: conn.requestScope, library_revision: revision, partial, matches };
    if (!partial) {
      if (cache.size >= 64) cache.delete(cache.keys().next().value!);
      cache.set(cacheKey, { at: Date.now(), result: JSON.parse(JSON.stringify(result)) });
    }
    return result;
  };
}
