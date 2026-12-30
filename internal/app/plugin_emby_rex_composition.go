package app

import (
	"sort"
	"strings"

	"douyin/internal/plugin"
)

// Roles describe what a shelf does, not its translated title or its position
// among other shelves. Module types are also the contract with the home feed.
type embyRexSectionRole string

const (
	rexRoleWorks      embyRexSectionRole = "works"
	rexRoleResume     embyRexSectionRole = "resume"
	rexRoleNextUp     embyRexSectionRole = "nextup"
	rexRoleLatest     embyRexSectionRole = "latest"
	rexRoleFavorites  embyRexSectionRole = "favorites"
	rexRoleLibraries  embyRexSectionRole = "librarylist"
	rexRoleCollection embyRexSectionRole = "collection"
	rexRoleTrending   embyRexSectionRole = "rex-trending"
	rexRoleTopRated   embyRexSectionRole = "rex-top-rated"
	rexRoleCalendar   embyRexSectionRole = "rex-calendar"
)

func embyRexSectionRoleFor(sec plugin.FeedSection) embyRexSectionRole {
	// A row of list-entry cards must retain every entry's own navigation. It
	// is not one collection preview, even when the row also has a More route.
	if embyRexOnlyListEntries(sec.Cards) {
		return rexRoleLibraries
	}
	kind := strings.ToLower(strings.TrimSpace(sec.Type))
	switch kind {
	case "resume":
		return rexRoleResume
	case "nextup":
		return rexRoleNextUp
	case "latest":
		return rexRoleLatest
	case "favorites":
		return rexRoleFavorites
	case "librarylist":
		return rexRoleLibraries
	case "rex-trending", "rex-top-rated", "rex-calendar":
		return embyRexSectionRole(kind)
	}
	switch kind {
	case "collection", "playlist":
		return rexRoleCollection
	}
	id := strings.ToLower(strings.TrimSpace(sec.ID))
	for _, role := range []embyRexSectionRole{rexRoleTrending, rexRoleTopRated, rexRoleCalendar} {
		prefix := "rex:" + strings.TrimPrefix(string(role), "rex-")
		if id == prefix || strings.HasPrefix(id, prefix+":") {
			return role
		}
	}
	return rexRoleWorks
}

func embyRexOnlyListEntries(cards []plugin.CatalogCard) bool {
	if len(cards) == 0 {
		return false
	}
	for _, card := range cards {
		if card.ContentKind != plugin.ContentKindList {
			return false
		}
	}
	return true
}

func embyRexDefaultCardStyle(sec plugin.FeedSection, featured bool) embyRexCardStyle {
	switch sec.Type {
	case "cinema":
		return rexPoster
	case "weekly":
		return rexList
	case "daily-animation":
		return rexWall
	case "immersive":
		return rexFeature
	}
	var style embyRexCardStyle
	switch embyRexSectionRoleFor(sec) {
	case rexRoleResume:
		style = rexWatch
	case rexRoleNextUp, rexRoleCalendar:
		style = rexLandscape
	case rexRoleFavorites:
		style = rexCollage
	case rexRoleLibraries:
		style = rexCover
	case rexRoleCollection:
		style = rexStack
	case rexRoleTrending:
		style = rexFeature
	case rexRoleTopRated:
		// This preserves the provider's order without labelling it as library
		// order or inventing numeric ranks for unranked module results.
		style = rexList
	case rexRoleLatest:
		switch embyRexLatestKind(sec) {
		case "episode":
			style = rexList
		case "series":
			style = rexPoster
		default:
			style = rexPoster
			if featured || embyRexWideSection(sec) {
				style = rexLandscape
			}
		}
	default:
		style = rexPoster
		if embyRexWideSection(sec) {
			style = rexLandscape
		}
	}
	return embyRexSafeAutomaticStyle(sec, style)
}

func embyRexWideSection(sec plugin.FeedSection) bool {
	for _, aspect := range []string{sec.CardAspect, sec.Aspect} {
		switch strings.ToLower(strings.TrimSpace(aspect)) {
		case "16:9", "landscape", "wide":
			return true
		}
	}
	return false
}

// A library's real item kinds distinguish movie, series and episode shelves.
// Unknown or mixed metadata is not guessed from names such as "TV" or "电影".
func embyRexLatestKind(sec plugin.FeedSection) string {
	kind := ""
	for _, card := range sec.Cards {
		current := strings.ToLower(strings.TrimSpace(card.ContentKind))
		switch current {
		case "":
			continue
		case "tv", "season":
			current = "series"
		case "movie", "series", "episode":
		default:
			return "mixed"
		}
		if kind != "" && kind != current {
			return "mixed"
		}
		kind = current
	}
	return kind
}

func embyRexLibraryCompositionKey(sec plugin.FeedSection) string {
	if embyRexSectionRoleFor(sec) != rexRoleLatest {
		return ""
	}
	if more := strings.TrimSpace(sec.More); strings.HasPrefix(more, "lib:") && len(more) > len("lib:") {
		return more
	}
	if id := strings.TrimSpace(sec.ID); strings.HasPrefix(id, "latest:") && len(id) > len("latest:") {
		return "lib:" + strings.TrimPrefix(id, "latest:")
	}
	return ""
}

// Each semantic family has an intentional rhythm. Only library identity is
// sorted, never cards or feed sections: reordering rows, translating titles or
// inserting playback/module rows cannot rotate an existing library's style.
// Changing the set of libraries may change its family's composition, as with
// any new page layout; there is no random/hash style assignment or saved state.
func embyRexHomeComposition(sections []plugin.FeedSection) map[string]embyRexCardStyle {
	identities := make(map[string]string)
	for _, sec := range sections {
		key := embyRexLibraryCompositionKey(sec)
		if key == "" {
			continue
		}
		kind := embyRexLatestKind(sec)
		if previous, exists := identities[key]; exists && previous != kind {
			if kind == "" {
				continue
			}
			if previous != "" {
				kind = "mixed"
			}
		}
		identities[key] = kind
	}
	groups := make(map[string][]string)
	for key, kind := range identities {
		groups[kind] = append(groups[kind], key)
	}
	plan := make(map[string]embyRexCardStyle)
	for kind, ordered := range groups {
		sort.Strings(ordered)
		palette := []embyRexCardStyle{rexPoster, rexLandscape, rexWall, rexFeature}
		switch kind {
		case "movie":
			palette = []embyRexCardStyle{rexLandscape, rexPoster, rexWall, rexFeature}
		case "series":
			palette = []embyRexCardStyle{rexPoster, rexLandscape, rexList, rexFeature}
		case "episode":
			palette = []embyRexCardStyle{rexList, rexLandscape}
		}
		for i, key := range ordered {
			plan[key] = palette[i%len(palette)]
		}
	}
	return plan
}

func embyRexHomeCompositionStyle(sec plugin.FeedSection, featured bool, sections []plugin.FeedSection) embyRexCardStyle {
	if key := embyRexLibraryCompositionKey(sec); key != "" {
		if style, ok := embyRexHomeComposition(sections)[key]; ok {
			return embyRexSafeAutomaticStyle(sec, style)
		}
	}
	return embyRexDefaultCardStyle(sec, featured)
}

func embyRexSafeAutomaticStyle(sec plugin.FeedSection, style embyRexCardStyle) embyRexCardStyle {
	switch style {
	case rexWall, rexCollage:
		if len(sec.Cards) < 4 {
			return rexPoster
		}
	case rexStack:
		if strings.TrimSpace(sec.More) == "" {
			return rexPoster
		}
	}
	return style
}
