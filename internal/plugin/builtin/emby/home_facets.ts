import type { EmbyItem, EmbyItemsResponse, EmbyLibraryPref, RequestConnection } from "./api.ts";

export interface EmbyHomeFacetRequest { scope?: string; library_offset: number }
interface FacetCard {
  id: string; title: string; content_kind?: string; work_id?: string;
  poster_url?: string; backdrop_url?: string; year?: number; score?: string;
  tmdb_id?: string; imdb_id?: string; douban_id?: string; kind_label?: string;
}
interface NativeAssociation { Id?: string | number; Name?: string; PrimaryImageTag?: string }
interface NativeFacetItem extends EmbyItem {
  Studios?: NativeAssociation[];
  GenreItems?: NativeAssociation[];
  // Only an explicitly supplied network association is a network. Series
  // Studios/SeriesStudio and name lookalikes are never reclassified as one.
  Networks?: NativeAssociation[];
}
interface FacetDependencies<Card extends FacetCard> {
  capture(): RequestConnection | null;
  current(conn: RequestConnection): void;
  libraries(): EmbyLibraryPref[];
  request(conn: RequestConnection, path: string, options: { query: Record<string, string | number | boolean> }): Promise<EmbyItemsResponse>;
  mapCard(conn: RequestConnection, item: EmbyItem): Card;
  image(conn: RequestConnection, id: string, tag: string): string;
  fields: string;
}
interface HomeFacet {
  kind: "person" | "genre" | "studio" | "network";
  id: string; name: string; image_url: string; sample_count: number; cards: FacetCard[];
}
interface FacetSample { items: NativeFacetItem[]; at: number; partial: boolean }

function text(raw: unknown, maximum = 120): string {
  if (typeof raw !== "string") return "";
  const value = raw.trim();
  return value && Array.from(value).length <= maximum && !/[\u0000-\u001f\u007f]/.test(value) ? value : "";
}
function itemID(raw: unknown): string {
  const value = text(raw, 256);
  return value && !value.includes("://") && !value.startsWith("rex-external:") ? value : "";
}
function nativeItems(raw: unknown): NativeFacetItem[] {
  if (!Array.isArray(raw)) return [];
  const ids = new Set<string>();
  const items: NativeFacetItem[] = [];
  for (const candidate of raw.slice(0, 24)) {
    if (!candidate || (candidate.Type !== "Movie" && candidate.Type !== "Series")) continue;
    const id = itemID(candidate.Id);
    if (!id || !text(candidate.Name, 300) || ids.has(id)) continue;
    ids.add(id);
    const item = JSON.parse(JSON.stringify(candidate)) as NativeFacetItem;
    item.People = Array.isArray(item.People) ? item.People.slice(0, 24).filter((person) => person && typeof person.Name === "string") : [];
    item.Genres = Array.isArray(item.Genres) ? item.Genres.slice(0, 16) : [];
    item.GenreItems = Array.isArray(item.GenreItems) ? item.GenreItems.slice(0, 16) : [];
    item.Studios = Array.isArray(item.Studios) ? item.Studios.slice(0, 12) : [];
    item.Networks = Array.isArray(item.Networks) ? item.Networks.slice(0, 12) : [];
    items.push(item);
    if (items.length === 24) break;
  }
  return items;
}
function thinCard(card: FacetCard): FacetCard {
  // Associations repeat a small routing/artwork card, not large descriptions,
  // media sources, headers or playback payloads for every person and genre.
  return { id: card.id, title: card.title, content_kind: card.content_kind, work_id: card.work_id,
    poster_url: card.poster_url, backdrop_url: card.backdrop_url, year: card.year, score: card.score,
    tmdb_id: card.tmdb_id, imdb_id: card.imdb_id, douban_id: card.douban_id, kind_label: card.kind_label };
}

// Native home observations and fallback samples are memory-only and belong to
// exactly one current connection + enabled-library revision. No per-person,
// per-studio, artwork download, TMDB request or whole-library scan occurs here.
export function createEmbyHomeFacets<Card extends FacetCard>(deps: FacetDependencies<Card>) {
  let contextKey = "";
  const samples = new Map<string, FacetSample>();
  const pending = new Map<string, Promise<FacetSample>>();
  const enabled = () => deps.libraries().filter((lib) => lib.enabled);
  const revisionOf = (libraries: EmbyLibraryPref[]) => JSON.stringify(libraries.map((lib) => [lib.id, lib.collectionType]));
  const synchronize = (conn: RequestConnection, revision: string) => {
    deps.current(conn);
    const next = conn.requestScope + ":" + revision;
    if (next !== contextKey) { contextKey = next; samples.clear(); pending.clear(); }
    return next;
  };
  const remember = (id: string, sample: FacetSample) => {
    if (!samples.has(id) && samples.size >= 32) samples.delete(samples.keys().next().value!);
    samples.set(id, sample);
  };
  const observe = (conn: RequestConnection, libraryID: string, raw: EmbyItem[]) => {
    try {
      const libraries = enabled();
      if (!libraries.some((lib) => lib.id === libraryID)) return;
      synchronize(conn, revisionOf(libraries));
      const items = nativeItems(raw);
      // An episode-only Latest response is not evidence that no Series exist.
      if (items.length || raw.length === 0) remember(libraryID, { items, at: Date.now(), partial: true });
    } catch { /* a retiring home request cannot populate the new account */ }
  };
  const load = async (req: EmbyHomeFacetRequest) => {
    if (!req || !Number.isInteger(req.library_offset) || req.library_offset < 0 || req.library_offset > 100000 ||
        (req.scope !== undefined && (typeof req.scope !== "string" || req.scope.length > 256 || req.scope !== req.scope.trim()))) throw new Error("home_facets_invalid");
    const conn = deps.capture();
    if (!conn || (req.scope && req.scope !== conn.requestScope)) throw new Error("home_facets_connection_changed");
    const libraries = enabled();
    const revision = revisionOf(libraries);
    if (req.library_offset > libraries.length) throw new Error("home_facets_libraries_changed");
    const capturedKey = synchronize(conn, revision);
    const check = () => {
      deps.current(conn);
      if (revisionOf(enabled()) !== revision || contextKey !== capturedKey) throw new Error("home_facets_libraries_changed");
    };
    const batch = libraries.slice(req.library_offset, req.library_offset + 4);
    const results: FacetSample[] = new Array(batch.length);
    let next = 0, failures = 0;
    await Promise.all(Array.from({ length: Math.min(2, batch.length) }, async () => {
      for (;;) {
        const index = next++;
        if (index >= batch.length) break;
        const lib = batch[index];
        check();
        const saved = samples.get(lib.id);
        if (saved && Date.now() - saved.at < 60000) { results[index] = saved; continue; }
        let job = pending.get(lib.id);
        if (!job) {
          job = (async () => {
            const response = await deps.request(conn, `/Users/${encodeURIComponent(conn.userId)}/Items`, { query: {
              ParentId: lib.id, Recursive: true, IncludeItemTypes: "Movie,Series", StartIndex: 0, Limit: 24,
              SortBy: "DateCreated,SortName", SortOrder: "Descending", GroupItemsIntoCollections: false,
              Fields: deps.fields,
            } });
            check();
            if (!Array.isArray(response?.Items)) throw new Error("home_facets_invalid_response");
            const items = nativeItems(response.Items);
            const total = response.TotalRecordCount;
            const partial = typeof total !== "number" || total > items.length || response.Items.length > items.length;
            const sample = { items, partial, at: Date.now() };
            remember(lib.id, sample);
            return sample;
          })();
          pending.set(lib.id, job);
        }
        try { results[index] = await job; }
        catch { check(); failures++; results[index] = { items: [], partial: true, at: Date.now() }; }
        finally { if (pending.get(lib.id) === job) pending.delete(lib.id); }
      }
    }));
    check();
    if (batch.length && failures === batch.length) throw new Error("home_facets_unavailable");
    const cards = new Map<string, FacetCard>();
    const facets = new Map<string, HomeFacet & { associated: Set<string> }>();
    const add = (kind: HomeFacet["kind"], association: NativeAssociation, card: FacetCard, requireID = false) => {
      if (!association) return;
      const name = text(association.Name);
      const nativeID = itemID(typeof association.Id === "number" && Number.isSafeInteger(association.Id) && association.Id > 0 ? String(association.Id) : association.Id);
      if (!name || (requireID && !nativeID)) return;
      const id = nativeID || "name:" + name;
      const key = kind + ":" + id;
      let facet = facets.get(key);
      if (!facet) {
        const tag = text(association.PrimaryImageTag, 200);
        facet = { kind, id, name, image_url: nativeID && tag ? deps.image(conn, nativeID, tag) : "",
          sample_count: 0, cards: [], associated: new Set<string>() };
        facets.set(key, facet);
      }
      if (facet.associated.has(card.id)) return;
      facet.associated.add(card.id);
      facet.sample_count++;
      if (facet.cards.length < 12) facet.cards.push(card);
    };
    for (const sample of results) for (const item of sample.items) {
      if (cards.has(item.Id)) continue;
      const card = thinCard(deps.mapCard(conn, item));
      if (!itemID(card.id) || (card.content_kind !== "movie" && card.content_kind !== "series")) continue;
      cards.set(card.id, card);
      for (const person of item.People || []) {
        if (person.Type === "Actor" || person.Type === "Director") add("person", person, card, true);
      }
      const namedGenres = new Set<string>();
      for (const genre of item.GenreItems || []) { add("genre", genre, card); namedGenres.add(text(genre?.Name)); }
      for (const name of item.Genres || []) if (!namedGenres.has(text(name))) add("genre", { Name: name }, card);
      if (item.Type === "Movie") for (const studio of item.Studios || []) add("studio", studio, card);
      if (item.Type === "Series") for (const network of item.Networks || []) add("network", network, card);
    }
    check();
    const selected: HomeFacet[] = [];
    let truncated = false;
    for (const kind of ["person", "genre", "studio", "network"] as const) {
      const ranked = [...facets.values()].filter((facet) => facet.kind === kind)
        .sort((a, b) => b.sample_count - a.sample_count || a.id.localeCompare(b.id));
      truncated = truncated || ranked.length > 12;
      for (const facet of ranked.slice(0, 12)) {
        truncated = truncated || facet.cards.length < facet.sample_count;
        const { associated: _, ...safe } = facet;
        selected.push(safe);
      }
    }
    const values = [...cards.values()];
    const offset = req.library_offset + batch.length;
    return { scope: conn.requestScope, library_revision: revision, facets: selected,
      movies: values.filter((card) => card.content_kind === "movie"), series: values.filter((card) => card.content_kind === "series"),
      next_library_offset: offset, has_more: offset < libraries.length,
      partial: truncated || offset < libraries.length || req.library_offset > 0 || results.some((sample) => sample.partial) };
  };
  return { observe, load };
}
