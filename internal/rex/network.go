package rex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/MoeForge/moejs"
)

var metadataPaths = map[string][]string{
	"api.trakt.tv":               {"/movies/", "/shows/", "/calendars/all/", "/search/tmdb/"},
	"www.rottentomatoes.com":     {"/browse/", "/m/", "/tv/"},
	"api.jikan.moe":              {"/v4/top/anime", "/v4/seasons/", "/v4/anime"},
	"graphql.anilist.co":         {"/"},
	"api.bgm.tv":                 {"/calendar", "/v0/subjects", "/subject/"},
	"bgm.tv":                     {"/anime/", "/real/", "/subject/", "/calendar", "/tag/"},
	"bangumi.tv":                 {"/anime/", "/real/", "/subject/", "/calendar", "/tag/"},
	"api.bilibili.com":           {"/pgc/web/rank/list"},
	"pianku.api.mgtv.com":        {"/rider/list/pcweb/v3"},
	"movie.douban.com":           {"/j/search_subjects", "/explore", "/subject/"},
	"m.douban.com":               {"/rexxar/api/v2/subject_collection/", "/rexxar/api/v2/subject/recent_hot/", "/rexxar/api/v2/movie/recommend", "/rexxar/api/v2/tv/recommend", "/subject_collection/", "/movie/subject/", "/tv/subject/"},
	"www.douban.com":             {"/doulist/", "/doubanapp/dispatch", "/subject_collection/"},
	"www.imdb.com":               {"/chart/"},
	"flixpatrol.com":             {"/top10/"},
	"widgets-xd.vercel.app":      {"/data/"},
	"raw.githubusercontent.com":  {"/MakkaPakka518/List/"},
	"gist.githubusercontent.com": {"/huangxd-/5ae61c105b417218b9e5bad7073d2f36/raw/"},
	"zjrl-1318856176.cos.accelerate.myqcloud.com": {"/"},
	"unpkg.com": {"/bgmd@"},
}

func allowedMetadataURL(raw, method string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") || strings.Contains(u.Host, "\\") {
		return nil, errors.New("metadata_network_blocked")
	}
	host := strings.ToLower(u.Hostname())
	if host == "api.rexnow.tv" || net.ParseIP(host) != nil || strings.HasSuffix(host, ".") {
		return nil, errors.New("metadata_network_blocked")
	}
	if method != "GET" && !(method == "POST" && host == "graphql.anilist.co") {
		return nil, errors.New("metadata_network_blocked")
	}
	path := u.Path
	if path == "" {
		path = "/"
	}
	if strings.Contains(path, "\\") || strings.Contains(path, "..") || strings.Contains(strings.ToLower(path), "%2e") || strings.Contains(strings.ToLower(path), "%2f") {
		return nil, errors.New("metadata_network_blocked")
	}
	for _, suffix := range []string{".m3u8", ".mpd", ".mp4", ".mkv", ".mp3", ".m4a", ".aac", ".ts", ".flv", ".wav", ".flac"} {
		if strings.HasSuffix(strings.ToLower(path), suffix) {
			return nil, errors.New("metadata_network_blocked")
		}
	}
	for _, prefix := range metadataPaths[host] {
		if path == prefix || strings.HasPrefix(path, prefix) {
			return u, nil
		}
	}
	return nil, errors.New("metadata_network_blocked")
}

func validTMDBPath(path string) bool {
	if path == "" || len(path) > 512 || strings.ContainsAny(path, "?#\\:%") || strings.Contains(path, "..") || strings.HasPrefix(path, "//") {
		return false
	}
	path = strings.TrimPrefix(path, "/")
	for _, prefix := range []string{"movie/", "tv/", "discover/", "search/", "trending/", "genre/", "network/", "company/", "watch/providers/", "find/"} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

var blockedRanges = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001:db8::/32"),
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return false
	}
	for _, prefix := range blockedRanges {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func publicDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "443" {
		return nil, errors.New("metadata_network_blocked")
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("metadata_request_failed")
	}
	for _, ip := range ips {
		if !publicIP(ip) {
			return nil, errors.New("metadata_network_blocked")
		}
	}
	d := net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}
	for _, ip := range ips {
		conn, e := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if e == nil {
			return conn, nil
		}
	}
	return nil, errors.New("metadata_request_failed")
}

func restrictedClient(in *http.Client) *http.Client {
	client := &http.Client{}
	if in != nil {
		*client = *in
	}
	if client.Transport == nil {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.Proxy = nil
		t.DialContext = publicDial
		t.MaxResponseHeaderBytes = 64 << 10
		t.TLSHandshakeTimeout = 8 * time.Second
		t.ResponseHeaderTimeout = maxRequestTime
		client.Transport = t
	}
	client.Jar = nil
	client.Timeout = maxRequestTime
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New("metadata_redirect_blocked") }
	return client
}

type httpInput struct {
	URL       string         `json:"url"`
	Method    string         `json:"method"`
	Headers   map[string]any `json:"headers"`
	Params    map[string]any `json:"params"`
	Body      any            `json:"body"`
	Decodable bool           `json:"decodable"`
}

func (s *session) httpNative(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
	var in httpInput
	if s.rt.UnmarshalWith(moejs.Arg(args, 0), &in, moejs.DecodeOptions{MaxBytes: maxParamsBytes, MaxNodes: 10000}) != nil {
		return moejs.Undefined(), errors.New("params_limit_or_invalid")
	}
	return s.async(func(ctx context.Context) (any, error) { return s.httpRequest(ctx, in) })
}

func (s *session) httpRequest(ctx context.Context, in httpInput) (any, error) {
	method := strings.ToUpper(in.Method)
	if method == "" {
		method = "GET"
	}
	u, err := allowedMetadataURL(in.URL, method)
	if err != nil {
		return nil, err
	}
	if !in.Decodable {
		return nil, errors.New("binary_metadata_not_supported")
	}
	q := u.Query()
	for k, v := range in.Params {
		if len(k) > 256 {
			return nil, errors.New("params_invalid")
		}
		switch value := v.(type) {
		case string:
			q.Set(k, value)
		case float64, bool:
			q.Set(k, fmt.Sprint(value))
		case nil:
		default:
			return nil, errors.New("params_invalid")
		}
	}
	u.RawQuery = q.Encode()
	if len(u.String()) > 16384 {
		return nil, errors.New("params_limit_or_invalid")
	}
	var body []byte
	if in.Body != nil {
		if method != "POST" {
			return nil, errors.New("metadata_network_blocked")
		}
		if text, ok := in.Body.(string); ok {
			body = []byte(text)
		} else {
			body, err = json.Marshal(in.Body)
			if err != nil {
				return nil, errors.New("params_invalid")
			}
		}
		if len(body) > maxParamsBytes {
			return nil, errors.New("params_limit_or_invalid")
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("metadata_network_blocked")
	}
	req.Header.Set("User-Agent", "MyEmby-Metadata/1.0")
	req.Header.Set("Accept", "application/json,text/html;q=0.9")
	if method == "POST" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range in.Headers {
		switch strings.ToLower(k) {
		case "user-agent", "accept", "accept-language", "referer", "content-type", "trakt-api-version", "trakt-api-key":
			value, ok := v.(string)
			if !ok || len(value) > 4096 || strings.ContainsAny(value, "\r\n") {
				return nil, errors.New("params_invalid")
			}
			req.Header.Set(k, value)
		default:
			return nil, errors.New("metadata_network_blocked")
		}
	}
	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("metadata_timeout")
		}
		return nil, errors.New("metadata_request_failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errors.New("metadata_http_status")
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "audio/") || strings.HasPrefix(ct, "video/") || strings.HasPrefix(ct, "image/") || strings.Contains(ct, "mpegurl") || strings.Contains(ct, "dash+xml") || strings.Contains(ct, "octet-stream") {
		return nil, errors.New("metadata_content_type_blocked")
	}
	if resp.ContentLength > s.cfg.MaxResponseBytes {
		return nil, errors.New("metadata_response_limit")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, s.cfg.MaxResponseBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("metadata_timeout")
		}
		return nil, errors.New("metadata_request_failed")
	}
	if int64(len(data)) > s.cfg.MaxResponseBytes || s.responseBytes.Add(int64(len(data))) > maxTotalBytes {
		return nil, errors.New("metadata_response_limit")
	}
	var result any = string(data)
	if strings.Contains(ct, "json") || bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) || bytes.HasPrefix(bytes.TrimSpace(data), []byte("[")) {
		var parsed any
		if json.Unmarshal(data, &parsed) == nil {
			result = parsed
		}
	}
	headers := map[string]string{}
	for _, name := range []string{"Content-Type", "Content-Length", "Cache-Control", "ETag", "Last-Modified"} {
		if value := resp.Header.Get(name); value != "" {
			headers[strings.ToLower(name)] = value
		}
	}
	return map[string]any{"data": result, "statusCode": resp.StatusCode, "headers": headers}, nil
}
