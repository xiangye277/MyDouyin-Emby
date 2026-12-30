package app

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"image"
	_ "image/png"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
	"douyin/internal/rexmeta"
)

//go:embed assets/rating_logos/*.png assets/rating_logos/*.svg
var embyRatingArtwork embed.FS

var embyRatingBitmaps sync.Map

var embyTraktMark = func() *ui.SVG {
	raw, err := embyRatingArtwork.ReadFile("assets/rating_logos/trakt.svg")
	if err != nil {
		return nil
	}
	mark, _ := ui.ParseSVG(raw)
	return mark
}()

func init() {
	enText["配置播出平台数据"] = "Configure provider metadata"
	enText["请在插件设置填写 TMDB API Key"] = "Configure the TMDB API key in plugin settings"
	for zh, en := range map[string]string{"评分来源状态": "Rating source status", "正在加载": "Loading", "尚未请求": "Not requested", "已取得数据": "Available", "缺少 TMDB 配置": "TMDB configuration required", "缺少准确片名或年份": "Exact title or year required", "未找到准确匹配": "No exact match", "多个匹配，未自动选取": "Ambiguous results; nothing selected", "暂不可用，可重试": "Unavailable; retry later", "未提供评分": "No rating provided", "重试缺失评分": "Retry missing ratings", "配置数据接口": "Configure metadata"} {
		enText[zh] = en
	}
	for zh, en := range map[string]string{"评分暂不可用": "Ratings unavailable", "评分来源": "Rating sources", "播出平台": "Networks", "流媒体平台": "Streaming providers", "地区": "Region", "暂无平台数据": "No platform data available"} {
		enText[zh] = en
	}
}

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

var embyMetadataSources = []string{"tmdb", "trakt", "rottenTomatoes", "platforms"}

// Each source has its own expiry. A quick Trakt success must not cache a
// missing TMDB credential or an RT identity failure for another half hour.
type embyRexMetadataState struct {
	account  uint64
	instance plugin.Instance
	identity string
	card     plugin.CatalogCard
	at       map[string]time.Time
	result   rexmeta.Result
	busy     bool
	run      uint64
	cancel   context.CancelFunc
	touched  time.Time
}

func embyMetadataIdentity(card plugin.CatalogCard) string {
	return strings.Join([]string{card.TMDBID, card.IMDBID, card.Title, card.OriginalTitle, card.EnglishTitle, strconv.Itoa(card.Year)}, "\x00")
}

func embyMetadataKey(card plugin.CatalogCard, typ string) string {
	if id := embyRexCalendarID(card.TMDBID); id != "" {
		return typ + ":" + id
	}
	if matched, _ := regexp.MatchString(`^tt[0-9]{7,10}$`, card.IMDBID); matched {
		return typ + ":imdb:" + card.IMDBID
	}
	return ""
}

func embyMetadataSourceRating(source string) []string {
	switch source {
	case "tmdb":
		return []string{"tmdb"}
	case "trakt":
		return []string{"trakt"}
	case "rottenTomatoes":
		return []string{"rotten-critics", "rotten-audience", "rt-critics", "rt-audience"}
	}
	return nil
}

func embyMetadataMergeSource(dst *rexmeta.Result, source string, src rexmeta.Result) {
	if dst.Ratings == nil {
		dst.Ratings = map[string]string{}
	}
	if dst.Errors == nil {
		dst.Errors = map[string]string{}
	}
	if dst.RatingArtwork == nil {
		dst.RatingArtwork = map[string]string{}
	}
	for _, key := range embyMetadataSourceRating(source) {
		if value := src.Ratings[key]; value != "" {
			dst.Ratings[key] = value
		}
		if value := src.RatingArtwork[key]; value != "" {
			dst.RatingArtwork[key] = value
		}
	}
	if value := dst.Ratings["rotten-critics"]; value != "" {
		dst.Ratings["rt-critics"] = value
	}
	if value := dst.Ratings["rotten-audience"]; value != "" {
		dst.Ratings["rt-audience"] = value
	}
	if code := src.Errors[source]; code != "" {
		dst.Errors[source] = code
	} else {
		delete(dst.Errors, source)
	}
	if source == "tmdb" {
		dst.IdentityVerified = src.IdentityVerified
		if src.IdentityVerified {
			dst.Title, dst.OriginalTitle, dst.EnglishTitle, dst.Year = src.Title, src.OriginalTitle, src.EnglishTitle, src.Year
		} else {
			dst.Title = pluginFirstNonEmpty(src.Title, dst.Title)
			dst.OriginalTitle = pluginFirstNonEmpty(src.OriginalTitle, dst.OriginalTitle)
			dst.EnglishTitle = pluginFirstNonEmpty(src.EnglishTitle, dst.EnglishTitle)
			dst.Year = pluginFirstNonEmpty(src.Year, dst.Year)
		}
		dst.TitleLogoURL = pluginFirstNonEmpty(src.TitleLogoURL, dst.TitleLogoURL)
	}
	if source == "tmdb" || source == "platforms" {
		wanted := "tmdb-network"
		if source == "platforms" {
			wanted = "tmdb-watch-provider"
		}
		if src.Errors[source] == "" {
			out := make([]rexmeta.Platform, 0, len(dst.Platforms)+len(src.Platforms))
			for _, item := range dst.Platforms {
				if item.Source != wanted {
					out = append(out, item)
				}
			}
			for _, item := range src.Platforms {
				if item.Source == wanted {
					out = append(out, item)
				}
			}
			dst.Platforms = out
		}
	}
	dst.Type = pluginFirstNonEmpty(src.Type, dst.Type)
	dst.TMDBID = pluginFirstNonEmpty(src.TMDBID, dst.TMDBID)
	dst.IMDBID = pluginFirstNonEmpty(src.IMDBID, dst.IMDBID)
	dst.Region = pluginFirstNonEmpty(src.Region, dst.Region)
	if dst.Provenance == nil {
		dst.Provenance = map[string]string{}
	}
	if value := src.Provenance[source]; value != "" {
		dst.Provenance[source] = value
	}
	if source == "tmdb" {
		dst.Diagnostics = maps.Clone(src.Diagnostics)
	}
}

func embyCancelMetadata(p *pluginApp) {
	if p == nil {
		return
	}
	for _, entry := range p.rexMetadataState {
		if entry.cancel != nil {
			entry.cancel()
		}
		entry.run++
	}
	p.rexMetadataState = nil
	p.rexMetadata = nil
	p.rexRatings = nil
	p.rexRatingsAt = nil
	p.rexRatingBusy = nil
}

// Switching away from Emby stops in-flight work but keeps settled per-source
// caches for a quick return. Account/configuration changes use the full reset.
func embyPauseMetadata(p *pluginApp) {
	if p == nil {
		return
	}
	for _, entry := range p.rexMetadataState {
		if entry.cancel != nil {
			entry.cancel()
			entry.cancel = nil
		}
		entry.run++
		entry.busy = false
	}
	p.rexRatingBusy = nil
}

func embyRexMetadataIdentityCard(card plugin.CatalogCard) plugin.CatalogCard {
	if card.ContentKind == "episode" || card.ContentKind == "season" {
		card.TMDBID = card.SeriesTMDBID
		card.IMDBID = card.SeriesIMDBID
		card.ContentKind = "series"
		// Episode names/years are not reliable RT identities for their show.
		card.Title, card.OriginalTitle, card.EnglishTitle, card.TMDBRating = "", "", "", ""
		card.Year = 0
	}
	return card
}

func (a *app) embyRexWorkRatings(c *ui.Context, p *pluginApp, prefix string, card plugin.CatalogCard) {
	card = embyRexMetadataIdentityCard(card)
	typ := "movie"
	kind := strings.ToLower(card.ContentKind)
	if strings.Contains(kind, "series") || strings.Contains(kind, "tv") || strings.Contains(kind, "episode") {
		typ = "tv"
	}
	metadata := a.embyRexMetadataFor(p, card, typ)
	ratings := metadata.Ratings
	tmdb := pluginFirstNonEmpty(ratings["tmdb"], card.TMDBRating)
	embyScore := ""
	if p != nil && p.id == "emby" && tmdb == "" {
		if n, err := strconv.ParseFloat(card.Score, 64); err == nil && n > 0 && n <= 10 {
			embyScore = card.Score
		}
	}
	if embyMetadataKey(card, typ) == "" && tmdb == "" && len(ratings) == 0 && embyScore == "" {
		return
	}
	ui.Row(c.Key(prefix + ":ratings")).Gap(13).AlignItems(ui.Center).Wrap().Children(func() {
		for _, badge := range []struct{ label, value, color string }{
			{"Emby", embyScore, "#52B54B"},
			{"TMDB", tmdb, "#57D7EE"}, {"Trakt", ratings["trakt"], "#FF777B"},
			{"RT", ratings["rt-critics"], "#FF805D"}, {"观众", ratings["rt-audience"], "#FFC05A"},
		} {
			if badge.value != "" {
				embyRatingBadge(c, badge.label, badge.value, ui.Hex(badge.color))
			}
		}
		a.embyRexRatingSourceStatus(c, p, prefix, card, typ, metadata)
	})
}

func embyRexSourceMessage(code string) string {
	switch {
	case code == "":
		return tl("已取得数据")
	case strings.HasSuffix(code, "http_401"):
		return tl("凭据无效或已过期（401）")
	case strings.HasSuffix(code, "http_403"):
		return tl("来源拒绝访问（403）")
	case strings.HasSuffix(code, "http_404"):
		return tl("来源没有此作品（404）")
	case strings.HasSuffix(code, "http_429"):
		return tl("来源限流，请稍后重试（429）")
	case strings.Contains(code, "http_5"):
		return tl("来源服务暂时异常")
	case strings.Contains(code, "timeout"):
		return tl("请求超时，请检查网络路径")
	case strings.Contains(code, "dns_failed"), strings.Contains(code, "connect_failed"):
		return tl("域名或连接失败，请检查网络")
	case strings.Contains(code, "invalid_base"):
		return tl("自定义 API 地址格式不正确")
	case strings.Contains(code, "invalid_json"), strings.Contains(code, "invalid_response"):
		return tl("响应不是有效的作品数据")
	case strings.Contains(code, "identity_mismatch"), strings.Contains(code, "conflicting"):
		return tl("作品标识冲突，未采用评分")
	case strings.Contains(code, "not_configured"), strings.Contains(code, "unsupported"):
		return tl("缺少 TMDB 配置")
	case strings.Contains(code, "identity_required"), strings.Contains(code, "id_required"):
		return tl("缺少准确片名或年份")
	case strings.Contains(code, "no_exact_match"):
		return tl("未找到准确匹配")
	case strings.Contains(code, "ambiguous"):
		return tl("多个匹配，未自动选取")
	case strings.Contains(code, "rating_unavailable"), strings.Contains(code, "scores_unavailable"):
		return tl("未提供评分")
	default:
		return tl("暂不可用，可重试")
	}
}

func (a *app) embyRexRatingSourceStatus(c *ui.Context, p *pluginApp, prefix string, card plugin.CatalogCard, typ string, result rexmeta.Result) {
	key := embyMetadataKey(card, typ)
	if p == nil || key == "" {
		return
	}
	button := ui.ButtonBase(c.Key(prefix+":rating-status")).Size(22, 22).Radius(11).Center().Label(tl("评分来源状态")).Tooltip(rawStr(embyRexMetadataStatus(result))).HandleInput(func(ui.InputEvent) bool { return false })
	button.Children(func() { rawText(c, "ⓘ").FontSize(13).TextColor(embyRexMuted) })
	open := ui.Local(button, "open", func() bool { return false })
	if button.Clicked() {
		*open = !*open
	}
	ui.PopoverBase(c.Key(prefix+":rating-popover"), button, open, func(panel ui.Element) {
		panel.Width(360).Padding(14).Gap(10).Radius(14).Background(embyRexSurface).Border(1, embyRexBorder)
		ui.Text(c, tl("评分来源状态")).FontSize(14).FontWeight(650).TextColor(white)
		state := p.rexMetadataState[key]
		for _, source := range []struct{ id, label string }{{"tmdb", "TMDB"}, {"trakt", "Trakt"}, {"rottenTomatoes", "Rotten Tomatoes"}, {"platforms", "播出平台"}} {
			message := embyRexSourceMessage(result.Errors[source.id])
			if result.Errors[source.id] == "" && result.Provenance[source.id] == "tmdb-public-page" {
				message = tl("已从官方公开页面取得")
			}
			if state != nil && state.at[source.id].IsZero() {
				message = tl(onOff(state.busy, "正在加载", "尚未请求"))
			}
			ui.Row(c).Gap(8).Children(func() {
				rawText(c, tl(source.label)).FontSize(12).TextColor(white).Width(112)
				rawText(c, message).FontSize(11).TextColor(embyRexMuted).MaxLines(2).Grow(1)
			})
		}
		identity := strings.TrimSpace(strings.Join([]string{onOff(card.TMDBID != "", "TMDB "+card.TMDBID, ""), onOff(card.IMDBID != "", "IMDb "+card.IMDBID, "")}, " · "))
		rawText(c, strings.Trim(identity, " ·")).FontSize(10.5).TextColor(embyRexFaint)
		if code := result.Diagnostics["tmdb_api"]; code != "" {
			rawText(c, tl("TMDB API：")+embyRexSourceMessage(code)).FontSize(10.5).TextColor(embyRexMuted).Tooltip(rawStr(code))
		}
		if code := result.Diagnostics["tmdb_public"]; code != "" {
			rawText(c, tl("公开页面：")+embyRexSourceMessage(code)).FontSize(10.5).TextColor(embyRexMuted).Tooltip(rawStr(code))
		}
		if a.embyRexActionButton(c, prefix+":rating-config", "配置数据接口") {
			*open = false
			a.pluginOpenSettings(p)
		}
		if !p.rexRatingBusy[key] && a.embyRexActionButton(c, prefix+":rating-retry", "重试缺失评分") {
			if state != nil {
				for _, source := range embyMetadataSources {
					if state.result.Errors[source] != "" {
						state.at[source] = time.Time{}
					}
				}
			}
			*open = false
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
	return a.embyRexMetadataFor(p, plugin.CatalogCard{TMDBID: tmdbID}, typ).Ratings
}

func embyRexMetadataStatus(result rexmeta.Result) string {
	parts := []string{}
	for _, source := range []string{"tmdb", "trakt", "rottenTomatoes", "platforms", "metadata"} {
		if code := result.Errors[source]; code != "" {
			parts = append(parts, source+": "+code)
		}
	}
	return strings.Join(parts, " · ")
}

func (a *app) embyRexMetadataFor(p *pluginApp, card plugin.CatalogCard, typ string) rexmeta.Result {
	if card.ContentKind == "episode" || card.ContentKind == "season" {
		// An episode provider ID is not the show's TMDB ID.
		card = embyRexMetadataIdentityCard(card)
		typ = "tv"
	}
	card.TMDBID = strings.TrimSpace(card.TMDBID)
	card.IMDBID = strings.TrimSpace(card.IMDBID)
	key := embyMetadataKey(card, typ)
	if p == nil || key == "" {
		return rexmeta.Result{}
	}
	if p.rexRatings == nil {
		p.rexRatings = map[string]map[string]string{}
	}
	if p.rexRatingsAt == nil {
		p.rexRatingsAt = map[string]time.Time{}
	}
	if p.rexMetadata == nil {
		p.rexMetadata = map[string]rexmeta.Result{}
	}
	if p.rexRatingBusy == nil {
		p.rexRatingBusy = map[string]bool{}
	}
	if p.rexMetadataState == nil {
		p.rexMetadataState = map[string]*embyRexMetadataState{}
	}
	entry := p.rexMetadataState[key]
	if entry == nil || entry.account != p.rexAccountGen || entry.instance != p.inst {
		if entry != nil && entry.cancel != nil {
			entry.cancel()
		}
		if len(p.rexMetadataState) >= 64 {
			oldestKey := ""
			var oldest time.Time
			for k, e := range p.rexMetadataState {
				if k != key && !e.busy && (oldestKey == "" || e.touched.Before(oldest)) {
					oldestKey, oldest = k, e.touched
				}
			}
			if oldestKey != "" {
				delete(p.rexMetadataState, oldestKey)
				delete(p.rexMetadata, oldestKey)
				delete(p.rexRatings, oldestKey)
				delete(p.rexRatingsAt, oldestKey)
			}
		}
		entry = &embyRexMetadataState{account: p.rexAccountGen, instance: p.inst, at: map[string]time.Time{}, card: card}
		// Preserve an explicitly seeded snapshot, including offline render
		// fixtures. New requests below always use per-source timestamps.
		if seeded := p.rexRatingsAt[key]; !seeded.IsZero() {
			entry.result = p.rexMetadata[key]
			if entry.result.Ratings == nil {
				entry.result.Ratings = p.rexRatings[key]
			}
			for _, source := range embyMetadataSources {
				entry.at[source] = seeded
			}
		}
		p.rexMetadataState[key] = entry
	}
	entry.touched = time.Now()
	// A bare compatibility caller must not erase identity learned on details.
	known := entry.card
	if card.Title != "" {
		known.Title = card.Title
	}
	if card.OriginalTitle != "" {
		known.OriginalTitle = card.OriginalTitle
	}
	if card.EnglishTitle != "" {
		known.EnglishTitle = card.EnglishTitle
	}
	if card.Year > 0 {
		known.Year = card.Year
	}
	known.TMDBID = card.TMDBID
	known.IMDBID = pluginFirstNonEmpty(card.IMDBID, known.IMDBID)
	identity := embyMetadataIdentity(known)
	if entry.identity != "" && entry.identity != identity {
		if known.IMDBID != entry.card.IMDBID {
			entry.at["trakt"] = time.Time{}
			delete(entry.result.Ratings, "trakt")
			delete(entry.result.RatingArtwork, "trakt")
			delete(entry.result.Provenance, "trakt")
		}
		// Better identity may turn a previous no-match into a genuine RT match.
		if entry.result.Errors["rottenTomatoes"] != "" || entry.result.Ratings["rt-critics"] == "" {
			entry.at["rottenTomatoes"] = time.Time{}
		}
		if entry.busy && entry.cancel != nil {
			entry.cancel()
			entry.run++
			entry.busy = false
			delete(p.rexRatingBusy, key)
		}
	}
	entry.identity, entry.card = identity, known
	if entry.busy {
		return entry.result
	}
	now := time.Now()
	var sources []string
	for _, source := range embyMetadataSources {
		ttl := 30 * time.Minute
		if entry.result.Errors[source] != "" {
			ttl = time.Minute
		}
		if now.Sub(entry.at[source]) >= ttl {
			sources = append(sources, source)
		}
	}
	if len(sources) == 0 {
		return entry.result
	}
	// Carry verified identity into selective RT retries without refetching a
	// successful TMDB source. Keep Chinese/original/English candidates distinct.
	known.OriginalTitle = pluginFirstNonEmpty(entry.result.OriginalTitle, known.OriginalTitle)
	known.EnglishTitle = pluginFirstNonEmpty(entry.result.EnglishTitle, known.EnglishTitle)
	if known.Year == 0 {
		known.Year, _ = strconv.Atoi(entry.result.Year)
	}
	entry.run++
	run := entry.run
	entry.busy = true
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	entry.cancel = cancel
	p.rexRatingBusy[key] = true
	accountGen, inst := p.rexAccountGen, p.inst
	// Capture the provider on the UI thread; worker code must not reread p.inst
	// while an account/plugin reload is replacing it.
	provider := embyRexMetadataClient(p)
	remote := embyMetadataRemoteConfigured()
	cache, namespace := a.embyPublicCacheHandle(), embyPublicNamespace("source")
	epoch := cache.generation()
	apply := func(source string, out rexmeta.Result, fetchedAt time.Time) {
		a.postTab(p, func() {
			if !a.pluginAlive(p) || p.rexAccountGen != accountGen || p.inst != inst || p.rexMetadataState[key] != entry || entry.run != run {
				return
			}
			embyMetadataMergeSource(&entry.result, source, out)
			entry.at[source] = fetchedAt
			p.rexMetadata[key] = entry.result
			p.rexRatings[key] = entry.result.Ratings
			p.rexRatingsAt[key] = time.Now()
		})
	}
	go func() {
		defer cancel()
		if remote {
			out := rexmeta.Result{Ratings: fetchEmbyRatings(known.TMDBID, typ)}
			for _, source := range sources {
				apply(source, out, time.Now())
			}
		} else {
			missing := make([]string, 0, len(sources))
			for _, source := range sources {
				var cached rexmeta.Result
				cacheKey := "identity-v2:" + key + ":" + known.IMDBID + ":" + source
				if saved, hit := cache.get(namespace, cacheKey, &cached); hit {
					apply(source, cached, saved.StoredAt)
					if source == "tmdb" && cached.IdentityVerified {
						known.Title, known.OriginalTitle, known.EnglishTitle = cached.Title, cached.OriginalTitle, cached.EnglishTitle
						known.Year, _ = strconv.Atoi(cached.Year)
					}
				} else {
					missing = append(missing, source)
				}
			}
			if len(missing) > 0 {
				embyNativeMetadataProgress(ctx, provider, p, known, typ, missing, func(update rexmeta.Update) {
					if slices.Contains(missing, update.Source) {
						apply(update.Source, update.Result, time.Now())
						if projected, ok := embyPublicSourceProjection(update.Source, update.Result); ok {
							cache.put(ctx, epoch, namespace, "identity-v2:"+key+":"+known.IMDBID+":"+update.Source, projected, 30*time.Minute)
						}
					}
				})
			}
		}
		a.postTab(p, func() {
			if !a.pluginAlive(p) || p.rexAccountGen != accountGen || p.inst != inst || p.rexMetadataState[key] != entry || entry.run != run {
				return
			}
			entry.busy = false
			entry.cancel = nil
			delete(p.rexRatingBusy, key)
		})
	}()
	return entry.result
}

func formatFloat1(v float64) string {
	return strconv.FormatFloat(v, 'f', 1, 64)
}

func embyRatingBitmap(label string) *ui.Bitmap {
	name := map[string]string{"TMDB": "rating-tmdb.png", "RT": "rating-critic.png", "观众": "rating-audience.png", "Trakt": "rating-trakt.png"}[label]
	if name == "" {
		return nil
	}
	if b, ok := embyRatingBitmaps.Load(name); ok {
		return b.(*ui.Bitmap)
	}
	raw, err := embyRatingArtwork.ReadFile("assets/rating_logos/" + name)
	if err != nil {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	bmp := ui.NewBitmap(img)
	embyRatingBitmaps.Store(name, bmp)
	return bmp
}

func embyRatingBadge(c *ui.Context, label, value string, _ ui.Color) {
	ui.Row(c).Height(22).AlignItems(ui.Center).Gap(5).Tooltip(rawStr(label + " " + value)).Children(func() {
		if label == "Trakt" && embyTraktMark != nil {
			ui.Icon(c, embyTraktMark).Size(18, 18).TextColor(ui.Hex("#ED1C24")).Label(rawStr(label))
		} else if bmp := embyRatingBitmap(label); bmp != nil {
			w, h := bmp.Size()
			ui.Image(c, bmp).Height(18).Width(18 * float32(w) / float32(max(1, h))).Fit(ui.Contain).Label(rawStr(label))
		} else {
			// A missing source asset is identified honestly, never drawn as a
			// fabricated official mark. Other available logos remain visible.
			rawText(c, label).FontSize(11).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
		}
		rawText(c, value).FontSize(13).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
	})
}

func (a *app) embyRexWorkPlatforms(c *ui.Context, p *pluginApp, key string, card plugin.CatalogCard, width float32) {
	card = embyRexMetadataIdentityCard(card)
	typ := "movie"
	if card.ContentKind == "series" || card.ContentKind == "episode" || card.ContentKind == "season" {
		typ = "tv"
	}
	metadata := a.embyRexMetadataFor(p, card, typ)
	platforms := append([]plugin.PlatformLogo(nil), card.Platforms...)
	details := map[string]string{}
	for _, platform := range metadata.Platforms {
		platforms = append(platforms, plugin.PlatformLogo{Name: platform.Name, LogoURL: platform.LogoURL})
		details[platform.Name] = strings.Join([]string{platform.Source, platform.Region, platform.Kind}, " · ")
	}
	platforms = embyDisplayPlatforms(platforms)
	if len(platforms) == 0 {
		if metadata.Errors["platforms"] == "tmdb_not_configured" {
			b := ui.ButtonBase(c.Key(key + ":platform-config")).MaxWidth(width).MinHeight(24).Label(tl("配置播出平台数据")).Tooltip(tl("请在插件设置填写 TMDB API Key")).HandleInput(func(ui.InputEvent) bool { return false })
			b.Children(func() {
				ui.Text(c, tl("配置播出平台数据")).FontSize(11).TextColor(embyRexMuted).MaxWidth(width)
			})
			if b.Clicked() {
				a.pluginOpenSettings(p)
			}
		}
		return
	}
	ui.Row(c.Key(key + ":platform-marks")).MaxWidth(width).Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
		for _, platform := range platforms {
			name := strings.TrimSpace(platform.Name)
			bmp := embyPlatformLogoBitmap(name)
			if bmp == nil && p != nil && p.img != nil && platform.LogoURL != "" {
				bmp = p.img.getSized(platform.LogoURL, 200)
			}
			ui.Box(c.Key(key + ":platform:" + name)).MaxWidth(width).Height(24).Center().Tooltip(rawStr(name + " · " + details[name])).Children(func() {
				if bmp != nil {
					w, h := bmp.Size()
					ui.Image(c, bmp).Height(22).Width(min(float32(90), 22*float32(w)/float32(max(1, h)))).Fit(ui.Contain).Label(rawStr(name))
				} else {
					rawText(c, name).MaxWidth(width).FontSize(12).TextColor(embyRexMuted).SingleLine()
				}
			})
		}
	})
}
