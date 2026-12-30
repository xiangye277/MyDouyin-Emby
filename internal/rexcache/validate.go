package rexcache

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	secretAssignment = regexp.MustCompile(`(?i)(?:api[_-]?key|(?:access|refresh|auth)[_-]?token|token|authorization|password|passwd|credential|cookie|session[_-]?id|x-emby-token)\s*[:=]`)
	authValue        = regexp.MustCompile(`(?i)(?:^|[\s"';])(?:bearer|basic)\s+\S+`)
	jwtValue         = regexp.MustCompile(`(?:^|[^a-zA-Z0-9_-])eyJ[a-zA-Z0-9_-]{8,}\.[a-zA-Z0-9_-]+\.[a-zA-Z0-9_-]+`)
	localPath        = regexp.MustCompile(`(?i)(?:(?:^|[\s"'(])[a-z]:[\\/]|\\\\|(?:^|\s)/(?:users|home|storage|sdcard|private|data)/)`)
	privateAddress   = regexp.MustCompile(`(?i)(?:^|[\s/])(?:localhost|(?:\d{1,3}\.){3}\d{1,3}|\[::1\])(?::\d+)?(?:[/\s]|$)`)
)

func sensitiveKeyText(s string) bool {
	lower := strings.ToLower(s)
	for _, marker := range []string{"api_key", "apikey", "access_token", "refresh_token", "authorization", "password", "credential", "x-emby-token", "account_states"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func safeField(s string) bool {
	if s == "" || len(s) > 256 || !utf8.ValidString(s) {
		return false
	}
	var b strings.Builder
	for _, c := range s {
		if unicode.IsControl(c) {
			return false
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	n := b.String()
	for _, marker := range []string{"token", "password", "passwd", "credential", "authorization", "cookie", "secret", "apikey"} {
		if strings.Contains(n, marker) {
			return false
		}
	}
	switch n {
	case "auth", "authentication", "account", "accounts", "accountstates", "username", "userid", "profileid", "sessionid", "deviceid", "headers", "requestheaders", "privateurl", "embyurl", "serverurl", "baseurl", "streamurl", "playbackurl":
		return false
	}
	return true
}

func safeString(s string) bool {
	if len(s) > 64<<10 || !utf8.ValidString(s) {
		return false
	}
	for i := 0; i < 3; i++ {
		if !utf8.ValidString(s) {
			return false
		}
		for _, c := range s {
			if unicode.IsControl(c) && c != '\n' && c != '\r' && c != '\t' || c >= 0x202a && c <= 0x202e || c >= 0x2066 && c <= 0x2069 {
				return false
			}
		}
		if secretAssignment.MatchString(s) || authValue.MatchString(s) || jwtValue.MatchString(s) || localPath.MatchString(s) || privateAddress.MatchString(s) {
			return false
		}
		trimmed := strings.TrimSpace(s)
		if strings.Contains(s, "://") || strings.HasPrefix(trimmed, "//") {
			if trimmed != s || !publicURL(s) {
				return false
			}
		}
		lower := strings.ToLower(trimmed)
		for _, scheme := range []string{"data:", "file:", "javascript:", "smb:", "emby:"} {
			if strings.HasPrefix(lower, scheme) {
				return false
			}
		}
		decoded, err := url.QueryUnescape(s)
		if err != nil || decoded == s {
			break
		}
		if i == 2 {
			return false
		}
		s = decoded
	}
	return true
}

func publicURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" || u.RawPath != "" || u.Opaque != "" || u.ForceQuery {
		return false
	}
	if strings.Contains(u.Path, "..") || strings.ContainsAny(u.Path, "\\\x00") {
		return false
	}
	switch u.Host {
	case "images.trakt.tv", "walter-r2.trakt.tv", "media.trakt.tv", "cdn.myanimelist.net", "lain.bgm.tv":
		if len(raw) > 2048 || u.RawQuery != "" || !strings.HasPrefix(u.Path, "/") || strings.Contains(u.Path, "//") {
			return false
		}
		switch strings.ToLower(path.Ext(u.Path)) {
		case ".jpg", ".jpeg", ".png", ".webp":
		default:
			return false
		}
	case "image.tmdb.org", "media.themoviedb.org":
		if u.RawQuery != "" || !strings.HasPrefix(u.Path, "/t/p/") {
			return false
		}
	case "www.themoviedb.org", "themoviedb.org":
		if !strings.HasPrefix(u.Path, "/movie/") && !strings.HasPrefix(u.Path, "/tv/") {
			return false
		}
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil || len(q) > 1 {
			return false
		}
		for k, values := range q {
			if k != "locale" || len(values) != 1 || len(values[0]) != 2 || values[0][0] < 'A' || values[0][0] > 'Z' || values[0][1] < 'A' || values[0][1] > 'Z' {
				return false
			}
		}
	case "www.rottentomatoes.com", "rottentomatoes.com":
		if u.RawQuery != "" || !strings.HasPrefix(u.Path, "/m/") && !strings.HasPrefix(u.Path, "/tv/") {
			return false
		}
	case "trakt.tv":
		if u.RawQuery != "" || !strings.HasPrefix(u.Path, "/movies/") && !strings.HasPrefix(u.Path, "/shows/") {
			return false
		}
	default:
		return false
	}
	for _, c := range u.Path {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("/_.-", c)) {
			return false
		}
	}
	return true
}

// Token-based decoding rejects duplicate properties rather than allowing a
// harmless last value to conceal an earlier credential-bearing value on disk.
// The envelope uses the structural checks; its payload also uses string checks.
func validJSON(raw []byte, public bool) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	nodes := 0
	var walk func(int) bool
	walk = func(depth int) bool {
		nodes++
		if depth > 24 || nodes > 50000 {
			return false
		}
		t, err := d.Token()
		if err != nil {
			return false
		}
		switch v := t.(type) {
		case json.Delim:
			switch v {
			case '{':
				seen := map[string]bool{}
				for d.More() {
					k, err := d.Token()
					if err != nil {
						return false
					}
					key, ok := k.(string)
					if !ok || seen[key] || public && (!safeField(key) || !safeString(key)) {
						return false
					}
					seen[key] = true
					if !walk(depth + 1) {
						return false
					}
				}
				end, err := d.Token()
				return err == nil && end == json.Delim('}')
			case '[':
				for d.More() {
					if !walk(depth + 1) {
						return false
					}
				}
				end, err := d.Token()
				return err == nil && end == json.Delim(']')
			default:
				return false
			}
		case string:
			return !public || safeString(v)
		case nil, bool, json.Number:
			return true
		default:
			return false
		}
	}
	if !walk(0) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}
