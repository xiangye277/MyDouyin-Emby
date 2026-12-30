# Native public metadata client

This package replaces the *native metadata adapters* of the user-supplied
Node gateway. It does not execute the 31 JavaScript modules; the embedded
runtime can receive `Client.TMDBGet` as a callback. No Node process, local
gateway, private Rex API, personal token file, media download, or change to
the application's authentication/encryption is involved.

## Stable API

```go
client := rexmeta.New(rexmeta.Config{
    TMDBFetch:     optionalAuthorizedPluginCallback,
    TMDBKey:       configuredTMDBKey,
    TraktClientID: configuredPublicClientID,
    Region:        "CN",
    HTTPClient:    optionalHTTPClient,
})
result := client.Fetch(ctx, rexmeta.Request{
    TMDBID: "42", Type: "tv", Title: localizedTitle,
    OriginalTitle: originalTitle, Year: "2020", RTSlug: optionalKnownSlug,
})

// Bind this method to Widget.tmdb.get through the runtime host.
data, err := client.TMDBGet(ctx, "/trending/all/day", map[string]any{"page": 1})
if errors.Is(err, rexmeta.ErrTMDBNotConfigured) {
    // Record missing_credentials even if module JS later catches the error.
}
```

`Request.Type` is `movie` or `tv` (empty defaults to movie). `TMDBID` is a
positive decimal ID and `Year` is a four-digit string. IDs are never found by
guessing a title's slug. The caller's context bounds every request and body
read. One immutable client can be reused concurrently. The package does not
persist responses or credentials; hosts can apply their own metadata cache.

`Result` returns:

- `Ratings`: only observed, validated values. Keys are `tmdb`, `trakt`,
  `rotten-critics`, and `rotten-audience`. Missing entries must stay hidden.
- `RatingArtwork`: official asset *names* (`rating.tmdb`, `trakt`, `fresh`,
  `rotten`, `upright`, `spilled`) for the host's existing official resources.
  No downloaded or approximated logos are synthesized here. The normal
  fresh/upright cutoff is 60%; certification/verification is never inferred.
- `TitleLogoURL`: a real TMDB `images.logos` path, preferring zh, en, then
  language-neutral artwork and sorting within each language by votes. An
  absent logo remains absent. English titles come from an English translation,
  US alternative title, or an explicitly English original language only.
- `Platforms`: actual networks or regional watch providers with numeric `ID`,
  `Name`, `LogoURL`, `Region`, `Source`, `Kind`, and optional TMDB watch `URL`.
- `Errors`: per-source, stable redacted codes. Source keys are `tmdb`,
  `trakt`, `rottenTomatoes`, `platforms`, or `request`. Partial results remain
  usable. There are no request URLs, credentials, raw response bodies, or
  underlying transport error strings in error values, and this package logs
  nothing.

## Credentials and region

When `Config.TMDBFetch` is supplied, **every** TMDB detail, provider, and
`TMDBGet` request uses that authorized callback. No TMDB key/environment
value is read or retained by this client in that mode, and a callback error
does not trigger a second direct request. The host can reuse the key already
held by its plugin without returning the secret to the app or to rexmeta.
The callback receives the validated relative path, normalized string query
values (including default `language=zh-CN`), and a timeout-bounded context.
It must honor cancellation and bound its network body before JSON decoding;
rexmeta also validates and size-checks the serialized callback result. The
callback may return ordinary JSON data or `json.RawMessage`.

Return `ErrTMDBNotConfigured` (including wrapped errors) or an error with the
exact code `tmdb_not_configured` to preserve missing-credential detection.
Other callback errors are redacted to safe native error codes. Do not bind
a client's `TMDBFetch` back to that same client's `TMDBGet` recursively.

Without a callback, precedence is explicit `Config` value, then the corresponding environment
variable:

| Field | Environment | Fallback |
| --- | --- | --- |
| `TMDBKey` | `TMDB_API_KEY` | None; `ErrTMDBNotConfigured` / `tmdb_not_configured` |
| `TraktClientID` | `TRAKT_CLIENT_ID` | Public module application ID described below |
| `Region` | `MYEMBY_REGION` | `CN` |

A TMDB v3 API key uses the API's `api_key` query parameter; a TMDB read-access
JWT (or an explicit `Bearer …` string) uses the Authorization header. Secrets
are never read from files. The public default Trakt application ID is copied
verbatim from the user-provided `rex778_modules/05_MakkaPakka-ALL.js`, line 18,
`DEFAULT_TRAKT_ID`; it is **not** a personal OAuth token or client secret.
It can be replaced via configuration. No availability guarantee is made for
that third-party application's quota or continued registration.

## Data provenance and conservative matching

- **TMDB:** fixed public v3 origin `https://api.themoviedb.org/3`. Detail ID
  and any returned media type must match the request. Ratings use actual
  `vote_average` with positive `vote_count`, rounded to one decimal.
- **Trakt:** fixed origin `https://api.trakt.tv`, API version 2. First request
  `/search/tmdb/{id}?type=movie|show`; inspect every row and require exact
  type **and** `ids.tmdb`. Use the unique positive `ids.trakt`, not a title
  slug or the first result, for `/movies|shows/{traktId}/ratings`. Ambiguous
  mappings, absent votes, and invalid scores are omitted.
- **Rotten Tomatoes:** only public search/title HTML at
  `https://www.rottentomatoes.com`. An explicit validated `RTSlug` can be used
  directly. Otherwise search using supplied or verified translated titles;
  accept only a unique exact title and release/start-year match with the
  correct `/m/` or `/tv/` path. Case and whitespace normalize, but fuzzy
  matching, guessed slugs, first-result selection, and year-free matching do
  not occur. Current camelCase/hyphenated `rt-text` slots and legacy
  `score-board`/`score-pairs` attributes are supported. Percentages must be
  integers from 0 to 100. Conflicting or unrecognized score markup is omitted.
- **Networks:** TV `networks`, source `tmdb-network`, kind `network`, region
  from `origin_country`. These describe the originating broadcaster, not
  streaming availability in the user's current region.
- **Watch providers:** `/{type}/{id}/watch/providers`, source
  `tmdb-watch-provider`, region exactly as configured, with kinds `flatrate`,
  `free`, `ads`, `rent`, or `buy`. The same provider can have several kinds;
  duplicate IDs within one kind are removed. A missing country never falls
  back to a different country. Provider data is TMDB's JustWatch-sourced
  availability; hosts should retain appropriate TMDB/JustWatch attribution.
  `production_companies` are never used as broadcasters/platforms.

Reference behavior was read from the user handoff's `interface/README.md`,
`interface/server.mjs` native adapter section, and `RATINGS_TMDB.md`. Unlike
that gateway's original Trakt adapter, this package does not trust the first
search row. No request was made to `api.rexnow.tv` or any live metadata service
during implementation/testing.

## HTTP and runtime boundaries

- Default total `Fetch` / individual request timeout: 12 seconds, capped at
  30 seconds. Caller deadlines can shorten it. Independent identified RT,
  TMDB, platform, and Trakt work run concurrently; a slow TMDB request does
  not discard an already successful independent RT/Trakt result.
- Default response limit: 4 MiB, capped at 8 MiB, counted **after gzip
  decompression**. Injected transports that leave gzip encoded are handled
  too. Status errors, malformed JSON, oversized bodies, canceled requests,
  and timeouts have fixed safe error codes.
- All redirects are refused, even same-origin redirects. No query/header
  credential is forwarded to a redirect destination. A supplied `http.Client`
  is copied and its cookie jar is not used; the caller's client is unchanged.
- `TMDBGet` accepts relative v3 paths and scalar/flat-array query values. It
  rejects absolute URLs, protocol-relative URLs, traversal, encoded path
  tricks, embedded queries/fragments, and caller-provided auth overrides.
  It is read-only and returns ordinary Go JSON maps/slices/scalars (including
  `float64` numbers) suitable for a JavaScript VM.
- Embedded hosts should record errors at the callback boundary; JavaScript
  catching an error and returning `[]` must not be reported as source health.
- RT HTML layout, quotas, or regional availability may change. Such cases
  produce missing fields plus source errors, not fabricated replacements.

## Offline validation

Tests use `httptest` and injected transports only. The test transport rewrites
the three fixed public origins to a loopback server and refuses all others.

```text
go test -short -count=1 -cover ./internal/rexmeta
GOOS=windows GOARCH=amd64 go vet ./internal/rexmeta
```

Coverage includes missing credentials and environment precedence, all four
ratings, verified title/artwork selection, wrong/ambiguous Trakt identities,
RT exact/ambiguous/missing identity and both score markup versions, platform
region isolation, partial failures, timeout/cancellation including body reads,
decoded gzip limits, redirect refusal, and secret-bearing error redaction.
