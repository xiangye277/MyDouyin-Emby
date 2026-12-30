package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/MoeForge/moejs"
)

// TMDBMetadataProvider is an optional metadata capability. Authentication stays
// inside the plugin; callers supply a relative TMDB v3 path and query parameters,
// never credentials or an upstream URL. Plugins without the hook return
// ErrUnsupported and need not implement this interface themselves.
type TMDBMetadataProvider interface {
	RequestTMDB(context.Context, string, map[string]any) (json.RawMessage, error)
}

// ErrTMDBNotConfigured means no TMDB credential is configured in the plugin.
var ErrTMDBNotConfigured = errors.New("tmdb_not_configured")

var (
	errTMDBInvalidPath   = errors.New("tmdb_invalid_path")
	errTMDBInvalidParams = errors.New("tmdb_invalid_params")
	errTMDBRequestFailed = errors.New("tmdb_request_failed")
	errTMDBResponseLarge = errors.New("tmdb_response_too_large")
	errTMDBInvalidJSON   = errors.New("tmdb_invalid_json")
	tmdbRelativePath     = regexp.MustCompile(`^/[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*$`)
	tmdbHTTPErrorCode    = regexp.MustCompile(`^tmdb_http_[1-5][0-9]{2}$`)
)

const maxTMDBMetadataBytes = 2 << 20

var _ TMDBMetadataProvider = (*scriptInstance)(nil)

func (s *scriptInstance) RequestTMDB(ctx context.Context, path string, params map[string]any) (json.RawMessage, error) {
	if s == nil || s.compiled == nil || s.compiled.entry == nil {
		return nil, ErrUnsupported
	}
	// Resolve only this optional export, using the same resolution and call path
	// as the built-in hooks. No required hook or manifest capability is added.
	hook := resolveOneHook(s.compiled.entry, "requestTMDB")
	if !hook.ok {
		return nil, ErrUnsupported
	}
	if len(path) > 2048 || !tmdbRelativePath.MatchString(path) {
		return nil, errTMDBInvalidPath
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if params == nil {
		params = map[string]any{}
	}
	var out json.RawMessage
	err := s.callHook(ctx, hook, func(rt *moejs.Runtime) ([]moejs.Value, error) {
		query, err := rt.FromGo(params)
		if err != nil {
			return nil, errTMDBInvalidParams
		}
		return []moejs.Value{moejs.String(path), query}, nil
	}, &out)
	if err != nil {
		// Do not let JavaScript stacks, transport URLs, response text, or custom
		// context causes cross the bridge. Preserve only stable public outcomes.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, ErrUnsupported) {
			return nil, ErrUnsupported
		}
		if errors.Is(err, context.Canceled) {
			return nil, context.Canceled
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, context.DeadlineExceeded
		}
		// The script runtime adds an Error prefix and stack. Match only the
		// complete first-line code, never a code embedded in arbitrary text.
		code := strings.TrimPrefix(strings.TrimSpace(strings.SplitN(err.Error(), "\n", 2)[0]), "Error: ")
		for _, stable := range []error{ErrTMDBNotConfigured, errTMDBInvalidPath, errTMDBInvalidParams, errTMDBResponseLarge, errTMDBInvalidJSON} {
			if code == stable.Error() {
				return nil, stable
			}
		}
		switch code {
		case "tmdb_invalid_base", "tmdb_timeout", "tmdb_canceled", "tmdb_redirect_blocked", "tmdb_origin_blocked":
			return nil, errors.New(code)
		}
		if tmdbHTTPErrorCode.MatchString(code) {
			return nil, errors.New(code)
		}
		return nil, errTMDBRequestFailed
	}
	if len(out) > maxTMDBMetadataBytes {
		return nil, errTMDBResponseLarge
	}
	if len(out) == 0 || !json.Valid(out) || (out[0] != '{' && out[0] != '[') {
		return nil, errTMDBInvalidJSON
	}
	return out, nil
}
