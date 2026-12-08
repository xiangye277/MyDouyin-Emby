package meta

// Resolve turns a name a library knows — the folder it sits in, or the title
// the server scraped — into the work every provider agrees on, so a poster, a
// Chinese title and a subtitle search all speak of the same film.

import (
	"context"
	"fmt"
	"strings"
	"unicode"
)

// Resolve finds title, of the year given when known. TMDB answers first
// because it names the artwork; Douban fills the Chinese name and score, and
// stands in where TMDB cannot be reached.
func (c *Client) Resolve(ctx context.Context, title string, year int, kind Kind) (*Work, error) {
	titles := SplitTitle(title)
	if len(titles) == 0 {
		return nil, ErrNotFound
	}
	var found *Work
	var firstErr error
	if c.TMDBReady() {
		for _, t := range titles {
			list, err := c.TMDBSearch(ctx, t)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if w := pickWork(list, title, year, kind); w != nil {
				found = w
				break
			}
		}
	}
	if found != nil {
		if full, err := c.TMDBWork(ctx, found.Kind, found.TMDB); err == nil {
			found = full
		}
		if c.DoubanReady() {
			if d := c.doubanFor(ctx, titles, found); d != nil {
				// The site's name for a Chinese film is the one this viewer
				// reads, and its score is the one they trust; the artwork
				// stays TMDB's, which has the stills and the title art.
				if d.Title != "" && !sameText(d.Title, found.Title) {
					found.Title = d.Title
				}
				if d.Douban != "" {
					found.Douban = d.Douban
				}
				if d.Year != 0 {
					found.Year = d.Year
				}
				if d.Rating > 0 {
					found.Rating, found.Votes = d.Rating, d.Votes
				}
				if len(d.Genres) > 0 && len(found.Genres) == 0 {
					found.Genres = d.Genres
				}
			}
		}
		return found, nil
	}
	if c.DoubanReady() {
		if d := c.doubanFor(ctx, titles, &Work{Kind: kind, Year: year}); d != nil {
			return d, nil
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return nil, ErrNotFound
}

// doubanFor asks Douban for the same film, by the name TMDB gave when that is
// the Chinese one.
func (c *Client) doubanFor(ctx context.Context, titles []string, w *Work) *Work {
	for _, t := range titles {
		list, err := c.DoubanSearch(ctx, t)
		if err != nil {
			return nil
		}
		if d := pickWork(list, t, w.Year, w.Kind); d != nil {
			return d
		}
	}
	return nil
}

// pickWork chooses the entry that is the film asked for: the year settles it,
// then the name, then the order the site gave, which is by what viewers open.
func pickWork(list []Work, want string, year int, kind Kind) *Work {
	best, bestScore := -1, 0.0
	for i := range list {
		w := &list[i]
		score := Similarity(want, w.Title)
		if w.OriginalTitle != "" {
			score = max(score, Similarity(want, w.OriginalTitle))
		}
		if year > 0 && w.Year > 0 {
			switch {
			case w.Year == year:
				score += 1.5
			case abs(w.Year-year) <= 1:
				score += 0.6
			default:
				score -= 1.2
			}
		}
		if kind != 0 && w.Kind != kind {
			score -= 1.0
		}
		score -= float64(i) * 0.01 // keep the site's own order as a tiebreak
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	if best < 0 || bestScore < 0.45 {
		return nil
	}
	return &list[best]
}

// SplitTitle gives the names a folder or a scraped title may hold: the whole
// of it, the part before a year, and the part before a scene tag.
func SplitTitle(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var out []string
	add := func(v string) {
		v = strings.Trim(strings.TrimSpace(v), ".-_ [](){}·")
		if v == "" || len([]rune(v)) < 2 {
			return
		}
		for _, have := range out {
			if strings.EqualFold(have, v) {
				return
			}
		}
		out = append(out, v)
	}
	add(s)
	// The name before a year, as a folder holds it: 隐剑鬼爪 (2004)
	if i := strings.Index(s, "("); i > 0 {
		add(s[:i])
	}
	if i := strings.Index(s, "（"); i > 0 {
		add(s[:i])
	}
	// The name before a scene tag: 隐剑鬼爪.2004.1080p.BluRay.x265
	parts := strings.Split(s, ".")
	if len(parts) > 1 {
		var keep []string
		for _, p := range parts {
			if isSceneTag(p) {
				break
			}
			keep = append(keep, p)
		}
		add(strings.Join(keep, " "))
	}
	// A name with its separators turned to spaces.
	add(strings.NewReplacer(".", " ", "_", " ", "-", " ").Replace(s))
	return out
}

// isSceneTag tells a release tag from a word of the title: a year, a
// resolution, a codec, a source, or a group.
func isSceneTag(s string) bool {
	t := strings.ToLower(strings.TrimSpace(s))
	if t == "" {
		return true
	}
	if len(t) == 4 && atoi(t) > 1900 && atoi(t) < 2100 {
		return true
	}
	for _, tag := range []string{"1080p", "720p", "2160p", "480p", "4k", "8k", "bluray", "blu-ray",
		"webrip", "web-dl", "webdl", "hdrip", "dvdrip", "brrip", "remux", "x264", "x265", "h264",
		"h265", "hevc", "avc", "aac", "ac3", "dts", "truehd", "atmos", "ddp", "hdr", "dv", "sdr",
		"10bit", "8bit", "chs", "cht", "eng", "sub", "multi", "internal", "proper", "repack"} {
		if t == tag {
			return true
		}
	}
	return false
}

// Similarity scores how much two names look like the same film, from 0 to 1:
// letters and digits alone, and the share of them in order.
func Similarity(a, b string) float64 {
	x, y := foldText(a), foldText(b)
	if x == "" || y == "" {
		return 0
	}
	if x == y {
		return 1
	}
	if strings.Contains(x, y) || strings.Contains(y, x) {
		return 0.9
	}
	// Longest common subsequence, for names that differ by a word.
	la, lb := len(x), len(y)
	if la > 200 || lb > 200 {
		return 0
	}
	prev := make([]int, lb+1)
	cur := make([]int, lb+1)
	for i := 1; i <= la; i++ {
		for j := 1; j <= lb; j++ {
			switch {
			case x[i-1] == y[j-1]:
				cur[j] = prev[j-1] + 1
			case prev[j] >= cur[j-1]:
				cur[j] = prev[j]
			default:
				cur[j] = cur[j-1]
			}
		}
		prev, cur = cur, prev
	}
	return 2 * float64(prev[lb]) / float64(la+lb)
}

// foldText keeps letters and digits of either script, lowered.
func foldText(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sameText(a, b string) bool { return foldText(a) == foldText(b) }

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

var _ = fmt.Sprintf
