package cms

import (
	"encoding/xml"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// sitemapRutas are the public routes of the web (Figma 20 · arquitectura SEO), in Spanish; every entry is written
// twice (es and /en) with its hreflang trio. Published pages, blog posts, sections and the public athlete profiles
// are added from the database; routes marked not indexable in «seo» are left out.
var sitemapRutas = []string{"/", "/categorias-de-peso", "/marcas-minimas", "/reglamento", "/preguntas-frecuentes",
	"/atletas", "/comparador", "/participantes", "/horarios", "/entradas", "/sorteo", "/en-directo", "/resultados", "/resultados/2025",
	"/ediciones/2025", "/publico", "/patrocinadores", "/galeria", "/voluntarios", "/como-llegar",
	"/donde-dormir-y-comer", "/mapa-de-accesos", "/blog", "/privacidad", "/terminos", "/cookies", "/consentimiento-datos",
	"/politica-concurso", "/alta-atleta"}

var origenRe = regexp.MustCompile(`^https://[a-z0-9.-]+$`)

type smLink struct {
	Rel      string `xml:"rel,attr"`
	Hreflang string `xml:"hreflang,attr"`
	Href     string `xml:"href,attr"`
}

type smURL struct {
	Loc     string   `xml:"loc"`
	Lastmod string   `xml:"lastmod,omitempty"`
	Links   []smLink `xml:"xhtml:link"`
}

type urlset struct {
	XMLName xml.Name `xml:"urlset"`
	NS      string   `xml:"xmlns,attr"`
	XHTML   string   `xml:"xmlns:xhtml,attr"`
	URLs    []smURL  `xml:"url"`
}

// registerSitemap: GET /api/sitemap?competicion={slug}[&origen=https://host] → sitemap.xml (cache 1 h).
func (s *Svc) registerSitemap() {
	s.a.Mux.HandleFunc("GET /api/sitemap", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		q := r.URL.Query()
		c, err := s.comps.Public(ctx, q.Get("competicion"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		cid := c.ID
		origen := q.Get("origen")
		if !origenRe.MatchString(origen) {
			origen = "https://grscup.com"
		}
		rows, err := s.a.DB.Query(ctx, `SELECT CASE WHEN tipo = 'blog' THEN '/blog/' ELSE '/' END || slug, updated_at, false FROM paginas WHERE competition_id = $1 AND `+visible+`
			UNION ALL SELECT '/' || pagina, max(updated_at), false FROM secciones WHERE competition_id = $1 AND pagina NOT IN ('home', 'en') AND publicado IS NOT NULL GROUP BY pagina
			UNION ALL SELECT '/', max(updated_at), false FROM secciones WHERE competition_id = $1 AND pagina = 'home' AND publicado IS NOT NULL HAVING count(*) > 0
			UNION ALL SELECT '/preguntas-frecuentes', max(updated_at), false FROM faq WHERE competition_id = $1 AND publicada HAVING count(*) > 0
			UNION ALL SELECT ruta, updated_at, true FROM seo WHERE competition_id = $1 AND NOT indexable`, cid)
		if err != nil {
			s.a.Log.Error("sitemap", "err", err)
			http.Error(w, "sitemap no disponible", http.StatusServiceUnavailable)
			return
		}
		rutas := append([]string{}, sitemapRutas...)
		lastmod, noindex := map[string]time.Time{}, map[string]bool{}
		// Athlete profiles have no date of their own here: no <lastmod> (better none than an invented one).
		sinFecha := map[string]bool{}
		var ultimo time.Time // routes with no dated content of their own: the latest content change
		for rows.Next() {
			var ruta string
			var at time.Time
			var ni bool
			if err := rows.Scan(&ruta, &at, &ni); err != nil {
				continue
			}
			if ni {
				noindex[ruta] = true
				continue
			}
			rutas = append(rutas, ruta)
			lastmod[ruta] = at
			if at.After(ultimo) {
				ultimo = at
			}
		}
		rows.Close()
		// Public athlete profiles (the athletes service applies its own rule: confirmed, visible and, for minors, the
		// guardian's authorisation). They are the bulk of the index and were not in the sitemap. If the service does
		// not answer, the sitemap goes out without them (a hint, not a removal list) instead of failing as a whole.
		var atletas []struct {
			Slug    string `json:"slug"`
			Publico bool   `json:"publico"`
		}
		if err := s.athSvc.Do(ctx, http.MethodGet, "/internal/competiciones/"+cid.String()+"/atletas", nil, &atletas); err != nil {
			s.a.Log.Warn("sitemap sin atletas", "err", err)
		}
		for _, a := range atletas {
			if a.Publico && a.Slug != "" {
				rutas = append(rutas, "/atletas/"+a.Slug)
				sinFecha["/atletas/"+a.Slug] = true
			}
		}
		out := urlset{NS: "http://www.sitemaps.org/schemas/sitemap/0.9", XHTML: "http://www.w3.org/1999/xhtml",
			URLs: sitemapURLs(origen, rutas, lastmod, noindex, sinFecha, ultimo)}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write([]byte(xml.Header))
		_ = xml.NewEncoder(w).Encode(out)
	})
}

// sitemapURLs writes every Spanish route twice (es and its /en variant) with the hreflang trio.
// Routes already under /en are skipped whatever their source: /en is the English variant of «/»,
// so taking it as a Spanish route duplicated /en and invented the nonexistent /en/en.
func sitemapURLs(origen string, rutas []string, lastmod map[string]time.Time, noindex, sinFecha map[string]bool, ultimo time.Time) []smURL {
	var urls []smURL
	vistos := map[string]bool{}
	for _, ruta := range rutas {
		if vistos[ruta] || noindex[ruta] || ruta == "/en" || strings.HasPrefix(ruta, "/en/") {
			continue
		}
		vistos[ruta] = true
		en := "/en" + ruta
		if ruta == "/" {
			en = "/en"
		}
		alt := []smLink{{"alternate", "es", origen + ruta}, {"alternate", "en", origen + en}, {"alternate", "x-default", origen + ruta}}
		fecha := ultimo
		if at, ok := lastmod[ruta]; ok {
			fecha = at
		}
		for _, loc := range []string{ruta, en} {
			u := smURL{Loc: origen + loc, Links: alt}
			if !sinFecha[ruta] && !fecha.IsZero() {
				u.Lastmod = fecha.Format("2006-01-02")
			}
			urls = append(urls, u)
		}
	}
	return urls
}
