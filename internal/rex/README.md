# Embedded Rex metadata runtime

The 31 module sources, module/resource registries and Cheerio browser bundle
are unmodified copies of the user's supplied `_rex_clone/interface/embedded`
and `interface/vendor` handoff snapshot. No credentials, logs, account data,
external gateway encryption code, or remote source updater are included.
The original module author and attribution fields remain in the registry.

`New(Config{TMDBGet, HTTPClient})` creates an in-process Go runtime. The
TMDB callback can be `rexmeta.New(...).TMDBGet`; this package does not import
rexmeta or obtain TMDB credentials itself. `Resources` preserves the original
`providers`, `modules`, `index`, `title`, `file`, `providers`, and `functions`
fields and adds honest execution states. `Run` returns the original
`{module,function,params,result}` shape, with optional diagnostic warnings.

All 31 supplied assets are embedded. Contrary to the original registry's
`encrypted:false` flags, 10 assets start with `REXENC`: these remain untouched,
are marked `protected_source`, and are never decrypted or executed. The other
21 are JavaScript sources whose compilation and metadata are checked.
Only explicitly permitted metadata functions run.
Playback, media URL resolution, danmu, private-account history and unreviewed
functions are not executable. A ready state means local compatibility, not
that a remote provider is currently reachable or credentials are configured.
The fixture-backed allowlist contains 22 entry points across 12 modules;
`functionStates` marks these `verified:true` with `verification:offline_fixture`.
Unverified functions remain listed, disabled, with an explicit reason. Source
files and encrypted envelopes are never returned by the public registry API.
Each call gets a fresh, disposable JS realm, bounded in-memory storage, a
deadline, memory and output limits, and a public-metadata-only network policy.
There is no filesystem or Node access. The optional external gateway remains
a separate, unchanged authenticated/encrypted source.

Default ceilings are 4 concurrent JS calls, 4 simultaneous host requests per
call, 64 requests and 16 MiB total response bytes per call, 4 MiB per response,
256 KiB input, 2 MiB output, 64 MiB JS heap, 12 seconds per request, and 30
seconds per call. Redirects, local/private DNS results, media response types,
cookies, arbitrary authorization headers and raw JavaScript fetch are blocked.
The injected TMDB callback and HTTP transport are trusted host dependencies;
they must respect cancellation and bounded response handling. Tests never
substitute a relaxed policy in a production configuration.

Tests use injected transports and TMDB fixtures: no videos, music, private
Rex API, external gateway, user accounts or live credentials are requested.
