package meta

// TMDB answers on two hosts, in three languages, with two ways of carrying a
// key, and with a detail call whose appended blocks a server may refuse. A page
// that gives up on the first refusal shows an empty film on a network where the
// site simply moved; so every call here is a chain, and the first answer that
// comes back whole is the one used.

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// tmdbDefaultHost is the address TMDB publishes, and tmdbAltHost the one its
// own web client calls. Both answer the API with a valid key; on a network
// where one of them is answered with a dead address, the other is what works.
const (
	tmdbDefaultHost = "https://api.themoviedb.org"
	tmdbAltHost     = "https://api.tmdb.org"
)

// tmdbAppendLite is asked for when the full set is refused: the blocks a page
// cannot do without, in case the others are what the server objects to.
const tmdbAppendLite = "images,external_ids"

// tmdbLangChain is the languages an entry is asked for, in order: the viewer's,
// then the other Chinese, then English — a translation that exists only in
// Taiwan's or only in English is better than a page with no synopsis.
func (c *Client) tmdbLangChain() []string {
	first := c.tmdbLang()
	out := []string{first}
	for _, l := range []string{"zh-CN", "zh-TW", "en-US"} {
		if !strings.EqualFold(l, first) && !containsFold(out, l) {
			out = append(out, l)
		}
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

// tmdbHostChain is the hosts to try, in order: the one set, then the two TMDB
// publishes. A host is not repeated.
func (c *Client) tmdbHostChain() []string {
	var out []string
	if len(c.TMDBHosts) > 0 {
		out = append(out, c.TMDBHosts...)
	} else {
		out = append(out, c.tmdbBase(), tmdbDefaultHost, tmdbAltHost)
	}
	// The host that answered last is tried first, wherever it sits in the
	// list: a network answers the same way every time.
	if good := c.goodHost(); good != "" {
		hoisted := []string{good}
		for _, h := range out {
			if !containsFold(hoisted, h) {
				hoisted = append(hoisted, h)
			}
		}
		return hoisted
	}
	// The list itself is deduplicated, so a base that is one of the defaults
	// is not asked twice.
	uniq := out[:0]
	for _, h := range out {
		if !containsFold(uniq, h) {
			uniq = append(uniq, h)
		}
	}
	return uniq
}

// tmdbHostTry is how long one host gets before the next is tried: a host that
// was answered with a dead address hangs until the dialer gives up, and a page
// cannot wait the whole request budget to learn that.
const tmdbHostTry = 5 * time.Second

// tmdbRemembered is how long the host that answered last is tried first.
const tmdbRemembered = 30 * time.Minute

// goodHost is the host that answered last, and when. A network where the
// published host is answered with a dead address answers every call the same
// way, so remembering is the difference between one slow call and every call
// being slow.
func (c *Client) goodHost() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.goodAt.IsZero() || time.Since(c.goodAt) > tmdbRemembered {
		return ""
	}
	return c.goodName
}

func (c *Client) rememberHost(host string) {
	c.mu.Lock()
	c.goodName, c.goodAt = host, time.Now()
	c.mu.Unlock()
}

// tmdbKeyModes is the ways the key may be carried: a v4 token as a bearer, a
// v3 key in the query. Both are tried, because a key pasted into the wrong
// field still works when sent the other way, and a viewer should not have to
// know which one they were given.
func (c *Client) tmdbKeyModes() []bool {
	v4 := strings.HasPrefix(strings.TrimSpace(c.TMDBKey), "eyJ")
	return []bool{v4, !v4} // bearer first when the key looks like a token
}

// tmdbFetch is one call through the whole chain, and reports the language that
// answered so a caller can tell a translation from a fallback.
//
// The two kinds of failure are not the same failure. A refusal — the site
// saying no — is settled by the hosts and the key forms, and asking again in
// another language would only repeat it. A thin answer — the entry came back
// with no title — is settled by the language, so that is what the loop here is
// for: another translation of the same film is a different answer.
func (c *Client) tmdbFetch(ctx context.Context, path string, query url.Values, out any, good func() bool) (string, error) {
	if !c.TMDBReady() {
		return "", ErrNoKey
	}
	var lastErr error
	for _, lang := range c.tmdbLangChain() {
		if ctx.Err() != nil {
			return lang, ctx.Err()
		}
		q := cloneValues(query)
		if q.Get("language") == "" {
			q.Set("language", lang)
		}
		err := c.tmdbAsk(ctx, path, q, out)
		if err != nil {
			// The site refused: another language would be refused too.
			return lang, err
		}
		if good == nil || good() {
			return lang, nil
		}
		lastErr = errThinAnswer
	}
	return "", lastErr
}

// errThinAnswer is an entry that came back with nothing in it: a translation
// TMDB does not hold, rather than a call that failed.
var errThinAnswer = errors.New("meta: the entry came back empty")

// tmdbAsk tries every host with every key form, and stops at the first answer
// that is not the site refusing the call. A key the site rejects is rejected by
// every host: that ends the walk, or a wrong key would cost six requests and as
// many timeouts before the page was told.
func (c *Client) tmdbAsk(ctx context.Context, path string, query url.Values, out any) error {
	var lastErr error
	for _, host := range c.tmdbHostChain() {
		authRefused := false
		for _, bearer := range c.tmdbKeyModes() {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			q := cloneValues(query)
			hdr := map[string]string{}
			if bearer {
				hdr["Authorization"] = "Bearer " + c.TMDBKey
			} else {
				q.Set("api_key", c.TMDBKey)
			}
			raw := strings.TrimRight(host, "/") + path + "?" + q.Encode()
			try, cancel := context.WithTimeout(ctx, tmdbHostTry)
			err := doJSON(try, c.httpClient(), http.MethodGet, raw, hdr, nil, out)
			cancel()
			if err == nil {
				c.rememberHost(host)
				return nil
			}
			lastErr = err
			switch tmdbStatusOf(err) {
			case http.StatusUnauthorized, http.StatusForbidden:
				// The other way of carrying this key may be the right one;
				// if that is refused too, no host will take it.
				authRefused = true
				continue
			case http.StatusNotFound:
				return err
			}
			// A host that does not answer at all, or answers with its own
			// error, is left for the next one; the key form was not the
			// problem.
			break
		}
		if authRefused {
			return lastErr
		}
	}
	return lastErr
}

// tmdbStatusOf is the status a failure carried, 0 when it was the connection.
func tmdbStatusOf(err error) int {
	var se *StatusError
	if errors.As(err, &se) {
		return se.Status
	}
	return 0
}

// cloneValues copies a query, so a retry does not carry the key the last one
// put there.
func cloneValues(v url.Values) url.Values {
	out := make(url.Values, len(v)+2)
	for k, list := range v {
		out[k] = append([]string(nil), list...)
	}
	return out
}
