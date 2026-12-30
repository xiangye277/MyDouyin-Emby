package rex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/eventloop"
	"github.com/MoeForge/moejs/webapi"
)

const (
	maxParamsBytes = 256 << 10
	maxBodyBytes   = 4 << 20
	maxOutputBytes = 2 << 20
	maxTotalBytes  = 16 << 20
	maxRequests    = 64
	maxMemoryBytes = 64 << 20
	maxRunTime     = 30 * time.Second
	maxRequestTime = 12 * time.Second
)

// Config contains host-owned dependencies. TMDBGet must honor ctx and may
// contain credentials; it is never exposed as an object or value to scripts.
// HTTPClient is trusted dependency injection, not a script-controlled proxy.
// Optional limits may lower, but cannot raise, the production ceilings.
type Config struct {
	TMDBGet          func(context.Context, string, map[string]any) (any, error)
	HTTPClient       *http.Client
	Timeout          time.Duration
	MemoryLimit      int64
	MaxResponseBytes int64
}

type Runtime struct{ cfg Config }

func New(cfg Config) *Runtime { return &Runtime{cfg: normalizedConfig(cfg)} }

func normalizedConfig(c Config) Config {
	if c.Timeout <= 0 || c.Timeout > maxRunTime {
		c.Timeout = maxRunTime
	}
	if c.MemoryLimit <= 0 || c.MemoryLimit > maxMemoryBytes {
		c.MemoryLimit = maxMemoryBytes
	}
	if c.MaxResponseBytes <= 0 || c.MaxResponseBytes > maxBodyBytes {
		c.MaxResponseBytes = maxBodyBytes
	}
	return c
}

var functionPattern = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)
var runtimeSlots = make(chan struct{}, 4)

func validFunction(name string) bool { return len(name) <= 128 && functionPattern.MatchString(name) }

type runResponse struct {
	Module   string          `json:"module"`
	Function string          `json:"function"`
	Params   map[string]any  `json:"params"`
	Result   json.RawMessage `json:"result"`
	Warnings map[string]int  `json:"warnings,omitempty"`
	Runtime  string          `json:"runtime"`
}

// Run executes only an embedded module's approved metadata entry point.
func (r *Runtime) Run(ctx context.Context, module, function string, params map[string]any) ([]byte, error) {
	if r == nil {
		return nil, errors.New("runtime_unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil, errors.New("module_cancelled")
	}
	if !validFunction(function) {
		return nil, errors.New("invalid_function")
	}
	loadRegistry()
	if registry.err != nil {
		return nil, registry.err
	}
	var entry *registryEntry
	for i := range registry.entries {
		if registry.entries[i].module.File == module {
			entry = &registry.entries[i]
			break
		}
	}
	if entry == nil {
		return nil, errors.New("module_not_embedded")
	}
	if entry.module.Encrypted {
		return nil, errors.New("protected_module_requires_authorized_plaintext")
	}
	state, exists := entry.module.FunctionStates[function]
	if !exists {
		return nil, errors.New("function_not_declared")
	}
	if !state.Executable {
		return nil, errors.New("function_not_supported: " + state.Reason)
	}
	if params == nil {
		params = map[string]any{}
	}
	encoded, err := json.Marshal(params)
	if err != nil || len(encoded) > maxParamsBytes {
		return nil, errors.New("params_limit_or_invalid")
	}
	var copied map[string]any
	if json.Unmarshal(encoded, &copied) != nil {
		return nil, errors.New("params_invalid")
	}
	// Widget hosts normally apply the declared parameter defaults before a
	// call. Keep caller overrides and return the effective (redacted) params.
	for k, v := range moduleDefaults(entry.module, function) {
		if _, present := copied[k]; !present {
			copied[k] = v
		}
	}
	encoded, err = json.Marshal(copied)
	if err != nil || len(encoded) > maxParamsBytes {
		return nil, errors.New("params_limit_or_invalid")
	}
	callCtx, cancel := context.WithTimeout(ctx, r.cfg.Timeout)
	defer cancel()
	select {
	case runtimeSlots <- struct{}{}:
		defer func() { <-runtimeSlots }()
	case <-callCtx.Done():
		return nil, safeRuntimeError(callCtx, callCtx.Err())
	}
	s, err := newSession(callCtx, r.cfg, true)
	if err != nil {
		return nil, safeRuntimeError(callCtx, err)
	}
	defer s.close()
	if err = s.runScript(entry.script, nil); err != nil {
		return nil, safeRuntimeError(callCtx, err)
	}
	fnScript, err := moejs.CompileScript("rex-entry", "("+function+")")
	if err != nil {
		return nil, errors.New("invalid_function")
	}
	var out json.RawMessage
	err = s.evaluate(func(rt *moejs.Runtime) (moejs.Value, error) {
		fn, err := rt.RunScript(fnScript)
		if err != nil {
			return moejs.Undefined(), err
		}
		arg, err := rt.ParseJSON(encoded)
		if err != nil {
			return moejs.Undefined(), err
		}
		return rt.CallFunction(fn, moejs.Undefined(), arg)
	}, &out)
	warnings := s.warnings()
	if err != nil {
		if callCtx.Err() == nil && len(warnings) > 0 {
			return nil, errors.New(firstWarning(warnings))
		}
		return nil, safeRuntimeError(callCtx, err)
	}
	if len(out) == 0 {
		out = json.RawMessage("null")
	}
	if noMetadataResult(out) && len(warnings) > 0 {
		return nil, errors.New(firstWarning(warnings))
	}
	body, err := json.Marshal(runResponse{module, function, redactParams(copied), out, warnings, "embedded-go"})
	if err != nil || len(body) > maxOutputBytes {
		return nil, errors.New("output_limit")
	}
	return body, nil
}

func emptyJSON(b []byte) bool {
	switch string(bytes.TrimSpace(b)) {
	case "null", "[]", "{}", `""`:
		return true
	}
	return false
}

// Modules often swallow a host failure and return a text error card. This is
// not a successful metadata result and must not hide missing credentials.
func noMetadataResult(b []byte) bool {
	if emptyJSON(b) {
		return true
	}
	var rows []map[string]any
	if json.Unmarshal(b, &rows) == nil {
		for _, row := range rows {
			if row["type"] != "text" {
				return false
			}
		}
		return true
	}
	return false
}

func redactParams(p map[string]any) map[string]any {
	for k, v := range p {
		n := strings.ToLower(k)
		if strings.Contains(n, "token") || strings.Contains(n, "secret") || strings.Contains(n, "password") || strings.Contains(n, "cookie") || strings.Contains(n, "clientid") || strings.HasSuffix(n, "key") || strings.Contains(n, "authorization") {
			p[k] = "[redacted]"
			continue
		}
		p[k] = redactValue(v)
	}
	return p
}

func redactValue(v any) any {
	switch value := v.(type) {
	case map[string]any:
		return redactParams(value)
	case []any:
		for i, item := range value {
			value[i] = redactValue(item)
		}
		return value
	default:
		return value
	}
}

func safeRuntimeError(ctx context.Context, err error) error {
	if errors.Is(err, moejs.ErrMemoryLimit) {
		return errors.New("module_memory_limit")
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("module_timeout")
	}
	if ctx.Err() != nil {
		return errors.New("module_cancelled")
	}
	return errors.New("module_execution_failed")
}

func firstWarning(w map[string]int) string {
	for _, code := range []string{"tmdb_not_configured", "metadata_network_blocked", "metadata_response_limit", "metadata_request_limit", "metadata_timeout", "metadata_request_failed", "tmdb_request_failed"} {
		if w[code] > 0 {
			return code
		}
	}
	return "metadata_request_failed"
}

var support struct {
	sync.Once
	shim, html *moejs.Script
	err        error
}

func loadSupport() {
	support.Do(func() {
		b, e := assets.ReadFile("shim.js")
		if e != nil {
			support.err = e
			return
		}
		support.shim, support.err = moejs.CompileScript("rex-shim", string(b))
		if support.err != nil {
			return
		}
		b, e = assets.ReadFile("vendor/cheerio.bundle.js")
		if e != nil {
			support.err = e
			return
		}
		support.html, support.err = moejs.CompileScript("rex-html", string(b))
	})
}

type session struct {
	rt            *moejs.Runtime
	loop          *eventloop.Loop
	api           *webapi.API
	ctx           context.Context
	cancel        context.CancelFunc
	cfg           Config
	client        *http.Client
	network       bool
	stop          func() bool
	stopped       chan struct{}
	wg            sync.WaitGroup
	sem           chan struct{}
	requests      atomic.Int64
	responseBytes atomic.Int64
	mu            sync.Mutex
	diagnostics   map[string]int
}

func newSession(parent context.Context, cfg Config, network bool) (*session, error) {
	loadSupport()
	if support.err != nil {
		return nil, support.err
	}
	ctx, cancel := context.WithCancel(parent)
	s := &session{ctx: ctx, cancel: cancel, cfg: normalizedConfig(cfg), network: network, sem: make(chan struct{}, 4), diagnostics: map[string]int{}, stopped: make(chan struct{})}
	s.rt = moejs.NewRuntime(moejs.Options{MemoryLimit: s.cfg.MemoryLimit, DisableDynamicCode: true})
	var err error
	s.loop, err = eventloop.New(s.rt, eventloop.Options{})
	if err != nil {
		cancel()
		return nil, err
	}
	// Install URL/Abort/etc, but never grant raw fetch network access. All
	// Widget networking passes the native metadata-only policy below.
	s.api, err = webapi.Install(s.loop, webapi.Options{Context: ctx})
	if err != nil {
		s.loop.Terminate()
		cancel()
		return nil, err
	}
	s.client = restrictedClient(cfg.HTTPClient)
	s.stop = context.AfterFunc(ctx, func() { s.loop.Interrupt(ctx.Err()); close(s.stopped) })
	err = s.rt.SetGlobal("__rexHost", map[string]any{"http": moejs.NativeFunc(s.httpNative), "tmdb": moejs.NativeFunc(s.tmdbNative)})
	if err == nil && network {
		err = s.runScript(support.html, nil)
	}
	if err == nil {
		err = s.runScript(support.shim, nil)
	}
	if err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

func (s *session) close() {
	s.cancel()
	if !s.stop() {
		<-s.stopped
	}
	s.api.Close()
	s.loop.Terminate()
	s.wg.Wait()
	s.client.CloseIdleConnections()
	s.rt.ClearInterrupt()
	s.rt.ReleaseCallData()
}

func (s *session) runScript(script *moejs.Script, out any) error {
	return s.evaluate(func(rt *moejs.Runtime) (moejs.Value, error) { return rt.RunScript(script) }, out)
}

func (s *session) evaluate(fn func(*moejs.Runtime) (moejs.Value, error), out any) error {
	var result moejs.Value
	remove := s.rt.AddLiveRoots(func(add func(moejs.Value)) { add(result) })
	defer remove()
	err := s.loop.Run(func(rt *moejs.Runtime) error { var e error; result, e = fn(rt); return e })
	if err != nil {
		return err
	}
	if state, value, isPromise := moejs.PromiseResult(result); isPromise {
		if state != moejs.PromiseFulfilled {
			return errors.New("module_promise_failed")
		}
		result = value
	}
	if out != nil {
		return s.rt.UnmarshalWith(result, out, moejs.DecodeOptions{MaxBytes: maxOutputBytes, MaxNodes: 100000})
	}
	return nil
}

func (s *session) warn(code string) { s.mu.Lock(); s.diagnostics[code]++; s.mu.Unlock() }
func (s *session) warnings() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]int{}
	for k, v := range s.diagnostics {
		out[k] = v
	}
	return out
}

func (s *session) async(work func(context.Context) (any, error)) (moejs.Value, error) {
	if !s.network {
		return moejs.Undefined(), errors.New("network_disabled_during_metadata_load")
	}
	if s.requests.Add(1) > maxRequests {
		s.warn("metadata_request_limit")
		return moejs.Undefined(), errors.New("metadata_request_limit")
	}
	p, settle := s.loop.NewPromise()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ctx, cancel := context.WithTimeout(s.ctx, maxRequestTime)
		defer cancel()
		var value any
		var err error
		select {
		case s.sem <- struct{}{}:
			value, err = runHostWork(ctx, work)
			<-s.sem
		case <-ctx.Done():
			err = errors.New("metadata_timeout")
		}
		if err != nil {
			s.warn(err.Error())
		}
		settle(func(rt *moejs.Runtime) (moejs.Value, error) {
			if err != nil {
				return moejs.Undefined(), err
			}
			return rt.FromGo(value)
		})
	}()
	return p, nil
}

func runHostWork(ctx context.Context, work func(context.Context) (any, error)) (value any, err error) {
	defer func() {
		if recover() != nil {
			value = nil
			err = errors.New("metadata_request_failed")
		}
	}()
	return work(ctx)
}

func (s *session) tmdbNative(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	path := moejs.Arg(args, 0).String()
	var params map[string]any
	if err := s.rt.UnmarshalWith(moejs.Arg(args, 1), &params, moejs.DecodeOptions{MaxBytes: maxParamsBytes, MaxNodes: 10000}); err != nil {
		return moejs.Undefined(), errors.New("params_invalid")
	}
	if !validTMDBPath(path) {
		s.warn("metadata_network_blocked")
		return moejs.Undefined(), errors.New("metadata_network_blocked")
	}
	for k := range params {
		if strings.EqualFold(k, "api_key") || strings.EqualFold(k, "access_token") {
			s.warn("metadata_network_blocked")
			return moejs.Undefined(), errors.New("metadata_network_blocked")
		}
	}
	return s.async(func(ctx context.Context) (any, error) {
		if s.cfg.TMDBGet == nil {
			return nil, errors.New("tmdb_not_configured")
		}
		out, err := s.cfg.TMDBGet(ctx, path, params)
		if err != nil {
			if err.Error() == "tmdb_not_configured" {
				return nil, errors.New("tmdb_not_configured")
			}
			if ctx.Err() != nil {
				return nil, errors.New("metadata_timeout")
			}
			return nil, errors.New("tmdb_request_failed")
		}
		body, err := json.Marshal(out)
		if err != nil {
			return nil, errors.New("tmdb_invalid_response")
		}
		if int64(len(body)) > s.cfg.MaxResponseBytes || s.responseBytes.Add(int64(len(body))) > maxTotalBytes {
			return nil, errors.New("metadata_response_limit")
		}
		var copied any
		if json.Unmarshal(body, &copied) != nil {
			return nil, errors.New("tmdb_invalid_response")
		}
		return copied, nil
	})
}
