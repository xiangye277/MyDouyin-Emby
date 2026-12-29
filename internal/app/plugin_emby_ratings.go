package app

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

type embyRatingsResponse struct {
	Ratings struct {
		TMDB *struct {
			Value string `json:"value"`
		} `json:"tmdb"`
		RottenTomatoes *struct {
			Critics  string `json:"critics"`
			Audience string `json:"audience"`
		} `json:"rottenTomatoes"`
		Trakt *struct {
			Rating float64 `json:"rating"`
		} `json:"trakt"`
	} `json:"ratings"`
}

func (a *app) embyRexWorkRatings(c *ui.Context, p *pluginApp, prefix string, card plugin.CatalogCard) {
	typ := "movie"
	kind := strings.ToLower(card.ContentKind)
	if strings.Contains(kind, "series") || strings.Contains(kind, "tv") || strings.Contains(kind, "episode") {
		typ = "tv"
	}
	ratings := a.embyCardRatings(p, card.TMDBID, typ)
	tmdb := pluginFirstNonEmpty(ratings["tmdb"], card.TMDBRating)
	if tmdb == "" && len(ratings) == 0 {
		return
	}
	ui.Row(c.Key(prefix + ":ratings")).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		for _, badge := range []struct{ label, value, color string }{
			{"TMDB", tmdb, "#57D7EE"}, {"Trakt", ratings["trakt"], "#FF777B"},
			{"RT", ratings["rt-critics"], "#FF805D"}, {"观众", ratings["rt-audience"], "#FFC05A"},
		} {
			if badge.value != "" {
				embyRatingBadge(c, badge.label, badge.value, ui.Hex(badge.color))
			}
		}
	})
}

func fetchEmbyRatings(tmdbID, typ string) map[string]string {
	cli := &http.Client{Timeout: 3000 * time.Millisecond}
	resp, err := cli.Get(gatewayBaseURL() + "/v1/ratings?type=" + url.QueryEscape(typ) + "&tmdb=" + url.QueryEscape(tmdbID))
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var data embyRatingsResponse
	if json.NewDecoder(resp.Body).Decode(&data) != nil {
		return nil
	}
	out := map[string]string{}
	if data.Ratings.TMDB != nil && data.Ratings.TMDB.Value != "" {
		out["tmdb"] = data.Ratings.TMDB.Value
	}
	if data.Ratings.Trakt != nil && data.Ratings.Trakt.Rating > 0 {
		out["trakt"] = strings.TrimRight(strings.TrimRight(formatFloat1(data.Ratings.Trakt.Rating), "0"), ".")
	}
	if data.Ratings.RottenTomatoes != nil {
		if data.Ratings.RottenTomatoes.Critics != "" {
			out["rt-critics"] = data.Ratings.RottenTomatoes.Critics
		}
		if data.Ratings.RottenTomatoes.Audience != "" {
			out["rt-audience"] = data.Ratings.RottenTomatoes.Audience
		}
	}
	return out
}

// Home and detail share a single request per work. Network stalls must not
// block the frame; after an outage repeated frames must not flood the gateway.
func (a *app) embyCardRatings(p *pluginApp, tmdbID, typ string) map[string]string {
	tmdbID = strings.TrimSpace(tmdbID)
	if p == nil || tmdbID == "" {
		return nil
	}
	key := typ + ":" + tmdbID
	if p.rexRatings == nil {
		p.rexRatings = map[string]map[string]string{}
	}
	if p.rexRatingsAt == nil {
		p.rexRatingsAt = map[string]time.Time{}
	}
	cached := p.rexRatings[key]
	ttl := onOff(len(cached) == 0, time.Minute, 30*time.Minute)
	if p.rexRatingBusy[key] || time.Since(p.rexRatingsAt[key]) < ttl {
		return cached
	}
	if p.rexRatingBusy == nil {
		p.rexRatingBusy = map[string]bool{}
	}
	p.rexRatingBusy[key] = true
	go func() {
		out := fetchEmbyRatings(tmdbID, typ)
		a.postTab(p, func() {
			if !a.pluginAlive(p) {
				return
			}
			delete(p.rexRatingBusy, key)
			if len(out) > 0 {
				p.rexRatings[key] = out
			}
			p.rexRatingsAt[key] = time.Now()
		})
	}()
	return cached
}

func formatFloat1(v float64) string {
	return strconv.FormatFloat(v, 'f', 1, 64)
}

func embyRatingBadge(c *ui.Context, label, value string, color ui.Color) {
	ui.Row(c).Height(26).PaddingX(9).Radius(999).AlignItems(ui.Center).Gap(5).
		Background(color.Alpha(0.16)).Border(1, color.Alpha(0.55)).Children(func() {
		ui.Text(c, label).FontSize(10).FontWeight(boldWeight(700)).TextColor(color).SingleLine()
		ui.Text(c, value).FontSize(12).FontWeight(boldWeight(700)).TextColor(pal.text).SingleLine()
	})
}
