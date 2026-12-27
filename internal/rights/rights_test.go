package rights

import (
	"strings"
	"testing"
)

func TestTermsAreNotGuessed(t *testing.T) {
	const commons, tube = "https://commons.wikimedia.org/wiki/File:A.webm", "https://www.youtube.com/watch?v=a"
	for _, tc := range []struct {
		terms, source, kind string
		allowed, credit     bool
	}{
		{"", tube, "", false, false},
		{"Standard YouTube License", tube, "", false, false},
		{"Creative Commons Attribution license (reuse allowed)", tube, "", false, false}, // named by the uploader
		{"Pexels License · https://www.pexels.com/license/", "https://www.pexels.com/video/1/", Pexels, true, false},
		{"Pexels License", tube, "", false, false},
		{"Pixabay Content License · https://pixabay.com/service/license-summary/", "https://pixabay.com/videos/1/", Pixabay, true, false},
		{"CC0 · https://creativecommons.org/publicdomain/zero/1.0/", commons, CC0, true, false},
		{"Public domain", commons, Public, true, false},
		{"CC BY 4.0 · https://creativecommons.org/licenses/by/4.0/", commons, CCBY, true, true},
		{"CC BY-SA 4.0 · https://creativecommons.org/licenses/by-sa/4.0/", commons, CCBYSA, false, true},
		{"CC BY-NC 2.0", commons, "cc-nc", false, false},
		{"CC BY-ND 2.0", commons, "cc-nd", false, false},
		{"All rights reserved", commons, "", false, false},
	} {
		p := Decide(tc.terms, tc.source, nil)
		if p.Kind != tc.kind || p.Allowed != tc.allowed || p.Attribution != tc.credit || p.Allowed == (p.Reason != "") {
			t.Errorf("%q: %+v", tc.terms, p)
		}
	}
}

func TestOwnerDecidesForTheBrand(t *testing.T) {
	g := Grant{Kind: Press, Proof: "https://example.org/press", Platforms: []string{"youtube"}, Attribution: true}
	if err := g.Check([]string{"youtube", "tiktok"}); err != nil {
		t.Fatal(err)
	}
	p := Decide("", "https://www.youtube.com/watch?v=a", &g)
	if !p.Allowed || p.Covers("youtube") != "" || !strings.Contains(p.Covers("youtube", "tiktok"), "youtube") || p.Credit("Studio", "Trailer") != "Studio, Trailer" {
		t.Fatalf("%+v", p)
	}
	// A withdrawn permission is stronger than a free licence on the page.
	if p = Decide("CC0", "https://commons.wikimedia.org/x", &Grant{Kind: Denied}); p.Allowed || p.Covers() == "" {
		t.Fatalf("%+v", p)
	}
	for _, bad := range []Grant{{Kind: "cc0"}, {Kind: Contract}, {Kind: Press, Proof: "abc"}, {Kind: Own, Platforms: []string{"x"}}} {
		if bad.Check([]string{"youtube"}) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}
