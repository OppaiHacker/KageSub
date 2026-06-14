package library

import "testing"

func TestParseName(t *testing.T) {
	cases := []struct {
		in      string
		slug    string
		episode int
	}{
		{"[SubsGroup] Sword Art Online - 01 [1080p].mkv", "sword_art_online", 1},
		{"Attack.on.Titan.S04E12.1080p.WEB-DL.x265.mkv", "attack_on_titan", 12},
		{"My_Hero_Academia_Ep05_720p.mp4", "my_hero_academia", 5},
		{"[Group] Frieren - 028 (1080p) [HEVC].mkv", "frieren", 28},
		{"Spirited Away (2001) 1080p BluRay.mkv", "spirited_away", 0},
		{"Naruto Shippuden E220.mkv", "naruto_shippuden", 220},
	}
	for _, c := range cases {
		slug, ep := ParseName(c.in)
		if slug != c.slug || ep != c.episode {
			t.Errorf("ParseName(%q) = (%q,%d), want (%q,%d)", c.in, slug, ep, c.slug, c.episode)
		}
	}
}

func TestTranslatedTarget(t *testing.T) {
	series, name := TranslatedTarget("[G] Sword Art Online - 02 [1080p].mp4")
	if series != "sword_art_online" {
		t.Errorf("series = %q", series)
	}
	if name != "sword_art_online_ep2.mp4" {
		t.Errorf("name = %q", name)
	}

	// Grouping: two episodes of the same series share a folder slug.
	s1, _ := TranslatedTarget("[A] Sword Art Online - 01 [720p].mkv")
	s2, _ := TranslatedTarget("Sword.Art.Online.S01E02.1080p.mkv")
	if s1 != s2 {
		t.Errorf("same series should group: %q vs %q", s1, s2)
	}

	// Movie (no episode) keeps a stable single-file name.
	ms, mn := TranslatedTarget("Spirited Away (2001) 1080p.mkv")
	if ms != "spirited_away" || mn != "spirited_away.mkv" {
		t.Errorf("movie target = (%q,%q)", ms, mn)
	}
}
