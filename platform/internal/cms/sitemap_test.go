package cms

import (
	"testing"
	"time"
)

// The «en» landing reaches the sitemap as the section route /en: it must not duplicate the /en
// alternate of «/» nor invent /en/en. Spanish slugs starting with «en-» keep their /en variant.
func TestSitemapURLsSinDuplicarEn(t *testing.T) {
	fecha := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	urls := sitemapURLs("https://grscup.com",
		[]string{"/", "/en", "/en/", "/publico", "/en-directo", "/oculta", "/publico"},
		map[string]time.Time{"/publico": fecha},
		map[string]bool{"/oculta": true},
		map[string]bool{"/en-directo": true},
		time.Time{})
	quiere := []string{
		"https://grscup.com/", "https://grscup.com/en",
		"https://grscup.com/publico", "https://grscup.com/en/publico",
		"https://grscup.com/en-directo", "https://grscup.com/en/en-directo",
	}
	if len(urls) != len(quiere) {
		t.Fatalf("sitemapURLs = %d URLs %v, se esperaban %d %v", len(urls), urls, len(quiere), quiere)
	}
	for i, u := range urls {
		if u.Loc != quiere[i] {
			t.Errorf("urls[%d].Loc = %q, se esperaba %q", i, u.Loc, quiere[i])
		}
	}
	// /en appears once, as the English alternate of the home, with its hreflang trio.
	home := urls[1]
	if len(home.Links) != 3 || home.Links[1].Hreflang != "en" || home.Links[1].Href != "https://grscup.com/en" {
		t.Errorf("alternates de /en = %+v", home.Links)
	}
	if urls[2].Lastmod != "2026-12-01" || urls[4].Lastmod != "" {
		t.Errorf("lastmod = %q / %q, se esperaba 2026-12-01 y vacío (sinFecha)", urls[2].Lastmod, urls[4].Lastmod)
	}
}
