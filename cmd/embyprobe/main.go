// Command embyprobe checks an Emby server with the MyEmby client: it signs
// in, reads the libraries and an item's detail, seasons and episodes, and
// asks for a playable source, printing what each call came back with.
//
//	EMBY_URL=https://host:8920 EMBY_USER=name EMBY_PASS=secret \
//	  go run ./cmd/embyprobe
//
// It is the check to run against a real server, where the tests' fake one
// cannot stand in: a wrong PlaybackInfo body, a token the server refuses or
// a field it does not send shows up here.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"douyin/internal/emby"
)

func p(v any) {
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(b))
}

func main() {
	base := strings.TrimRight(os.Getenv("EMBY_URL"), "/")
	user := os.Getenv("EMBY_USER")
	pass := os.Getenv("EMBY_PASS")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	c := emby.New(emby.Config{ServerURL: base})
	info, err := c.Info(ctx)
	fmt.Println("== Info:", info.ServerName, info.Version, info.ID, "err:", err)

	cfg, err := c.Login(ctx, user, pass)
	if err != nil {
		fmt.Println("!! Login failed:", err)
		os.Exit(1)
	}
	fmt.Printf("== Login ok: user=%q id=%s tokenlen=%d server=%q\n", cfg.UserName, cfg.UserID, len(cfg.Token), cfg.ServerName)

	views, err := c.Views(ctx)
	fmt.Println("== Views err:", err, "count:", len(views))
	for _, v := range views {
		fmt.Printf("   %-28s type=%-12s supported=%v\n", v.Name, v.CollectionType, v.CollectionType != "music" && v.CollectionType != "books" && v.CollectionType != "photos")
	}

	// First video library: its page, then details of the first item.
	var lib emby.View
	for _, v := range views {
		switch v.CollectionType {
		case "movies", "tvshows", "boxsets", "homevideos", "":
			lib = v
		}
		if lib.ID != "" {
			break
		}
	}
	if lib.ID == "" {
		fmt.Println("!! no video library")
		return
	}
	types := probeTypes(lib)
	page, err := c.Items(ctx, emby.ItemsQuery{
		ParentID: lib.ID, Recursive: true,
		IncludeTypes: types,
		SortBy: "SortName", SortOrder: "Ascending", Limit: 12,
	})
	fmt.Printf("== Items in %q err: %v total: %d got: %d\n", lib.Name, err, page.TotalRecordCount, len(page.Items))
	for i, it := range page.Items {
		if i >= 6 {
			break
		}
		fmt.Printf("   %-34s %-9s %d ep%02d  dur=%v pos=%v\n", it.Name, it.Type, it.ProductionYear, it.IndexNumber,
			it.Duration().Round(time.Second), it.Position().Round(time.Second))
	}
	if len(page.Items) == 0 {
		return
	}
	it := page.Items[0]
	item, err := c.Item(ctx, it.ID)
	fmt.Printf("== Detail %q err: %v people:%d genres:%v overviewLen:%d\n", item.Name, err, len(item.People), item.Genres, len(item.Overview))
	if len(item.People) > 0 {
		fmt.Printf("   cast: %s / %s\n", item.People[0].Name, item.People[0].Role)
	}
	seasons, serr := c.Seasons(ctx, item.ID)
	eps, eerr := c.Episodes(ctx, item.ID, "")
	fmt.Printf("== Seasons err:%v n:%d  Episodes err:%v n:%d\n", serr, len(seasons), eerr, len(eps))
	if len(seasons) > 0 {
		eps2, err := c.Episodes(ctx, item.ID, seasons[0].ID)
		fmt.Printf("   season %q: %d episodes err:%v\n", seasons[0].Name, len(eps2), err)
		if len(eps2) > 0 {
			it = eps2[0]
		}
	}
	// A series, with its seasons and episodes, from a library of shows.
	for _, v := range views {
		if v.CollectionType != "tvshows" {
			continue
		}
		sp, err := c.Items(ctx, emby.ItemsQuery{
			ParentID: v.ID, Recursive: true, IncludeTypes: probeTypes(v),
			SortBy: "SortName", SortOrder: "Ascending", Limit: 3,
		})
		fmt.Printf("== Shows in %q err:%v total:%d\n", v.Name, err, sp.TotalRecordCount)
		if err != nil || len(sp.Items) == 0 {
			break
		}
		show := sp.Items[0]
		seas, err := c.Seasons(ctx, show.ID)
		fmt.Printf("   %q seasons:%d err:%v\n", show.Name, len(seas), err)
		if len(seas) > 0 {
			eps, err := c.Episodes(ctx, show.ID, seas[0].ID)
			fmt.Printf("   season %q episodes:%d err:%v\n", seas[0].Name, len(eps), err)
			if len(eps) > 0 {
				e := eps[0]
				st, err := c.PlaybackWith(ctx, e.ID, emby.PlayOptions{Start: 0, AudioIndex: -1, SubtitleIndex: -2})
				if err != nil {
					fmt.Printf("   episode playback err:%v\n", err)
				} else if len(st.Sources) > 0 {
					u, m := c.PlayURL(e.ID, st.Sources[0], emby.PlayOptions{})
					fmt.Printf("   episode %q -> %s (%d streams)\n", e.Name, m, len(st.Sources[0].MediaStreams))
					if n, err := fetchHead(ctx, u); err == nil {
						fmt.Printf("   episode fetch: %d bytes\n", n)
					}
				}
			}
		}
		break
	}

	sim, err := c.Similar(ctx, item.ID, 8)
	fmt.Printf("== Similar err:%v n:%d\n", err, len(sim))
	gen, err := c.Genres(ctx, lib.ID)
	fmt.Printf("== Genres err:%v n:%d %v\n", err, len(gen), firstNames(gen, 6))
	nxt, err := c.NextUp(ctx, "", 6)
	fmt.Printf("== NextUp err:%v n:%d\n", err, len(nxt))
	res, err := c.Resume(ctx, 6)
	fmt.Printf("== Resume err:%v n:%d\n", err, len(res))

	// Playback: the file as it is, and a capped quality.
	for _, q := range []emby.Quality{emby.QualityByID("auto"), emby.QualityByID("720p-3")} {
		pb, err := c.PlaybackWith(ctx, it.ID, emby.PlayOptions{Start: 0, Quality: q, AudioIndex: -1, SubtitleIndex: -2})
		if err != nil {
			fmt.Printf("!! PlaybackInfo %s: %v\n", q.ID, err)
			continue
		}
		fmt.Printf("== PlaybackInfo %-10s session=%s sources=%d\n", q.ID, pb.PlaySessionID, len(pb.Sources))
		if len(pb.Sources) == 0 {
			continue
		}
		src := pb.Sources[0]
		url, method := c.PlayURL(it.ID, src, emby.PlayOptions{Quality: q})
		fmt.Printf("   container=%s bitrate=%d streams=%d -> %s\n", src.Container, src.Bitrate, len(src.MediaStreams), method)
		fmt.Printf("   url=%s\n", trim(url, 180))
		for _, st := range src.MediaStreams {
			if st.Type == "Subtitle" {
				fmt.Printf("   sub idx=%d ext=%v %q\n", st.Index, st.IsExternal, st.DisplayTitle)
			}
		}
		// The address must actually serve bytes.
		head, err := fetchHead(ctx, url)
		fmt.Printf("   fetch: %d bytes err=%v\n", head, err)
	}
	mt, err := c.Item(ctx, "nope")
	fmt.Printf("== 404 case: %q err=%v\n", mt.Name, err)
}

// fetchHead asks for the first 2 KB of url, as a player would.
func fetchHead(ctx context.Context, url string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Range", "bytes=0-2047")
	req.Header.Set("User-Agent", "MyEmby/1.0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode >= 300 && resp.StatusCode != 206 {
		return len(b), fmt.Errorf("http %d", resp.StatusCode)
	}
	return len(b), err
}

// probeTypes is what a library holds, as the app asks for it.
func probeTypes(v emby.View) []string {
	switch v.CollectionType {
	case "movies":
		return []string{"Movie"}
	case "tvshows":
		return []string{"Series"}
	case "boxsets":
		return []string{"BoxSet"}
	case "homevideos", "musicvideos":
		return []string{"Video"}
	}
	return []string{"Movie", "Series"}
}

func firstNames(gs []emby.Genre, n int) []string {
	var out []string
	for i, g := range gs {
		if i >= n {
			break
		}
		out = append(out, g.Name)
	}
	return out
}

func trim(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
