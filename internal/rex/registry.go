// Package rex runs the user's supplied public Widget modules in-process.
// It is independent of the optional, authenticated external Rex gateway.
package rex

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/MoeForge/moejs"
)

//go:embed embedded/modules/* embedded/modules.json embedded/resources.json vendor/cheerio.bundle.js shim.js
var assets embed.FS

type FunctionState struct {
	Executable   bool   `json:"executable"`
	Verified     bool   `json:"verified"`
	Verification string `json:"verification,omitempty"`
	Reason       string `json:"reason,omitempty"`
}

// Module preserves the handoff registry's fields. Executable means that an
// explicitly reviewed metadata entry point is available, not live connectivity.
type Module struct {
	Index          int                      `json:"index"`
	ID             string                   `json:"id"`
	Title          string                   `json:"title"`
	WidgetID       string                   `json:"widgetId"`
	Version        string                   `json:"version"`
	Author         string                   `json:"author"`
	File           string                   `json:"file"`
	Bytes          int                      `json:"bytes"`
	Encrypted      bool                     `json:"encrypted"`
	Providers      []string                 `json:"providers"`
	Endpoints      []string                 `json:"endpoints"`
	Functions      []string                 `json:"functions"`
	Embedded       bool                     `json:"embedded"`
	Compiled       bool                     `json:"compiled"`
	MetadataValid  bool                     `json:"metadataValid"`
	Executable     bool                     `json:"executable"`
	Status         string                   `json:"status"`
	Reason         string                   `json:"reason,omitempty"`
	FunctionStates map[string]FunctionState `json:"functionStates"`
	Metadata       json.RawMessage          `json:"metadata,omitempty"`
}

type registryEntry struct {
	module Module
	script *moejs.Script
}

var registry struct {
	sync.Once
	entries []registryEntry
	err     error
}

// Explicit entry-point policy. Every entry has an offline fixture that executes
// the actual supplied source and asserts nonempty metadata and host calls.
// No playback, resource resolution, danmu, private account history, or helpers.
var metadataFunctions = map[string][]string{
	"03_anime.js":                       {"loadTmdbAnimeRanking", "loadAniListRanking", "loadMalRanking"},
	"04_zjrllogvar.js":                  {"loadTmdbItems", "loadWeekTmdbItems"},
	"05_MakkaPakka-ALL.js":              {"routeTrendsHub"},
	"07_makkapakka_hub_list_2.0.js":     {"loadDouban"},
	"12_qqyszq.js":                      {"loadGlobalList", "loadGenreRank"},
	"13_ALLINONE.js":                    {"loadPlatformList"},
	"14_全能电影榜.js":                       {"loadGeneralMovies", "loadYearlyBestMovies", "loadGenreMovies"},
	"15_即映_热映.js":                       {"loadUpcoming"},
	"16_今天看什么.js":                       {"loadHistoryToday"},
	"17_variety_hub_ultimate_v4_fix.js": {"loadVarietyUltimate"},
	"22_drama.js":                       {"loadTvCalendar", "loadVarietyCalendar"},
	"25_media_lists.js":                 {"tmdbTopRated", "tmdbDiscoverByNetwork", "tmdbCompanies", "tmdbUpcomingMovies"},
}

func loadRegistry() {
	registry.Do(func() {
		body, err := assets.ReadFile("embedded/modules.json")
		var modules []Module
		if err != nil || json.Unmarshal(body, &modules) != nil || len(modules) != 31 {
			registry.err = errors.New("registry_invalid")
			return
		}
		for _, m := range modules {
			m.FunctionStates = map[string]FunctionState{}
			m.Status, m.Reason = "embedded_only", "metadata_function_not_supported"
			source, err := assets.ReadFile("embedded/modules/" + m.File)
			if err != nil {
				registry.err = errors.New("module_asset_missing")
				return
			}
			m.Embedded, m.Bytes = true, len(source)
			// The handoff index incorrectly calls these encrypted assets plain JS.
			// Identify only the format marker; do not parse or decrypt the envelope.
			if bytes.HasPrefix(bytes.TrimSpace(source), []byte("REXENC")) {
				m.Encrypted = true
				m.Status, m.Reason = "protected_source", "protected_module_requires_authorized_plaintext"
				registry.entries = append(registry.entries, registryEntry{module: m})
				continue
			}
			script, err := moejs.CompileScript(m.File, string(source)+"\n; typeof WidgetMetadata === 'object' ? WidgetMetadata : null;")
			if err != nil {
				m.Status, m.Reason = "compile_failed", "module_compile_failed"
				registry.entries = append(registry.entries, registryEntry{module: m})
				continue
			}
			m.Compiled = true
			callable := map[string]bool{}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			s, err := newSession(ctx, Config{}, false)
			if err == nil {
				var raw json.RawMessage
				err = s.runScript(script, &raw)
				if err == nil && string(raw) != "null" && len(raw) != 0 {
					var meta struct {
						ID      string `json:"id"`
						Modules []struct {
							FunctionName string `json:"functionName"`
						} `json:"modules"`
					}
					if json.Unmarshal(raw, &meta) == nil && meta.ID != "" {
						m.MetadataValid, m.Metadata = true, raw
						for _, f := range meta.Modules {
							if validFunction(f.FunctionName) && !slices.Contains(m.Functions, f.FunctionName) {
								m.Functions = append(m.Functions, f.FunctionName)
							}
							if validFunction(f.FunctionName) {
								check, e := moejs.CompileScript("rex-entry-check", "typeof "+f.FunctionName+" === 'function'")
								var exists bool
								if e == nil && s.runScript(check, &exists) == nil {
									callable[f.FunctionName] = exists
								}
							}
						}
					}
				}
				s.close()
			}
			cancel()
			if !m.MetadataValid {
				m.Status, m.Reason = "metadata_unavailable", "module_metadata_unavailable"
			}
			for _, f := range m.Functions {
				state := FunctionState{Reason: "not_metadata_or_not_verified"}
				if m.MetadataValid && callable[f] && slices.Contains(metadataFunctions[m.File], f) {
					state = FunctionState{Executable: true, Verified: true, Verification: "offline_fixture"}
					m.Executable, m.Status, m.Reason = true, "metadata_ready", ""
				}
				m.FunctionStates[f] = state
			}
			registry.entries = append(registry.entries, registryEntry{module: m, script: script})
		}
	})
}

// Modules returns detached descriptors; callers cannot mutate runtime policy.
func (r *Runtime) Modules() []Module {
	loadRegistry()
	mods := make([]Module, 0, len(registry.entries))
	for _, e := range registry.entries {
		mods = append(mods, e.module)
	}
	b, _ := json.Marshal(mods)
	var result []Module
	_ = json.Unmarshal(b, &result)
	return result
}

func moduleDefaults(m Module, function string) map[string]any {
	type parameter struct {
		Name      string `json:"name"`
		Value     any    `json:"value"`
		Type      string `json:"type"`
		StartPage any    `json:"startPage"`
	}
	var meta struct {
		GlobalParams []parameter `json:"globalParams"`
		Modules      []struct {
			FunctionName string      `json:"functionName"`
			Params       []parameter `json:"params"`
		} `json:"modules"`
	}
	out := map[string]any{}
	if json.Unmarshal(m.Metadata, &meta) != nil {
		return out
	}
	merge := func(params []parameter) {
		for _, p := range params {
			if p.Name == "" {
				continue
			}
			if p.Value != nil {
				out[p.Name] = p.Value
			} else if p.Type == "page" {
				out[p.Name] = 1
				if p.StartPage != nil {
					out[p.Name] = p.StartPage
				}
			}
		}
	}
	merge(meta.GlobalParams)
	for _, entry := range meta.Modules {
		if entry.FunctionName == function {
			merge(entry.Params)
			break
		}
	}
	return out
}

// Resources retains providers/modules/count and all original module fields.
// It reads only the embedded public snapshot, never an external gateway key.
func (r *Runtime) Resources() ([]byte, error) {
	loadRegistry()
	if registry.err != nil {
		return nil, registry.err
	}
	b, err := assets.ReadFile("embedded/resources.json")
	if err != nil {
		return nil, errors.New("registry_invalid")
	}
	var doc map[string]any
	if json.Unmarshal(b, &doc) != nil {
		return nil, errors.New("registry_invalid")
	}
	doc["modules"], doc["count"], doc["runtime"] = r.Modules(), len(registry.entries), "embedded-go"
	doc["policy"] = map[string]any{"source": "user-provided public module snapshot", "execution": "reviewed metadata functions only", "network": "public metadata allowlist", "externalGateway": "unchanged; separate authenticated source"}
	return json.Marshal(doc)
}
