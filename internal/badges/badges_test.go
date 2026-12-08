package badges

import (
	"strings"
	"testing"
)

// TestEveryBadgeLoads: the table Rex ships is read whole — its groups in
// order, and a badge in every one of them.
func TestEveryBadgeLoads(t *testing.T) {
	set, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Groups) != 7 {
		t.Fatalf("the table has %d groups", len(set.Groups))
	}
	if len(set.Badges) != 41 {
		t.Fatalf("the table has %d badges", len(set.Badges))
	}
	want := []string{"gr", "gq", "gv", "ga", "gc", "gco", "gp"}
	for i, g := range set.Groups {
		if g.ID != want[i] {
			t.Errorf("group %d is %s, want %s", i, g.ID, want[i])
		}
	}
	for _, b := range set.Badges {
		if raw, ok := b.Picture(); !ok || len(raw) == 0 {
			t.Errorf("%s has no picture", b.ID)
		}
	}
}

// TestARemuxReadsAsItsParts: a name in the scene's words reads as the badges
// it says: its picture, its transfer, its sound, its channels, its codec.
func TestARemuxReadsAsItsParts(t *testing.T) {
	set, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	name := "Movie.2023.2160p.BluRay.REMUX.HEVC.DV.TrueHD.Atmos.7.1-FGT.mkv"
	got := set.Names(name)
	// Remux and BluRay are one group: a remux is not also called a BluRay.
	for _, want := range []string{"4K", "Remux", "Atmos + Vision", "7.1", "x265"} {
		if !contains(got, want) {
			t.Errorf("%q does not read %q: %v", name, want, got)
		}
	}
}

// TestOneBadgePerGroup: the groups are alternatives, so a name takes one
// badge from each and never two.
func TestOneBadgePerGroup(t *testing.T) {
	set, _ := Default()
	name := "Show.S01E01.1080p.WEB-DL.DDP5.1.H.264-NTb.mkv"
	grouped := set.Grouped(name)
	seen := map[string]bool{}
	for _, g := range grouped {
		if seen[g.Group.ID] {
			t.Errorf("two badges of %s", g.Group.Name)
		}
		seen[g.Group.ID] = true
	}
	if !contains(set.Names(name), "1080p") {
		t.Errorf("1080p is not read: %v", set.Names(name))
	}
	if contains(set.Names(name), "4K") {
		t.Error("a 1080p name read as 4K")
	}
}

// TestThePlatformIsOnTheName: the scene writes the platform on the name, and
// that is what the badges read.
func TestThePlatformIsOnTheName(t *testing.T) {
	set, _ := Default()
	cases := map[string]string{
		"Show.S02.2160p.NF.WEB-DL.DDP5.1.Atmos.x265.mkv":   "Netflix",
		"Show.S02.2160p.ATVP.WEB-DL.DDP5.1.Atmos.x265.mkv": "Apple TV+",
		"Show.S02.2160p.DSNP.WEB-DL.DDP5.1.Atmos.x265.mkv": "Disney+",
		"Show.S02.2160p.MAX.WEB-DL.DD5.1.H.264.mkv":        "HBO Max",
		"Show.S02.1080p.AMZN.WEB-DL.AAC2.0.H.264.mkv":      "Prime Video",
		"Show.S02.1080p.CR.WEB-DL.AAC2.0.H.264.mkv":        "Crunchyroll",
	}
	for name, want := range cases {
		if !contains(set.Names(name), want) {
			t.Errorf("%q does not read %q: %v", name, want, set.Names(name))
		}
	}
}

// TestAPlainNameReadsNothing: a file named the way a library names it says
// nothing about its picture, so no badge is claimed.
func TestAPlainNameReadsNothing(t *testing.T) {
	set, _ := Default()
	for _, name := range []string{"隐剑鬼爪.2004 - 37.2G.strm", "火旺 (2026) {tmdb-261305}", ""} {
		if got := set.Names(name); len(got) != 0 {
			t.Errorf("%q reads %v", name, got)
		}
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if strings.EqualFold(s, want) {
			return true
		}
	}
	return false
}
