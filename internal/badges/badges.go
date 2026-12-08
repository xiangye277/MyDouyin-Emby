package badges

import (
	"embed"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

// The resource badges a name is matched against: the file's own name says
// what it holds — its picture, its sound, the platform that put it out — in
// the words the scene writes (2160p, DV, Atmos, NF). Rex matches those words
// with a table of patterns and shows the picture that belongs to each, and
// this is that table: the same groups, the same patterns, the same pictures.

//go:embed badges.json assets/*.webp
var files embed.FS

// Group is one family of badges, as Rex orders them.
type Group struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

// Badge is one thing a name may say it holds.
type Badge struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Group   string `json:"groupId"`
	Pattern string `json:"pattern"`
	Image   string `json:"imageURL"` // rex-badge://default/x.webp
	Style   string `json:"tagStyle"`
	Text    string `json:"textColor"`
	Border  string `json:"borderColor"`
	On      bool   `json:"isEnabled"`

	all  []condition
	none []condition
	also []condition // tokens the snapshot misses, which mean the same badge
}

// condition is one thing the pattern asks of a name: an expression to look
// for, and — for the few patterns that nest one — an expression that must not
// stand right after what was found.
type condition struct {
	re    *regexp.Regexp
	guard *regexp.Regexp
}

// holds is whether the condition is met by name: an expression found, and —
// where the pattern guards it — not immediately followed by what the guard
// forbids. A first match that the guard rejects is not the answer: the
// expression may hold further along, so the search goes on from there.
func (c condition) holds(name string) bool {
	s := name
	for {
		loc := c.re.FindStringIndex(s)
		if loc == nil {
			return false
		}
		if c.guard == nil || !c.guard.MatchString(s[loc[1]:]) {
			return true
		}
		if loc[0] >= len(s)-1 {
			return false
		}
		_, size := utf8.DecodeRuneInString(s[loc[0]:])
		if size <= 0 {
			return false
		}
		s = s[loc[0]+size:]
	}
}

// Set is the whole table: its groups in order, and its badges.
type Set struct {
	Groups []Group
	Badges []Badge
}

var (
	onceOnce sync.Once
	onceSet  *Set
	onceErr  error
)

// Default is the table Rex bundles, read once.
func Default() (*Set, error) {
	onceOnce.Do(func() {
		onceSet, onceErr = parse(files)
	})
	return onceSet, onceErr
}

func parse(fs embed.FS) (*Set, error) {
	raw, err := fs.ReadFile("badges.json")
	if err != nil {
		return nil, err
	}
	var doc struct {
		Groups  []Group `json:"groups"`
		Filters []Badge `json:"filters"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	set := &Set{Groups: doc.Groups}
	for _, b := range doc.Filters {
		if !enabled(b) {
			continue
		}
		if err := compile(&b); err != nil {
			return nil, err
		}
		set.Badges = append(set.Badges, b)
	}
	return set, nil
}

// aliases are the tokens the scene writes that the snapshot's patterns do not
// cover, which mean the platform named. Rex reads NFX and HBO Max; a release
// named the common way says NF and MAX.
var aliases = map[string][]string{
	"p-netflix": {`\bNF\b`},
	"p-max":     {`\bMAX\b`},
}

// enabled is whether the snapshot turns the badge on.
func enabled(b Badge) bool { return b.On }

// compile reads Rex's pattern as the conditions it states. Go's regexp has no
// lookahead, and every pattern Rex ships is a chain of them — "must hold this,
// must not hold that" — so each becomes a list of expressions that must match
// and a list that must not.
func compile(b *Badge) error {
	all, none := conditions(b.Pattern)
	for _, frag := range all {
		c, err := makeCondition(frag)
		if err != nil {
			return fmt.Errorf("badge %s: %w", b.ID, err)
		}
		b.all = append(b.all, c)
	}
	for _, frag := range none {
		c, err := makeCondition(frag)
		if err != nil {
			return fmt.Errorf("badge %s: %w", b.ID, err)
		}
		b.none = append(b.none, c)
	}
	for _, frag := range aliases[b.ID] {
		c, err := makeCondition(frag)
		if err != nil {
			return fmt.Errorf("badge %s alias: %w", b.ID, err)
		}
		b.also = append(b.also, c)
	}
	return nil
}

// makeCondition compiles one condition, reading a nested (?…) at its end as a
// guard on what stands after the match.
func makeCondition(frag string) (condition, error) {
	head, guard, ok := splitGuard(frag)
	re, err := regexp.Compile(head)
	if err != nil {
		return condition{}, err
	}
	c := condition{re: re}
	if ok {
		g, err := regexp.Compile(guard)
		if err != nil {
			return condition{}, err
		}
		c.guard = g
	}
	return c, nil
}

// splitGuard takes a nested (?!…) off the end of a condition: Rex's patterns
// use it to say "and what follows is not", which Go's regexp has no syntax
// for, so the condition keeps the guard and tests it after its own match.
func splitGuard(frag string) (head, guard string, ok bool) {
	if !strings.HasSuffix(frag, ")") {
		return frag, "", false
	}
	if i := strings.LastIndex(frag, "(?!"); i >= 0 && closesAtEnd(frag, i) {
		return strings.TrimSuffix(frag[:i], "^"), frag[i+3 : len(frag)-1], true
	}
	return frag, "", false
}

// closesAtEnd is whether the group opening at i runs to the end of s.
func closesAtEnd(s string, i int) bool {
	depth := 0
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return j == len(s)-1
			}
		}
	}
	return false
}

// conditions splits a chain of lookaheads into what must and must not match,
// putting the fragment's inner expression under (?i) as the chain's flag says.
func conditions(p string) (all, none []string) {
	caseless := strings.HasPrefix(p, "(?i)")
	p = strings.TrimPrefix(p, "(?i)")
	p = strings.TrimPrefix(p, "^")
	for {
		switch {
		case strings.HasPrefix(p, "(?="):
			inner, rest := takeGroup(p[3:])
			all = append(all, wrap(inner, caseless))
			p = rest
		case strings.HasPrefix(p, "(?!"):
			inner, rest := takeGroup(p[3:])
			none = append(none, wrap(inner, caseless))
			p = rest
		default:
			if strings.TrimSpace(p) != "" {
				all = append(all, wrap(p, caseless))
			}
			return all, none
		}
	}
}

// takeGroup reads one parenthesised expression off s, the text inside it and
// what follows it.
func takeGroup(s string) (inner, rest string) {
	depth := 1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return s[:i], s[i+1:]
			}
		}
	}
	return s, ""
}

// wrap strips the leading ".*" a lookahead carries only to say "anywhere",
// and sets the flag the chain carried.
func wrap(frag string, caseless bool) string {
	frag = strings.TrimPrefix(frag, ".*")
	if caseless {
		return "(?i)" + frag
	}
	return frag
}

// Match is the badges name holds, one per group, in the table's order.
func (s *Set) Match(name string) []Badge {
	if s == nil || name == "" {
		return nil
	}
	taken := map[string]bool{}
	var out []Badge
	for _, b := range s.Badges {
		if taken[b.Group] {
			continue
		}
		if b.holds(name) {
			taken[b.Group] = true
			out = append(out, b)
		}
	}
	return out
}

// holds is whether every condition the badge states is met by name, or one of
// the tokens the snapshot misses is.
func (b Badge) holds(name string) bool {
	ok := true
	for _, c := range b.all {
		if !c.holds(name) {
			ok = false
			break
		}
	}
	if ok {
		for _, c := range b.none {
			if c.holds(name) {
				ok = false
				break
			}
		}
	}
	if ok {
		return true
	}
	for _, c := range b.also {
		if c.holds(name) {
			return true
		}
	}
	return false
}

// Picture is the badge's drawing, and whether it is there.
func (b Badge) Picture() ([]byte, bool) {
	name := b.Image
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	raw, err := files.ReadFile("assets/rex-default-badge-" + name)
	if err != nil {
		return nil, false
	}
	return raw, true
}

// Groups returns the table's groups in order, with the badges each holds.
func (s *Set) Grouped(name string) []Badged {
	if s == nil {
		return nil
	}
	got := s.Match(name)
	byGroup := map[string]Badge{}
	for _, b := range got {
		byGroup[b.Group] = b
	}
	out := make([]Badged, 0, len(s.Groups))
	for _, g := range s.Groups {
		if b, ok := byGroup[g.ID]; ok {
			out = append(out, Badged{Group: g, Badge: b})
		}
	}
	return out
}

// Badged is a badge beside the group it belongs to, in the table's order.
type Badged struct {
	Group Group
	Badge Badge
}

// Names is the matched badges' names, for a tooltip or a test.
func (s *Set) Names(name string) []string {
	got := s.Match(name)
	out := make([]string, len(got))
	for i, b := range got {
		out[i] = b.Name
	}
	sort.Strings(out)
	return out
}
