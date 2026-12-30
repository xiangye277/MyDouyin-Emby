package app

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"douyin/internal/plugin"
	"douyin/internal/rex"
	"douyin/internal/rexmeta"
)

// The embedded snapshot is a separate local source. It does not remove or
// relax authentication/encryption on a separately configured remote gateway.
var embyEmbeddedRuntime = rex.New(rex.Config{TMDBGet: func(ctx context.Context, path string, params map[string]any) (any, error) {
	return rexmeta.New(rexmeta.Config{}).TMDBGet(ctx, path, params)
}})

var embyEmbeddedResources = func() ([]byte, error) { return embyEmbeddedRuntime.Resources() }
var embyEmbeddedRun = func(ctx context.Context, p *pluginApp, module, function string, params map[string]any) ([]byte, error) {
	client := embyRexMetadataClient(p)
	runtime := rex.New(rex.Config{TMDBGet: client.TMDBGet})
	out, err := runtime.Run(ctx, module, function, params)
	if err != nil {
		return nil, err
	}
	return embyRexEnrichIdentities(ctx, out, client.TMDBGet), nil
}

type embyTMDBRequester interface {
	RequestTMDB(context.Context, string, map[string]any) (json.RawMessage, error)
}

func embyRexMetadataClient(p *pluginApp) *rexmeta.Client {
	config := rexmeta.Config{HTTPClient: embyMetadataHTTPClient(p)}
	// An explicitly supplied process override is selected up front, not as a
	// hidden retry after the authorized plugin bridge rejects a request.
	if strings.TrimSpace(os.Getenv("TMDB_API_KEY")) != "" {
		return rexmeta.New(config)
	}
	if p != nil {
		if provider, ok := p.inst.(embyTMDBRequester); ok && p.id == "emby" {
			config.TMDBFetch = func(ctx context.Context, path string, params map[string]any) (any, error) {
				raw, err := provider.RequestTMDB(ctx, path, params)
				return raw, err
			}
		}
	}
	return rexmeta.New(config)
}

// UI tests use injected metadata responses; native adapter tests separately
// exercise parsing and network limits with a mock transport. No UI fixture
// should issue accidental requests using the machine's environment.
var embyNativeMetadata = func(ctx context.Context, p *pluginApp, card plugin.CatalogCard, typ string) rexmeta.Result {
	if testing.Testing() {
		return rexmeta.Result{Errors: map[string]string{"metadata": "offline_ui_fixture"}}
	}
	return embyRexMetadataClient(p).Fetch(ctx, rexmeta.Request{
		TMDBID: card.TMDBID, IMDBID: card.IMDBID, Type: typ, Title: card.Title,
		OriginalTitle: pluginFirstNonEmpty(card.OriginalTitle, card.EnglishTitle),
		EnglishTitle:  card.EnglishTitle,
		Year:          strconv.Itoa(card.Year),
	})
}

// The adapter publishes a source the moment it settles. UI fixtures retain the
// legacy injectable fetcher, while dedicated coordinator tests inject gates.
var embyNativeMetadataProgress = func(ctx context.Context, client *rexmeta.Client, p *pluginApp, card plugin.CatalogCard, typ string, sources []string, publish func(rexmeta.Update)) {
	if testing.Testing() {
		result := embyNativeMetadata(ctx, p, card, typ)
		for i, source := range sources {
			publish(rexmeta.Update{Source: source, Result: result, Complete: i == len(sources)-1})
		}
		return
	}
	client.FetchIncremental(ctx, rexmeta.Request{TMDBID: card.TMDBID, IMDBID: card.IMDBID, Type: typ, Title: card.Title, OriginalTitle: card.OriginalTitle, EnglishTitle: card.EnglishTitle, Year: strconv.Itoa(card.Year), Sources: sources}, publish)
}

func embyMetadataRemoteConfigured() bool {
	return strings.TrimSpace(os.Getenv("MYEMBY_GATEWAY_URL")) != ""
}

func embyRexResourceLocal(p *pluginApp) bool {
	return p != nil && !p.rexResRemote
}

type embyRexResultItem struct {
	Title       string
	Year        string
	Description string
	Poster      string
	TMDBID      string
	Kind        string
}

// External identifiers are not Emby item IDs. These results can open a local
// library search, never go directly into the Emby playback resolver.
func embyRexResultItems(raw string) []embyRexResultItem {
	var envelope struct {
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal([]byte(raw), &envelope) != nil || len(envelope.Result) == 0 {
		return nil
	}
	var rows []map[string]any
	if json.Unmarshal(envelope.Result, &rows) != nil {
		var wrapped struct {
			Items   []map[string]any `json:"items"`
			Results []map[string]any `json:"results"`
		}
		if json.Unmarshal(envelope.Result, &wrapped) != nil {
			return nil
		}
		rows = wrapped.Items
		if len(rows) == 0 {
			rows = wrapped.Results
		}
	}
	text := func(m map[string]any, keys ...string) string {
		for _, key := range keys {
			switch v := m[key].(type) {
			case string:
				if strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			case float64:
				if v > 0 {
					return strconv.FormatFloat(v, 'f', -1, 64)
				}
			}
		}
		return ""
	}
	var out []embyRexResultItem
	for _, row := range rows {
		name := text(row, "title", "name")
		if name == "" {
			continue
		}
		poster := text(row, "posterPath", "poster_path", "poster", "poster_url")
		if strings.HasPrefix(poster, "/") {
			poster = "https://image.tmdb.org/t/p/w500" + poster
		}
		imageURL, err := url.Parse(poster)
		if err != nil || imageURL.Scheme != "https" || imageURL.User != nil || (imageURL.Hostname() != "image.tmdb.org" && imageURL.Hostname() != "media.themoviedb.org") {
			poster = ""
		}
		year := text(row, "year", "releaseDate", "release_date", "first_air_date")
		if len(year) > 4 {
			year = year[:4]
		}
		out = append(out, embyRexResultItem{Title: name, Year: year, Description: text(row, "description", "overview", "subtitle"), Poster: poster, TMDBID: text(row, "tmdbId", "tmdb_id", "id"), Kind: text(row, "mediaType", "media_type")})
		if len(out) == 100 {
			break
		}
	}
	return out
}

// Some supplied Rex entry points intentionally return only identities such as
// movie.157336. Resolve those through the same authorized TMDB adapter before
// presenting cards. An unresolvable identity remains explicit raw data.
func embyRexEnrichIdentities(ctx context.Context, raw []byte, lookup func(context.Context, string, map[string]any) (any, error)) []byte {
	var envelope map[string]json.RawMessage
	var items []map[string]any
	if json.Unmarshal(raw, &envelope) != nil || json.Unmarshal(envelope["result"], &items) != nil {
		return raw
	}
	type identityJob struct {
		kind, id string
		number   uint64
		indices  []int
	}
	jobsByID := map[string]*identityJob{}
	var jobs []*identityJob
	for i, item := range items {
		if i >= 24 || ctx.Err() != nil {
			break
		}
		if title, ok := item["title"].(string); ok && strings.TrimSpace(title) != "" {
			continue
		}
		identity, _ := item["id"].(string)
		parts := strings.Split(identity, ".")
		if len(parts) != 2 || (parts[0] != "movie" && parts[0] != "tv") {
			continue
		}
		id, err := strconv.ParseUint(parts[1], 10, 64)
		if err != nil || id == 0 {
			continue
		}
		canonical := parts[0] + ":" + strconv.FormatUint(id, 10)
		job := jobsByID[canonical]
		if job == nil {
			job = &identityJob{kind: parts[0], id: strconv.FormatUint(id, 10), number: id}
			jobsByID[canonical] = job
			jobs = append(jobs, job)
		}
		job.indices = append(job.indices, i)
	}
	// A bounded worker pool turns the old 24-request serial chain into at most
	// three concurrent lookups. Duplicates share one result; display order stays
	// untouched. The injected authorized client must honor the caller's context.
	var failures atomic.Int32
	queue := make(chan *identityJob, len(jobs))
	for _, job := range jobs {
		queue <- job
	}
	close(queue)
	var workers sync.WaitGroup
	for range min(3, len(jobs)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for job := range queue {
				if ctx.Err() != nil {
					failures.Add(1)
					continue
				}
				data, err := lookup(ctx, "/"+job.kind+"/"+job.id, map[string]any{"language": "zh-CN"})
				if err != nil {
					failures.Add(1)
					continue
				}
				payload, err := json.Marshal(data)
				if err != nil {
					failures.Add(1)
					continue
				}
				var full map[string]any
				if json.Unmarshal(payload, &full) != nil {
					failures.Add(1)
					continue
				}
				fullID, ok := full["id"].(float64)
				if !ok || fullID != float64(job.number) {
					failures.Add(1)
					continue
				}
				title, _ := full["title"].(string)
				if title == "" {
					title, _ = full["name"].(string)
				}
				if strings.TrimSpace(title) == "" {
					failures.Add(1)
					continue
				}
				for _, index := range job.indices {
					item := items[index]
					item["title"], item["tmdbId"], item["mediaType"] = title, job.id, job.kind
					for _, field := range []string{"poster_path", "backdrop_path", "overview", "release_date", "first_air_date"} {
						if value, ok := full[field]; ok {
							item[field] = value
						}
					}
				}
			}
		}()
	}
	workers.Wait()
	result, err := json.Marshal(items)
	if err != nil {
		return raw
	}
	envelope["result"] = result
	if failures.Load() > 0 {
		envelope["enrichmentWarning"] = json.RawMessage(`"部分条目未能取得标题，请检查 TMDB 数据接口配置"`)
	}
	out, err := json.Marshal(envelope)
	if err != nil {
		return raw
	}
	return out
}
