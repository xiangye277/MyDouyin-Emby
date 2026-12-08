package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/emby"
	"douyin/internal/meta"
	"douyin/internal/rex"
)

// embyHeroSharp is the widest a banner's picture is decoded to. A cover asked
// for at a card's size and stretched across a banner is four times too soft to
// sit under a sharp name: the two read as two pictures, one behind the other.
const embyHeroSharp = 1600

// embyHeroImg is the picture at a size a banner can use, kept apart from the
// card's copy so that whichever is asked for first does not decide the other.
func (a *app) embyHeroImg(url string) *ui.Bitmap {
	if a.emby == nil || a.emby.img == nil || url == "" {
		return nil
	}
	return a.emby.img.getKeyed("@hero:"+url, url, embyHeroSharp)
}

// embyImageKind is what an image address asks for, for the log: the server's
// addresses are long and repeat the token.
func embyImageKind(raw string) string {
	i := strings.LastIndex(raw, "/Images/")
	if i < 0 {
		return raw
	}
	rest := raw[i+len("/Images/"):]
	if q := strings.Index(rest, "?"); q >= 0 {
		rest = rest[:q]
	}
	return rest
}

const (
	embyRequestTimeout = 20 * time.Second
	embyPageSize       = 30
	embyHomeRows       = 18 // cards a home shelf shows
)

// embyRootKind is which top-level MyEmby page the dock has open.
type embyRootKind uint8

const (
	embyRootHome embyRootKind = iota
	embyRootLibraries
	embyRootSearch
	embyRootFavorites
	embyRootSetup
	// embyRootDiscover is 发现, the Rex modules. It is appended so that Home
	// stays the zero value and every saved root keeps its meaning.
	embyRootDiscover
	// embyRootWatching is 在看, what this viewer has watched. Appended for the
	// same reason the two above were.
	embyRootWatching
	// embyRootDownloads is 下载, the films kept on this computer.
	embyRootDownloads
)

func (r embyRootKind) title() string {
	switch r {
	case embyRootLibraries:
		return "媒体库"
	case embyRootSearch:
		return "搜索"
	case embyRootFavorites:
		return "收藏"
	case embyRootSetup:
		return "服务器"
	case embyRootDiscover:
		return "发现"
	case embyRootWatching:
		return "在看"
	case embyRootDownloads:
		return "下载"
	}
	return "首页"
}

// embyPageKind discriminates the pages pushed over a root.
type embyPageKind uint8

const (
	embyPageDetail embyPageKind = iota
	embyPagePlayer
	// embyPageRex is a title the feeds know and the library may not: 发现's
	// detail page, appended so the pages already pushed keep their values.
	embyPageRex
)

// embyPage is one pushed page: an item's detail, a feed title's, or the
// player.
type embyPage struct {
	kind embyPageKind
	item emby.Item
	rex  *rex.Item
}

// embyList is a paged list of items, ID-deduplicated, with its scroll state
// and the query it pages.
type embyList struct {
	items   []emby.Item
	seen    map[string]bool
	start   int
	total   int
	hasMore bool
	loaded  bool
	loading bool
	err     string
	gen     int
	list    ui.ListState

	query emby.ItemsQuery
}

func newEmbyList(q emby.ItemsQuery) *embyList {
	if q.Limit == 0 {
		q.Limit = embyPageSize
	}
	return &embyList{seen: map[string]bool{}, hasMore: true, total: -1, query: q}
}

func (l *embyList) reset() {
	l.gen++
	l.items = nil
	l.seen = map[string]bool{}
	l.start = 0
	l.total = -1
	l.hasMore = true
	l.loaded = false
	l.loading = false
	l.err = ""
	l.list = ui.ListState{}
}

func (l *embyList) appendUnique(items []emby.Item) int {
	if l.seen == nil {
		l.seen = map[string]bool{}
	}
	added := 0
	for _, it := range items {
		if it.ID != "" {
			if l.seen[it.ID] {
				continue
			}
			l.seen[it.ID] = true
		}
		l.items = append(l.items, it)
		added++
	}
	return added
}

// embyHome is the home page's shelves.
type embyHome struct {
	resume, nextUp, latest, favorites []emby.Item
	loading, loaded                   bool
	err                               string
	gen                               int
}

// embyDetail is the item page's item, its seasons, the episodes of the
// season chosen, its cast and what the server suggests after it.
type embyDetail struct {
	item     emby.Item
	seasons  []emby.Item
	episodes []emby.Item
	people   []emby.Person
	similar  []emby.Item
	// boxItems are a collection's titles, in order.
	boxItems []emby.Item
	// infoOpen is which sources have 展开媒体信息 open, by source ID.
	infoOpen map[string]bool
	// epLimit bounds how many episode chips are drawn; 0 for the default.
	epLimit int
	// overviewOpen is whether the synopsis shows whole rather than cut short.
	overviewOpen bool
	seasonID     string
	loading      bool
	loaded       bool
	err          string
	gen          int
	scroll       ui.ScrollState
}

// embySetup is the server page's form: where the server is, and as whom to
// sign in.
type embySetup struct {
	server   string
	user     string
	pass     string
	insecure bool
	busy     bool
	err      string
	info     emby.PublicInfo
	infoGen  int

	serverBox, userBox, passBox ui.Handle
}

// embyApp is MyEmby's state: the server it talks to, the libraries, the
// page stack and the player.
type embyApp struct {
	svc *emby.Client
	cfg emby.Config
	img *images

	root  embyRootKind
	stack []*embyPage

	home embyHome

	libs        []emby.View
	libsLoaded  bool
	libsLoading bool
	libsErr     string
	libsGen     int

	// lib is the library open, its items paged in libList, and the genres
	// the library holds; sort, genre and filter are its chosen ones.
	lib      emby.View
	libList  *embyList
	libGenes []emby.Genre
	// libGenesServer is whether the genre list came from the server rather
	// than off the items loaded.
	libGenesServer bool
	genre          string
	sortBy         string
	filter         string
	// libView is "collections" for a library's box sets, "" for its items.
	libView string

	favorites      *embyList
	favoritesDirty bool

	search     *embyList
	searchTerm string
	searchType string // "", Movie, Series, Episode

	detail embyDetail

	// sortOpen, filterOpen and genreOpen are the library's filter menus.
	sortOpen, filterOpen, genreOpen bool

	setup embySetup

	player *embyPlayer

	// checked is whether the saved token was tried this launch.
	checked bool

	// found are the servers the discovery answered, and scanning whether
	// its question is out.
	found    []emby.Server
	scanning bool
	scanned  bool
	scanGen  int

	// quick is the pending quick-connect code, quickOn whether it is polled,
	// and quickClient the client that polls it.
	quick       emby.QuickConnect
	quickOn     bool
	quickClient *emby.Client

	// query is the top bar's field, its own and not the app's short-video
	// search text.
	query     string
	searchBox ui.Handle

	// disc is 发现: the Rex modules' shelves.
	disc embyDiscover
	// rexFind is what the feeds hold by the term the search page asks of the
	// library, which the page shows over its results.
	rexFind    []rex.Item
	rexFinding bool
	rexErr     string
	rexFindGen int
	rexTerm    string
	// hero is the slideshow at the top of a page.
	hero embyHero
	// logo is the plates the banners' names are drawn from: the art and its
	// shade as one picture. plat is the platforms' own logos.
	logo logoArt
	plat logoArt
	// badgeArt is the resource marks, decoded once.
	badgeArt map[string]*ui.Bitmap
	// rows are the sideways rows' places and drags, by key.
	rows map[string]*embyRow

	// ffLine is the decoder's own report, read once: asking it again costs a
	// process, which a repaint must not spend.
	ffLine   string
	ffLineOn bool
	// watch is what the viewer has watched here, which 在看 draws; dl keeps
	// films on this computer; mt reaches the sites that know a film better.
	watch *embyWatchLog
	dl    *embyDownloads
	mt    *meta.Client
	// watching is 在看's figures, read when the page opens rather than every
	// frame.
	watching     embyWatchStats
	watchingRead bool
	// dlTick is the download page's last look at the queue, and genNo counts
	// the players opened, so a late one is dropped.
	dlTick time.Time
	genNo  int
	// matches are the TMDB entries the pages draw from, gallery their stills,
	// and matchBusy/matchFailed what is being looked up and what could not be.
	matches     *embyMatches
	matchBusy   map[string]bool
	matchFailed map[string]bool
	matchErr    string
	gallery     map[string][]meta.TMDBImage
	galleryBusy map[string]bool
	// stillOpen is the still shown whole, -1 for none, stillList what the
	// page last offered, and tmdbUsed the key the matches were found with.
	stillOpen int
	stillList []meta.TMDBImage
	tmdbUsed  string
	// matchDir is where the matches file lives.
	matchDir string
	// matchOpen is the sheet a viewer corrects a wrong match in, with what it
	// found for the words typed.
	matchOpen      bool
	matchQuery     string
	matchResults   []meta.Work
	matchSearching bool
	matchSearchErr string
	matchBox       ui.Handle
	// board is 首页's document, boardLib the libraries' first pages it draws,
	// and boardOpen whether the editor is open.
	board        embyBoard
	boardLib     map[string][]emby.Item
	boardLoading map[string]bool
	boardOpen    bool
}

// matchesFile is where the matches are kept.
func (e *embyApp) matchesFile() string {
	dir := e.matchDir
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "emby-matches.json")
}

// gen is the number this player was opened under: a page that opened later
// has a higher one, and a load that finishes late is dropped.
func (e *embyApp) gen() int {
	if e == nil {
		return 0
	}
	e.genNo++
	return e.genNo
}

func (e *embyApp) top() *embyPage {
	if e == nil || len(e.stack) == 0 {
		return nil
	}
	return e.stack[len(e.stack)-1]
}

func (e *embyApp) push(p *embyPage) {
	if e == nil || p == nil {
		return
	}
	e.stack = append(e.stack, p)
}

func (e *embyApp) pop() *embyPage {
	if e == nil || len(e.stack) == 0 {
		return nil
	}
	p := e.stack[len(e.stack)-1]
	e.stack = e.stack[:len(e.stack)-1]
	return p
}

func (e *embyApp) signedIn() bool {
	return e != nil && e.cfg.SignedIn()
}

// embySelectRoot shows root, closing the page above it and whatever it played.
func (a *app) embySelectRoot(e *embyApp, root embyRootKind) {
	if e == nil {
		return
	}
	if len(e.stack) > 0 {
		a.embyStopPlayer()
	}
	e.stack = nil
	e.root = root
	switch root {
	case embyRootDiscover:
		a.embyLoadDiscover()
	case embyRootLibraries:
		if e.lib.ID != "" && e.libList != nil && !e.libList.loaded {
			a.embyLoadPage(e.libList)
		}
	case embyRootFavorites:
		if e.favorites == nil {
			a.embyOpenFavorites()
		} else if !e.favorites.loaded {
			a.embyLoadPage(e.favorites)
		} else if e.favoritesDirty {
			a.embyOpenFavorites()
		}
	case embyRootHome:
		if !e.home.loaded && !e.home.loading && e.home.err == "" {
			a.embyLoadHome()
		}
	}
}

// embyResetSession forgets what the server said, keeping where it is and
// who is signed in: a sign-out, or a token that expired.
func (a *app) embyResetSession(e *embyApp) {
	if e == nil {
		return
	}
	e.home = embyHome{}
	e.libs, e.libsLoaded, e.libsErr = nil, false, ""
	e.lib = emby.View{}
	e.libList, e.libGenes = nil, nil
	e.genre, e.filter, e.libView = "", "", ""
	e.favorites, e.favoritesDirty = nil, false
	e.search, e.searchTerm, e.searchType = nil, "", ""
	e.detail = embyDetail{}
	e.stack = nil
	e.quickOn, e.quickClient, e.quick = false, nil, emby.QuickConnect{}
	e.setup.infoGen++
	if e.img != nil {
		e.img.clear()
	}
	e.logo.clear()
}

// ensureEmby builds MyEmby's state and client on first use: a mode never
// entered costs nothing.
func (a *app) ensureEmby() *embyApp {
	if a.emby != nil {
		return a.emby
	}
	e := &embyApp{cfg: a.embyCfg}
	e.cfg.ServerURL = emby.NormalizeURL(e.cfg.ServerURL)
	e.svc = emby.New(e.cfg)
	e.setup.server = e.cfg.ServerURL
	e.setup.user = e.cfg.UserName
	e.setup.insecure = e.cfg.Insecure
	e.sortBy = "SortName"
	im := newImages(func(rawURL string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		b, err := e.svc.Image(ctx, rawURL)
		if err != nil {
			log.Printf("emby image %s: %v", embyImageKind(rawURL), err)
		} else {
			log.Printf("emby image %s: %d bytes", embyImageKind(rawURL), len(b))
		}
		return b, err
	}, a.post)
	if a.cacheDir != "" {
		im.cacheDir = filepath.Join(a.cacheDir, "emby-covers")
	}
	im.releasePixels = a.win != nil
	e.img = im
	// 在看's log, the downloads' queue and the sites that know a film by name
	// live beside the settings, in the cache folder when there is one.
	dir := a.cacheDir
	if dir == "" {
		dir = "."
	}
	e.watch = newEmbyWatchLog(filepath.Join(dir, "emby-watch.json"))
	// A film takes as long as it takes: no overall timeout, unlike the
	// client the pages use.
	hc := &http.Client{}
	if tr, ok := http.DefaultTransport.(*http.Transport); ok {
		hc.Transport = tr.Clone()
	}
	e.dl = newEmbyDownloads(filepath.Join(dir, "emby-downloads"), hc)
	e.dl.headers = func() map[string]string {
		h := map[string]string{"User-Agent": "MyEmby/1.0"}
		if tok := e.svc.Config().Token; tok != "" {
			h["X-Emby-Token"] = tok
		}
		return h
	}
	e.mt = a.metaClient()
	e.matchDir = dir
	e.matches = newEmbyMatches(filepath.Join(dir, "emby-matches.json"))
	e.tmdbUsed = strings.TrimSpace(a.embyTMDBKey)
	e.matchBusy = map[string]bool{}
	e.matchFailed = map[string]bool{}
	e.gallery = map[string][]meta.TMDBImage{}
	e.galleryBusy = map[string]bool{}
	e.stillOpen = -1
	e.board = embyBoardParse(a.embyBoardSaved)
	if e.boardLib == nil {
		e.boardLib = map[string][]emby.Item{}
		e.boardLoading = map[string]bool{}
	}
	a.emby = e
	return e
}

// metaClient is the sites' settings as the viewer saved them.
func (a *app) metaClient() *meta.Client {
	c := &meta.Client{
		TMDBKey:   a.embyTMDBKey,
		TMDBBase:  a.embyTMDBBase,
		TMDBLang:  a.embyTMDBLang,
		DoubanOn:  a.embyDouban,
		ShooterOn: a.embyShooter,
	}
	return c
}

// embyEnsureActiveLoaded loads what the page on top shows, once.
func (a *app) embyEnsureActiveLoaded() {
	if a.mode != modeEmby {
		return
	}
	e := a.ensureEmby()
	if e == nil {
		return
	}
	if !e.signedIn() {
		e.root = embyRootSetup
		if !e.scanned && !e.scanning {
			a.embyScan()
		}
		return
	}
	if !e.checked {
		e.checked = true
		a.embyLoadLibraries()
	}
	if top := e.top(); top != nil {
		switch top.kind {
		case embyPagePlayer:
			a.embyEnsurePlayerResumed()
		case embyPageDetail:
			if !e.detail.loaded && !e.detail.loading && e.detail.err == "" {
				a.embyLoadDetail(e.detail.item)
			}
		}
		return
	}
	switch e.root {
	case embyRootHome:
		if !e.home.loaded && !e.home.loading && e.home.err == "" {
			a.embyLoadHome()
		}
	case embyRootLibraries:
		if !e.libsLoaded && !e.libsLoading && e.libsErr == "" {
			a.embyLoadLibraries()
		} else if e.lib.ID != "" && e.libList != nil && !e.libList.loaded && !e.libList.loading && e.libList.err == "" {
			a.embyLoadPage(e.libList)
		}
	case embyRootSearch:
		if e.searchTerm != "" && e.search != nil && !e.search.loaded && !e.search.loading && e.search.err == "" {
			a.embyLoadPage(e.search)
		}
	case embyRootFavorites:
		if e.favorites == nil {
			a.embyOpenFavorites()
		} else if !e.favorites.loaded && !e.favorites.loading && e.favorites.err == "" {
			a.embyLoadPage(e.favorites)
		}
	}
}

// embyErrorText is err as a page says it, signing out when the session is
// no longer good.
func (a *app) embyErrorText(err error) string {
	var api *emby.APIError
	if errors.As(err, &api) && (api.Status == http.StatusUnauthorized || api.Status == http.StatusForbidden) {
		if e := a.emby; e != nil && e.signedIn() {
			cfg := e.cfg
			cfg.Token, cfg.UserID = "", ""
			e.cfg = cfg
			e.svc.SetConfig(cfg)
			a.embyCfg = cfg
			a.saveSettings()
			a.embyResetSession(e)
			e.root = embyRootSetup
			e.setup.err = "登录已过期，请重新登录"
			e.checked = false
		}
		return "登录已过期，请重新登录"
	}
	return embyError(err)
}

// embyError is err as a page says it.
func embyError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimPrefix(err.Error(), "emby: ")
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "服务器没有应答，检查地址和网络"
	case errors.Is(err, emby.ErrNotConfigured):
		return "还没有填写服务器地址"
	case errors.Is(err, emby.ErrNotSignedIn):
		return "还没有登录"
	}
	var api *emby.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return "登录已过期，请重新登录"
		case http.StatusNotFound:
			return "服务器上没有这个内容或片源"
		}
		if api.Status >= 500 {
			if api.Message != "" {
				return "服务器出错了：" + api.Message
			}
			return "服务器出错了"
		}
		if api.Message != "" {
			return api.Message
		}
	}
	return msg
}

// embyLoadHome loads 继续观看, 接下来, 最新添加 and 收藏. Each shelf is its
// own call: a server that fails one still fills the others, and the page
// says which failed instead of going blank.
func (a *app) embyLoadHome() {
	e := a.ensureEmby()
	if e == nil || !e.signedIn() {
		return
	}
	e.home.gen++
	gen := e.home.gen
	e.home.loading, e.home.err = true, ""
	svc := e.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		var (
			resume, nextUp, recent, favorites []emby.Item
			errs                              []string
		)
		if v, err := svc.Resume(ctx, embyHomeRows); err != nil {
			errs = append(errs, "继续观看："+embyError(err))
		} else {
			resume = v
		}
		if v, err := svc.NextUp(ctx, "", embyHomeRows); err != nil {
			errs = append(errs, "接下来："+embyError(err))
		} else {
			nextUp = v
		}
		if v, err := svc.Recent(ctx, embyHomeRows); err != nil {
			errs = append(errs, "最新添加："+embyError(err))
		} else {
			recent = v
		}
		if page, err := svc.Items(ctx, emby.ItemsQuery{
			Recursive: true, Filters: []string{"IsFavorite"},
			IncludeTypes: []string{"Movie", "Series"},
			Limit:        embyHomeRows, SortBy: "DateCreated", SortOrder: "Descending",
		}); err != nil {
			errs = append(errs, "我的收藏："+embyError(err))
		} else {
			favorites = page.Items
		}
		a.post(func() {
			if e.home.gen != gen {
				return
			}
			e.home.loading = false
			e.home.resume, e.home.nextUp, e.home.latest, e.home.favorites = resume, nextUp, recent, favorites
			e.home.loaded = true
			e.home.err = strings.Join(errs, "；")
		})
	}()
}

// embyLoadLibraries loads the server's libraries.
func (a *app) embyLoadLibraries() {
	e := a.ensureEmby()
	if e == nil || !e.signedIn() {
		return
	}
	e.libsGen++
	gen := e.libsGen
	e.libsLoading, e.libsErr = true, ""
	svc := e.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		views, err := svc.Views(ctx)
		a.post(func() {
			if e.libsGen != gen {
				return
			}
			e.libsLoading = false
			if err != nil {
				e.libsErr = a.embyErrorText(err)
				return
			}
			e.libs, e.libsLoaded = views, true
		})
	}()
}

// embyOpenLibrary opens v: its items, or its collections.
func (a *app) embyOpenLibrary(v emby.View) {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	if len(e.stack) > 0 {
		a.embyStopPlayer()
	}
	e.stack = nil
	e.root = embyRootLibraries
	e.lib = v
	e.genre, e.filter = "", ""
	e.libGenes, e.libGenesServer = nil, false
	e.sortBy = "SortName"
	e.libView = ""
	if v.CollectionType == "boxsets" {
		e.libView = "collections"
	}
	a.embyReloadLibrary()
	a.embyLoadGenres()
}

// embyReloadLibrary restarts the library's page from the top with its
// chosen sort, genre and filter.
func (a *app) embyReloadLibrary() {
	e := a.ensureEmby()
	if e == nil || e.lib.ID == "" {
		return
	}
	types := embyLibraryTypes(e.lib, e.libView == "collections")
	q := emby.ItemsQuery{
		ParentID:     e.lib.ID,
		Recursive:    true,
		IncludeTypes: types,
		SortBy:       e.sortBy,
		SortOrder:    "Ascending",
	}
	if e.sortBy == "DateCreated" || e.sortBy == "CommunityRating" {
		q.SortOrder = "Descending"
	}
	if e.genre != "" {
		q.Genres = []string{e.genre}
	}
	if e.filter != "" {
		q.Filters = []string{e.filter}
	}
	e.libList = newEmbyList(q)
	a.embyLoadPage(e.libList)
}

// embyLoadGenres loads the open library's genres for its filter row.
func (a *app) embyLoadGenres() {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	parent := e.lib.ID
	svc := e.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		genres, err := svc.Genres(ctx, parent)
		if err != nil {
			return
		}
		a.post(func() {
			if e.lib.ID != parent {
				return
			}
			if len(genres) == 0 { // servers without a genre index: read them off what loaded
				e.libGenes, e.libGenesServer = nil, false
				return
			}
			e.libGenes, e.libGenesServer = genres, true
		})
	}()
}

// embyOpenFavorites opens the favorites root.
func (a *app) embyOpenFavorites() {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	if len(e.stack) > 0 {
		a.embyStopPlayer()
	}
	e.stack = nil
	e.root = embyRootFavorites
	e.favoritesDirty = false
	e.favorites = newEmbyList(emby.ItemsQuery{
		Recursive:    true,
		Filters:      []string{"IsFavorite"},
		IncludeTypes: []string{"Movie", "Series"},
		SortBy:       "DateCreated",
		SortOrder:    "Descending",
	})
	a.embyLoadPage(e.favorites)
}

// embyLoadPage adds the next page of l's items.
func (a *app) embyLoadPage(l *embyList) {
	e := a.ensureEmby()
	if e == nil || l == nil || l.loading || !l.hasMore {
		return
	}
	l.loading, l.err = true, ""
	l.gen++
	gen := l.gen
	svc := e.svc
	q := l.query
	q.StartIndex = l.start
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		page, err := svc.Items(ctx, q)
		a.post(func() {
			if l.gen != gen {
				return
			}
			l.loading = false
			if err != nil {
				l.err = a.embyErrorText(err)
				return
			}
			l.appendUnique(page.Items)
			l.loaded = true
			if l == e.libList && !e.libGenesServer {
				e.libGenes = embyGenresOf(l.items)
			}
			l.start += len(page.Items)
			l.total = page.TotalRecordCount
			l.hasMore = len(page.Items) > 0 && (page.TotalRecordCount <= 0 || l.start < page.TotalRecordCount)
		})
	}()
}

// embySearch runs term over every library.
func (a *app) embySearch(term string) {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	term = strings.TrimSpace(term)
	if term == "" {
		a.toast = "请输入要搜索的内容"
		return
	}
	if !e.signedIn() {
		return
	}
	if len(e.stack) > 0 {
		a.embyStopPlayer()
	}
	e.stack = nil
	e.searchTerm = term
	e.root = embyRootSearch
	a.embyReloadSearch()
	a.embySearchFeeds(term)
}

// embySearchFeeds asks the Rex modules for the term as well: the same name may
// be a film the server has not got, and the feeds are the only place that
// knows of it.
func (a *app) embySearchFeeds(term string) {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	term = strings.TrimSpace(term)
	e.rexTerm = term
	e.rexFind, e.rexErr = nil, ""
	if term == "" {
		return
	}
	e.rexFindGen++
	gen := e.rexFindGen
	e.rexFinding = true
	cli := a.rexCli()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		items, err := cli.Find(ctx, term)
		a.post(func() {
			if e.rexFindGen != gen {
				return
			}
			e.rexFinding = false
			if err != nil {
				e.rexErr = err.Error()
				return
			}
			e.rexFind = items
		})
	}()
}

// embyReloadSearch restarts the search with its chosen type.
func (a *app) embyReloadSearch() {
	e := a.ensureEmby()
	if e == nil || e.searchTerm == "" {
		return
	}
	types := []string{"Movie", "Series", "BoxSet"}
	if e.searchType != "" {
		types = []string{e.searchType}
	}
	e.search = newEmbyList(emby.ItemsQuery{
		Recursive:    true,
		SearchTerm:   e.searchTerm,
		IncludeTypes: types,
		SortBy:       "SortName",
		SortOrder:    "Ascending",
	})
	a.embyLoadPage(e.search)
}

// embyGenresOf is the genres the items carry, deduplicated and sorted: the
// fallback of a server that answers no genre list.
func embyGenresOf(items []emby.Item) []emby.Genre {
	seen := map[string]bool{}
	var out []emby.Genre
	for _, it := range items {
		for _, g := range it.Genres {
			if g == "" || seen[g] {
				continue
			}
			seen[g] = true
			out = append(out, emby.Genre{ID: g, Name: g})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// embyLibraryTypes are the item types a library holds. A library of shows
// lists its series, not its episodes: episodes come from the series' own
// call, and a recursive query that names Episode is refused by some servers
// (Emby 4.9 answers 500 "failed to query media items").
func embyLibraryTypes(v emby.View, collections bool) []string {
	if collections || v.CollectionType == "boxsets" {
		return []string{"BoxSet"}
	}
	switch v.CollectionType {
	case "movies":
		return []string{"Movie"}
	case "tvshows":
		return []string{"Series"}
	case "homevideos", "musicvideos":
		return []string{"Video"}
	}
	return []string{"Movie", "Series"}
}

// embyPlayBoxSet plays a collection's titles in order.
func (a *app) embyPlayBoxSet() {
	e := a.emby
	if e == nil || len(e.detail.boxItems) == 0 {
		return
	}
	first := e.detail.boxItems[0]
	a.embyPlay(first, e.detail.item, e.detail.boxItems, 0, first.Position())
}

// embyLibrarySupported reports whether MyEmby can browse the library: it
// plays video, so music, books and photo libraries are named and left out.
func embyLibrarySupported(v emby.View) bool {
	switch v.CollectionType {
	case "music", "books", "photos", "playlists":
		return false
	}
	return true
}

// embyOpenDetail opens it's detail page, replacing the player on top if one
// is there.
func (a *app) embyOpenDetail(it emby.Item) {
	e := a.ensureEmby()
	if e == nil || it.ID == "" {
		return
	}
	a.embyStopPlayer()
	gen := e.detail.gen + 1
	e.detail = embyDetail{item: it, gen: gen}
	e.push(&embyPage{kind: embyPageDetail, item: it})
	a.embyLoadDetail(it)
}

// embyLoadDetail loads the item, a series' seasons and episodes, its cast
// and what the server suggests after it.
func (a *app) embyLoadDetail(it emby.Item) {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	e.detail.gen++
	gen := e.detail.gen
	e.detail.loading, e.detail.err = true, ""
	svc := e.svc
	seasonID := e.detail.seasonID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		item, err := svc.Item(ctx, it.ID)
		if err != nil {
			a.post(func() {
				if e.detail.gen != gen {
					return
				}
				e.detail.loading, e.detail.err = false, a.embyErrorText(err)
			})
			return
		}
		var (
			seasons, episodes, similar, boxItems []emby.Item
			people                               []emby.Person
		)
		seriesID := item.ID
		if item.Type == "Episode" && item.SeriesID != "" {
			seriesID = item.SeriesID
			if series, err := svc.Item(ctx, item.SeriesID); err == nil {
				item.SeriesName = series.Name
			}
		}
		if item.Type == "Series" || item.Type == "Season" || seriesID != item.ID {
			if seasons, err = svc.Seasons(ctx, seriesID); err != nil {
				seasons = nil
			}
			use := seasonID
			if use == "" && len(seasons) > 0 {
				use = seasons[0].ID
			}
			if episodes, err = svc.Episodes(ctx, seriesID, use); err != nil {
				episodes = nil
			}
		}
		people = item.People
		if item.Type == "BoxSet" {
			if page, err := svc.Items(ctx, emby.ItemsQuery{
				ParentID: item.ID, SortBy: "SortName", SortOrder: "Ascending",
				Limit: 300, Fields: []string{"Overview"},
			}); err == nil {
				boxItems = page.Items
			}
		}
		if s, err := svc.Similar(ctx, item.ID, 14); err == nil {
			similar = s
		}
		a.post(func() {
			if e.detail.gen != gen {
				return
			}
			next := embyDetail{
				item: item, seasons: seasons, episodes: episodes, people: people, similar: similar,
				boxItems: boxItems, seasonID: seasonID, loaded: true, scroll: e.detail.scroll,
				gen: e.detail.gen, epLimit: e.detail.epLimit, overviewOpen: e.detail.overviewOpen,
			}
			if next.seasonID == "" && len(seasons) > 0 {
				next.seasonID = seasons[0].ID
			}
			e.detail = next
			if p := e.top(); p != nil && p.kind == embyPageDetail {
				p.item = item
			}
		})
	}()
}

// embyPickSeason shows season's episodes.
func (a *app) embyPickSeason(id string) {
	e := a.ensureEmby()
	if e == nil || e.detail.item.ID == "" || e.detail.seasonID == id {
		return
	}
	e.detail.gen++
	gen := e.detail.gen
	e.detail.seasonID = id
	seriesID := e.detail.item.ID
	if e.detail.item.SeriesID != "" {
		seriesID = e.detail.item.SeriesID
	}
	e.detail.loading = true
	svc := e.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		eps, err := svc.Episodes(ctx, seriesID, id)
		a.post(func() {
			if e.detail.gen != gen {
				return
			}
			e.detail.loading = false
			if err != nil {
				e.detail.err = a.embyErrorText(err)
				return
			}
			e.detail.episodes = eps
		})
	}()
}

// embyBack pops the page on top, stopping the player as it goes.
func (a *app) embyBack() {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	top := e.top()
	if top == nil {
		if e.root != embyRootHome {
			e.root = embyRootHome
		}
		return
	}
	if top.kind == embyPagePlayer {
		a.embyStopPlayer()
		return
	}
	e.pop()
}

// embyEscape handles Escape in MyEmby: a menu, then the theater, then the
// page above the root, then the dock's home.
func (a *app) embyEscape() {
	e := a.emby
	if e == nil {
		return
	}
	if e.disc.open != "" {
		e.disc.open = ""
		return
	}
	if p := e.player; p != nil && p.menuOpen() {
		p.closeMenus()
		return
	}
	if a.theater || a.fullScreen() {
		a.setFullScreen(false)
		return
	}
	if len(e.stack) > 0 {
		a.embyBack()
		return
	}
	if e.root != embyRootHome {
		a.embySelectRoot(e, embyRootHome)
	}
}

// embySuspend releases what plays as MyEmby leaves the window, keeping where
// it got to for when it comes back.
func (a *app) embySuspend() {
	e := a.emby
	if e == nil {
		return
	}
	if p := e.player; p != nil {
		a.embyCheckpoint(p, true)
		p.release()
	}
}

// embyScan looks for servers on the LAN.
func (a *app) embyScan() {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	e.scanGen++
	gen := e.scanGen
	e.scanning = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		found := emby.Discover(ctx, 2*time.Second)
		a.post(func() {
			if e.scanGen != gen {
				return
			}
			e.scanning = false
			e.scanned = true
			e.found = found
		})
	}()
}

// embyLogin signs in to the server in the setup form.
func (a *app) embyLogin() {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	server := emby.NormalizeURL(e.setup.server)
	if server == "" {
		e.setup.err = "请填写服务器地址，例如 http://192.168.1.9:8096"
		return
	}
	if strings.TrimSpace(e.setup.user) == "" {
		e.setup.err = "请填写用户名"
		return
	}
	e.setup.busy, e.setup.err = true, ""
	user, pass := strings.TrimSpace(e.setup.user), e.setup.pass
	insecure := e.setup.insecure
	gen := e.setup.infoGen
	client := emby.New(emby.Config{ServerURL: server, Insecure: insecure})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		newCfg, err := client.Login(ctx, user, pass)
		a.post(func() {
			if e.setup.infoGen != gen {
				return
			}
			e.setup.busy = false
			if err != nil {
				e.setup.err = a.embyErrorText(err)
				return
			}
			a.embySignedIn(newCfg)
		})
	}()
}

// embyStartQuickConnect asks the server for a code to approve.
func (a *app) embyStartQuickConnect() {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	server := emby.NormalizeURL(e.setup.server)
	if server == "" {
		e.setup.err = "请填写服务器地址，例如 http://192.168.1.9:8096"
		return
	}
	if e.quickOn {
		e.quickOn = false
		e.quick = emby.QuickConnect{}
		return
	}
	client := emby.New(emby.Config{ServerURL: server, Insecure: e.setup.insecure})
	e.svc = client
	e.setup.err = ""
	gen := e.setup.infoGen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		qc, err := client.StartQuickConnect(ctx)
		a.post(func() {
			if e.setup.infoGen != gen {
				return
			}
			if err != nil {
				e.setup.err = a.embyErrorText(err)
				return
			}
			e.quick, e.quickOn, e.quickClient = qc, true, client
			a.embyQuickPoll(client, qc.Secret)
		})
	}()
}

// embyQuickPoll asks whether the code was approved, until it is, the code
// expires, or the server page is left.
func (a *app) embyQuickPoll(client *emby.Client, secret string) {
	deadline := time.Now().Add(3 * time.Minute)
	go func() {
		for time.Now().Before(deadline) {
			time.Sleep(2 * time.Second)
			e := a.emby
			if e == nil || !e.quickOn || e.quick.Secret != secret {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			cfg, ok, err := client.PollQuickConnect(ctx, secret)
			cancel()
			if !ok || err != nil {
				continue
			}
			a.post(func() {
				if e.quickOn && e.quick.Secret == secret {
					e.quickOn = false
					a.embySignedIn(cfg)
				}
			})
			return
		}
		a.post(func() {
			e := a.emby
			if e != nil && e.quickOn {
				e.quickOn = false
				e.setup.err = "验证码已过期，请重新获取"
			}
		})
	}()
}

// embySignedIn takes a fresh session: home, libraries and the pages go back
// to the top.
func (a *app) embySignedIn(cfg emby.Config) {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	e.cfg = cfg
	e.svc.SetConfig(cfg)
	e.checked = true
	a.embyResetSession(e)
	e.root = embyRootHome
	e.setup.pass = ""
	e.setup.server = cfg.ServerURL
	e.setup.user = cfg.UserName
	e.setup.info = emby.PublicInfo{ServerName: cfg.ServerName}
	e.found = nil
	a.embyCfg = cfg
	a.saveSettings()
	a.toast = "已连接到 " + embyFirstNonEmpty(cfg.ServerName, cfg.ServerURL)
	a.embyLoadLibraries()
	a.embyLoadHome()
}

// embySignOut forgets the token and returns to the server page.
func (a *app) embySignOut() {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	a.embyStopPlayer()
	e.cfg.Token, e.cfg.UserID = "", ""
	e.svc.SetConfig(e.cfg)
	e.checked = false
	a.embyResetSession(e)
	e.root = embyRootSetup
	e.setup.err = ""
	a.embyCfg = e.cfg
	a.saveSettings()
	a.embyScan()
}

// embyCheckpoint reports where p got to, and whether it stopped. It keeps
// the position for the player to open again at, and for the item shown, so
// a page returned to says where it is.
func (a *app) embyCheckpoint(p *embyPlayer, stopped bool) {
	if p == nil || p.item.ID == "" {
		return
	}
	pos := p.currentPos()
	if pos < 0 {
		pos = 0
	}
	p.resume = pos
	a.embyRememberPosition(p.item.ID, pos)
	if p.started && !(stopped && p.stopped) {
		itemID, sourceID := p.item.ID, p.source.ID
		sessionID, method, paused := p.playback.PlaySessionID, p.playMethod, p.paused
		svc := p.svc
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			prog := emby.Progress{
				ItemID:        itemID,
				MediaSourceID: sourceID,
				PlaySessionID: sessionID,
				Position:      pos,
				Paused:        paused,
				CanSeek:       true,
				PlayMethod:    method,
			}
			if stopped {
				svc.ReportStopped(ctx, prog)
				return
			}
			svc.ReportProgress(ctx, prog)
		}()
	}
	if stopped {
		p.stopped = true
	}
}

// embyRememberPosition keeps where itemID got to in what is on screen.
func (a *app) embyRememberPosition(id string, pos time.Duration) {
	a.embyPatchUserData(id, func(u *emby.UserData) {
		u.PlaybackPositionTicks = pos.Nanoseconds() / 100
		if u.PlaybackPositionTicks <= 0 {
			u.Played = false
		}
	})
}

// embyPatchUserData applies fn to item id wherever it is shown: the detail
// page, the lists, the shelves and the player.
func (a *app) embyPatchUserData(id string, fn func(*emby.UserData)) {
	e := a.emby
	if e == nil || id == "" || fn == nil {
		return
	}
	patch := func(it *emby.Item) {
		if it.ID != id {
			return
		}
		if it.UserData == nil {
			it.UserData = &emby.UserData{}
		}
		fn(it.UserData)
	}
	patch(&e.detail.item)
	for i := range e.detail.episodes {
		patch(&e.detail.episodes[i])
	}
	for i := range e.detail.boxItems {
		patch(&e.detail.boxItems[i])
	}
	for i := range e.detail.similar {
		patch(&e.detail.similar[i])
	}
	for _, l := range []*embyList{e.libList, e.favorites, e.search} {
		if l == nil {
			continue
		}
		for i := range l.items {
			patch(&l.items[i])
		}
	}
	for _, shelf := range [][]emby.Item{e.home.resume, e.home.nextUp, e.home.latest, e.home.favorites} {
		for i := range shelf {
			patch(&shelf[i])
		}
	}
	if p := e.player; p != nil {
		patch(&p.item)
	}
}

// embyMarkPlayed marks item watched, or unwatched.
func (a *app) embyMarkPlayed(it emby.Item) {
	e := a.ensureEmby()
	if e == nil || it.ID == "" {
		return
	}
	played := it.UserData == nil || !it.UserData.Played
	svc := e.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		if err := svc.SetPlayed(ctx, it.ID, played); err != nil {
			a.post(func() { a.toast = a.embyErrorText(err) })
			return
		}
		a.post(func() {
			a.embyPatchUserData(it.ID, func(u *emby.UserData) {
				u.Played = played
				if played {
					u.PlaybackPositionTicks = 0
				}
			})
			if played {
				a.toast = "已标记为已看"
			} else {
				a.toast = "已标记为未看"
			}
		})
	}()
}

// embyToggleFavorite favorites it, or not.
func (a *app) embyToggleFavorite(it emby.Item) {
	e := a.ensureEmby()
	if e == nil || it.ID == "" {
		return
	}
	fav := it.UserData == nil || !it.UserData.IsFavorite
	svc := e.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		if err := svc.SetFavorite(ctx, it.ID, fav); err != nil {
			a.post(func() { a.toast = a.embyErrorText(err) })
			return
		}
		a.post(func() {
			a.embyPatchUserData(it.ID, func(u *emby.UserData) { u.IsFavorite = fav })
			if e.home.loaded {
				if fav {
					a.embyAddToShelf(it)
				} else {
					e.home.favorites = removeEmbyItem(e.home.favorites, it.ID)
				}
			}
			e.favoritesDirty = true
			if fav {
				a.toast = "已收藏"
			} else {
				a.toast = "已取消收藏"
			}
		})
	}()
}

// embyAddToShelf puts it atop the home page's favorites.
func (a *app) embyAddToShelf(it emby.Item) {
	e := a.emby
	if e == nil {
		return
	}
	shelf := []emby.Item{it}
	for _, have := range e.home.favorites {
		if have.ID != it.ID {
			shelf = append(shelf, have)
		}
	}
	if len(shelf) > embyHomeRows {
		shelf = shelf[:embyHomeRows]
	}
	e.home.favorites = shelf
}

func removeEmbyItem(items []emby.Item, id string) []emby.Item {
	out := items[:0]
	for _, it := range items {
		if it.ID != id {
			out = append(out, it)
		}
	}
	return out
}

// embyItemLabel is what a card says under its title: a series' year and
// rating, an episode's season and number.
func embyItemLabel(it emby.Item) string {
	parts := make([]string, 0, 3)
	if it.Type == "Episode" {
		// The number alone: the name above it is already the series', and a
		// card that says the same name twice says nothing twice.
		if code := embyEpisodeCode(it); code != "" {
			parts = append(parts, code)
		}
	} else if it.ProductionYear > 0 {
		parts = append(parts, fmt.Sprint(it.ProductionYear))
	}
	if it.OfficialRating != "" {
		parts = append(parts, it.OfficialRating)
	}
	return strings.Join(parts, " · ")
}

// embyEpisodeCode is an episode's SxxEyy, or 第 n 集 without a season.
func embyEpisodeCode(it emby.Item) string {
	switch {
	case it.ParentIndexNumber > 0 && it.IndexNumber > 0:
		return fmt.Sprintf("S%02dE%02d", it.ParentIndexNumber, it.IndexNumber)
	case it.IndexNumber > 0:
		return fmt.Sprintf("第 %d 集", it.IndexNumber)
	}
	return ""
}

// embyEpisodeLabel is an episode as a chip says it: its number, and the name
// it carries beside it when it has one — a server that leaves the name empty,
// or fills it with its own "Episode 3", leaves the number alone rather than
// saying the same thing twice.
func embyEpisodeLabel(it emby.Item, nth int) string {
	n := it.IndexNumber
	if n <= 0 {
		n = nth
	}
	number := fmt.Sprintf("第 %d 集", n)
	name := strings.TrimSpace(it.Name)
	if name == "" || embySameTitle(name, number) {
		return number
	}
	for _, filler := range []string{
		fmt.Sprintf("Episode %d", n), fmt.Sprintf("Episode%02d", n),
		fmt.Sprintf("EP%d", n), fmt.Sprintf("E%02d", n), fmt.Sprintf("%d", n),
	} {
		if strings.EqualFold(name, filler) {
			return number
		}
	}
	return number + " · " + name
}

// embyItemTitle is the work's name, which is what every title in the window
// is: a card, a page's banner, the top bar, the player. An episode belongs to
// its show, so an episode is named after the show — the episode's own name and
// number are facts about one screening, and they are drawn where facts go
// (embyItemLabel on a card, the line under a page's banner, the episode chips),
// never glued to the name with a separator.
func embyItemTitle(it emby.Item) string {
	if it.Type == "Episode" && it.SeriesName != "" {
		return it.SeriesName
	}
	if it.Name != "" {
		return it.Name
	}
	return it.ID
}

// embyDurationText is d as 1:02:03, or 12:03.
func embyDurationText(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d / time.Second)
	h, m, s := sec/3600, sec%3600/60, sec%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func embyFirstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
