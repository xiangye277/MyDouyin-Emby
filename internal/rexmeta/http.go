package rexmeta

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	tmdbBase  = "https://api.themoviedb.org/3"
	traktBase = "https://api.trakt.tv"
	rtBase    = "https://www.rottentomatoes.com"
	// Match the desktop HTML representation used by the supplied gateway.
	userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
)

func sourceError(source, code string) error { return errors.New(source + "_" + code) }

func requestError(ctx context.Context, source string, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return sourceError(source, "timeout")
	}
	if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		return sourceError(source, "canceled")
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return sourceError(source, "timeout")
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return sourceError(source, "dns_failed")
	}
	var certificate *tls.CertificateVerificationError
	var authority x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	if errors.As(err, &certificate) || errors.As(err, &authority) || errors.As(err, &invalid) {
		return sourceError(source, "tls_failed")
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return sourceError(source, "connect_failed")
	}
	// Transport errors frequently contain the complete URL (including
	// api_key) or arbitrary server text. Never include/wrap the original.
	return sourceError(source, "request_failed")
}

// Only exact, known codes cross the delegate boundary. Do not use substring
// matching: a transport URL or JavaScript stack can contain a plausible code.
func safeTMDBError(code string) bool {
	switch code {
	case "tmdb_not_configured", "tmdb_timeout", "tmdb_canceled", "tmdb_response_too_large", "tmdb_redirect_blocked", "tmdb_invalid_json", "tmdb_request_failed", "tmdb_invalid_base", "tmdb_invalid_path", "tmdb_invalid_params", "tmdb_origin_blocked", "tmdb_dns_failed", "tmdb_connect_failed", "tmdb_tls_failed", "tmdb_identity_mismatch", "tmdb_auth_override_blocked", "tmdb_unsupported_encoding":
		return true
	}
	if len(code) == len("tmdb_http_")+3 && strings.HasPrefix(code, "tmdb_http_") {
		n, err := strconv.Atoi(strings.TrimPrefix(code, "tmdb_http_"))
		return err == nil && n >= 100 && n <= 599
	}
	return false
}

func (c *Client) get(ctx context.Context, source, target string, headers http.Header) ([]byte, error) {
	ctx, cancel := c.boundedContext(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, sourceError(source, "invalid_request")
	}
	req.Header = headers.Clone()
	req.Header.Set("User-Agent", userAgent)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, requestError(ctx, source, err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return nil, sourceError(source, "redirect_blocked")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, sourceError(source, "http_"+strconv.Itoa(res.StatusCode))
	}
	// The default transport decompresses gzip before Body is read. Also
	// handle injected transports with DisableCompression, so the limit
	// always applies to decoded bytes, not a small compressed payload.
	var reader io.Reader = res.Body
	encoding := strings.ToLower(strings.TrimSpace(res.Header.Get("Content-Encoding")))
	if !res.Uncompressed && encoding != "" && encoding != "identity" {
		if encoding != "gzip" {
			return nil, sourceError(source, "unsupported_encoding")
		}
		gz, err := gzip.NewReader(res.Body)
		if err != nil {
			return nil, requestError(ctx, source, err)
		}
		defer gz.Close()
		reader = gz
	}
	body, err := io.ReadAll(io.LimitReader(reader, c.maxBody+1))
	if err != nil {
		return nil, requestError(ctx, source, err)
	}
	if ctx.Err() != nil {
		return nil, requestError(ctx, source, ctx.Err())
	}
	if int64(len(body)) > c.maxBody {
		return nil, sourceError(source, "response_too_large")
	}
	return body, nil
}

func (c *Client) getJSON(ctx context.Context, source, target string, headers http.Header, out any) error {
	body, err := c.get(ctx, source, target, headers)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return sourceError(source, "invalid_json")
	}
	return nil
}

// TMDBGet is a read-only native bridge for Widget.tmdb.get. path is relative
// to TMDB v3 (for example /movie/popular). Values are ordinary decoded JSON,
// including float64 numbers, ready to pass to an embedded JavaScript VM.
// Callers must pass query parameters separately; auth overrides are rejected.
func (c *Client) TMDBGet(ctx context.Context, path string, params map[string]any) (any, error) {
	var out any
	if err := c.tmdbJSON(ctx, path, params, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) tmdbJSON(ctx context.Context, path string, params map[string]any, out any) error {
	if c.tmdbFetch == nil && c.tmdbKey == "" {
		return ErrTMDBNotConfigured
	}
	path, err := tmdbPath(path)
	if err != nil {
		return err
	}
	if len(params) > 64 {
		return sourceError("tmdb", "invalid_params")
	}
	q := url.Values{"language": {"zh-CN"}}
	for k, v := range params {
		if len(k) == 0 || len(k) > 100 || strings.ContainsAny(k, "\r\n") {
			return sourceError("tmdb", "invalid_params")
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "api_key", "access_token", "authorization":
			return sourceError("tmdb", "auth_override_blocked")
		}
		if v == nil {
			continue
		}
		s, ok := queryValue(v)
		if !ok || len(s) > 4096 {
			return sourceError("tmdb", "invalid_params")
		}
		q.Set(k, s)
	}
	if c.tmdbFetch != nil {
		return c.delegatedTMDB(ctx, path, q, out)
	}
	h := http.Header{"Accept": {"application/json"}}
	key := c.tmdbKey
	if strings.HasPrefix(strings.ToLower(key), "bearer ") {
		h.Set("Authorization", "Bearer "+strings.TrimSpace(key[7:]))
	} else if strings.HasPrefix(key, "eyJ") && strings.Contains(key, ".") {
		h.Set("Authorization", "Bearer "+key)
	} else {
		q.Set("api_key", key)
	}
	return c.getJSON(ctx, "tmdb", tmdbBase+path+"?"+q.Encode(), h, out)
}

func (c *Client) delegatedTMDB(ctx context.Context, path string, q url.Values, out any) error {
	ctx, cancel := c.boundedContext(ctx)
	defer cancel()
	if ctx.Err() != nil {
		return requestError(ctx, "tmdb", ctx.Err())
	}
	params := make(map[string]any, len(q))
	for k := range q {
		params[k] = q.Get(k)
	}
	data, err := c.tmdbFetch(ctx, path, params)
	if ctx.Err() != nil {
		return requestError(ctx, "tmdb", ctx.Err())
	}
	if err != nil {
		if errors.Is(err, ErrTMDBNotConfigured) || err.Error() == ErrTMDBNotConfigured.Error() {
			return ErrTMDBNotConfigured
		}
		// Preserve only known safe native codes. A host/plugin error can
		// otherwise contain its authorized URL or a response body.
		if safeTMDBError(err.Error()) {
			return errors.New(err.Error())
		}
		return requestError(ctx, "tmdb", err)
	}
	// The trusted bridge must limit its network body before decoding. This
	// second bound prevents an oversized callback result entering our model.
	body, err := json.Marshal(data)
	if err != nil {
		return sourceError("tmdb", "invalid_json")
	}
	if int64(len(body)) > c.maxBody {
		return sourceError("tmdb", "response_too_large")
	}
	if err := json.Unmarshal(body, out); err != nil {
		return sourceError("tmdb", "invalid_json")
	}
	if ctx.Err() != nil {
		return requestError(ctx, "tmdb", ctx.Err())
	}
	return nil
}

func tmdbPath(path string) (string, error) {
	if len(path) == 0 || len(path) > 1024 {
		return "", sourceError("tmdb", "invalid_path")
	}
	if path[0] != '/' {
		path = "/" + path
	}
	for _, part := range strings.Split(path[1:], "/") {
		if part == "" || part == "." || part == ".." {
			return "", sourceError("tmdb", "invalid_path")
		}
		for _, ch := range part {
			if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_' || ch == '.') {
				return "", sourceError("tmdb", "invalid_path")
			}
		}
	}
	return path, nil
}

func queryValue(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), !math.IsNaN(x) && !math.IsInf(x, 0)
	case float32:
		return queryValue(float64(x))
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(x), true
	case json.Number:
		f, err := x.Float64()
		return string(x), err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case []string:
		if len(x) > 100 {
			return "", false
		}
		return strings.Join(x, ","), true
	case []any:
		if len(x) > 100 {
			return "", false
		}
		parts := make([]string, 0, len(x))
		for _, e := range x {
			// Nested containers are not TMDB query primitives.
			switch e.(type) {
			case []any, []string:
				return "", false
			}
			s, ok := queryValue(e)
			if !ok {
				return "", false
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, ","), true
	default:
		return "", false
	}
}
