package athletes

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/events"
	"github.com/jaivial/grweb/platform/pkg/httpx"
	"github.com/jaivial/grweb/platform/pkg/ipfgl"
	"github.com/jaivial/grweb/platform/pkg/problem"
	"github.com/jaivial/grweb/platform/pkg/ratelimit"
)

// Comparador de atletas (Figma «Web · /comparador · Desktop|Tablet|Móvil»): only athletes with a public profile,
// «mostrar marcas» on and the three best lifts filled in can be compared. The photo follows the /atletas rule
// (image consent and, for minors, the guardian's authorisation); without it the web paints the initials.

// eventoComparador is the public SSE event that tells open /comparador pages to reload (no personal data).
const eventoComparador = "atletas.comparador"

// tamPagina is the maximum page size of the comparador table (Figma: 15 per page).
const tamPagina = 15

// comparador.go — /comparador (Figma «Web · /comparador»): athletes whose public profile shows the three best lifts.

// AtletaComparable is one athlete of the comparador.
type AtletaComparable struct {
	Slug      string   `json:"slug"`
	Nombre    string   `json:"nombre"`
	Apellidos string   `json:"apellidos"`
	Iniciales string   `json:"iniciales"`
	Club      string   `json:"club"`
	Ciudad    string   `json:"ciudad"`
	Sexo      string   `json:"sexo"`
	Categoria string   `json:"categoria"`
	Nivel     string   `json:"nivel" doc:"aep2, aep3 o vacío"`
	FotoURL   string   `json:"fotoUrl" doc:"Vacío sin foto o sin autorización de imagen (→ iniciales)"`
	FocalX    int16    `json:"focalX"`
	FocalY    int16    `json:"focalY"`
	SQ        float64  `json:"sq"`
	BP        float64  `json:"bp"`
	DL        float64  `json:"dl"`
	Total     float64  `json:"total"`
	GL        *float64 `json:"gl,omitempty" doc:"Puntos IPF GL (clásico) con el peso de su categoría; sin categoría válida no se calcula"`
}

// ListaComparador is GET …/comparador/atletas.
type ListaComparador struct {
	Total   int                `json:"total"`
	Pagina  int                `json:"pagina"`
	Paginas int                `json:"paginas"`
	Atletas []AtletaComparable `json:"atletas"`
}

// ParComparador is GET …/comparador: the two athletes and the winner of each lift («a», «b» or «empate»).
type ParComparador struct {
	A       AtletaComparable  `json:"a"`
	B       AtletaComparable  `json:"b"`
	Ganador map[string]string `json:"ganador" doc:"sq, bp, dl, total, gl → a | b | empate (gl vacío si falta en alguno)"`
}

// comparable: public profile with the three best lifts shown.
func (r row) comparable(d time.Time) bool {
	return r.publico(d) && r.MostrarMarcas && r.MarcaSQ != nil && r.MarcaBP != nil && r.MarcaDL != nil
}

// glComparador fills the GL of each athlete with ipfgl.PuntosCategoria (bodyweight of the weight class, not the
// one in the profile). The values live in a Redis hash per competition (field «sexo|categoría|total»): a field
// depends only on its key, so it never goes stale and is computed only the first time that result shows up.
func (s *Svc) glComparador(ctx context.Context, cid uuid.UUID, out []AtletaComparable) {
	campo := func(a AtletaComparable) string {
		return a.Sexo + "|" + a.Categoria + "|" + strconv.FormatFloat(a.Total, 'f', -1, 64)
	}
	var guardados []any
	clave := s.a.Keys.Of("gl", "comparador", cid.String())
	if s.a.Redis != nil && len(out) > 0 {
		campos := make([]string, len(out))
		for i, a := range out {
			campos[i] = campo(a)
		}
		guardados, _ = s.a.Redis.HMGet(ctx, clave, campos...).Result()
	}
	nuevos := map[string]any{}
	for i := range out {
		if i < len(guardados) {
			if t, ok := guardados[i].(string); ok {
				if g, err := strconv.ParseFloat(t, 64); err == nil {
					out[i].GL = &g
				}
				continue // "" = stored as «cannot be scored»
			}
		}
		v := ""
		if g, ok := ipfgl.PuntosCategoria(out[i].Total, out[i].Categoria, out[i].Sexo); ok {
			out[i].GL, v = &g, strconv.FormatFloat(g, 'f', 2, 64)
		}
		nuevos[campo(out[i])] = v
	}
	if s.a.Redis != nil && len(nuevos) > 0 {
		p := s.a.Redis.TxPipeline()
		p.HSet(ctx, clave, nuevos)
		p.Expire(ctx, clave, 30*24*time.Hour)
		_, _ = p.Exec(ctx) // the cache is an optimisation
	}
}

func (r row) comparador(d time.Time) AtletaComparable {
	t := *r.MarcaSQ + *r.MarcaBP + *r.MarcaDL
	ini := ""
	if n := []rune(r.Nombre); len(n) > 0 {
		ini += string(n[0])
	}
	if n := []rune(r.Apellidos); len(n) > 0 {
		ini += string(n[0])
	}
	return AtletaComparable{Slug: r.Slug, Nombre: r.Nombre, Apellidos: r.Apellidos, Iniciales: strings.ToUpper(ini), Club: r.Club, Ciudad: r.Ciudad,
		Sexo: r.Sexo, Categoria: r.Categoria, Nivel: r.Prueba, FotoURL: r.fotoPublica(d), FocalX: r.FocalX, FocalY: r.FocalY,
		SQ: *r.MarcaSQ, BP: *r.MarcaBP, DL: *r.MarcaDL, Total: t}
}

// comparables is every comparable athlete of the competition, best first (GL, then total). Cached with the
// public content version, so any profile change (area, backoffice) refreshes it.
func (s *Svc) comparables(ctx context.Context, cid uuid.UUID) ([]AtletaComparable, error) {
	return cached(ctx, s, cid, "comparador", func() ([]AtletaComparable, error) {
		d := s.compDate(ctx, cid)
		list, err := listRows(ctx, s.a.DB, `a.competition_id = $1 AND a.estado = 'confirmado' AND p.mostrar_marcas
			AND p.marca_sq IS NOT NULL AND p.marca_bp IS NOT NULL AND p.marca_dl IS NOT NULL`, cid)
		if err != nil {
			return nil, err
		}
		out := make([]AtletaComparable, 0, len(list))
		for _, r := range list {
			if r.comparable(d) {
				out = append(out, r.comparador(d))
			}
		}
		s.glComparador(ctx, cid, out)
		sort.SliceStable(out, func(i, j int) bool {
			gi, gj := -1.0, -1.0
			if out[i].GL != nil {
				gi = *out[i].GL
			}
			if out[j].GL != nil {
				gj = *out[j].GL
			}
			if gi != gj {
				return gi > gj
			}
			if out[i].Total != out[j].Total {
				return out[i].Total > out[j].Total
			}
			return out[i].Apellidos < out[j].Apellidos
		})
		return out, nil
	})
}

// sinAcentos folds the Spanish accents for the search box («gomez» finds «Gómez»).
var sinAcentos = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n", "à", "a", "è", "e", "ò", "o", "ç", "c")

func plegar(s string) string { return sinAcentos.Replace(strings.ToLower(strings.TrimSpace(s))) }

func ganador(a, b float64) string {
	switch {
	case a > b:
		return "a"
	case b > a:
		return "b"
	}
	return "empate"
}

func (s *Svc) registerComparador() {
	api := s.a.API
	pub := "/api/competiciones/{slug}/comparador"
	cache := "public, max-age=15"

	type listIn struct {
		Slug      string `path:"slug" pattern:"^[a-z0-9-]{2,41}$"`
		Q         string `query:"q" maxLength:"60" doc:"Nombre, apellidos o club (sin distinguir acentos)"`
		Nivel     string `query:"nivel" enum:"aep2,aep3," doc:"Nivel AEP"`
		Sexo      string `query:"sexo" enum:"F,M,"`
		Categoria string `query:"categoria" maxLength:"6" doc:"Categoría de peso («-83», «+84»)"`
		Pagina    int    `query:"pagina" minimum:"1" default:"1"`
		Tam       int    `query:"tam" minimum:"1" maximum:"15" default:"15"`
	}
	type listOut struct {
		CacheControl string `header:"Cache-Control"`
		Body         ListaComparador
	}
	huma.Register(api, huma.Operation{OperationID: "comparador-atletas", Method: http.MethodGet, Path: pub + "/atletas", Summary: "Atletas comparables (con marcas), paginados", Tags: tagPub},
		func(ctx context.Context, in *listIn) (*listOut, error) {
			c, err := s.comps.Public(ctx, in.Slug)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(in.Q) != "" {
				// the search box refetches on every keystroke pause: 60 searches a minute per network
				if r, _ := ratelimit.Allow(ctx, s.a.Redis, s.a.Keys.Of("rl", "comparador", httpx.ClientIPFrom(ctx)), 60, time.Minute); !r.Allowed {
					return nil, problem.TooMany("Demasiadas búsquedas seguidas. Espera un momento.")
				}
			}
			todos, err := s.comparables(ctx, c.ID)
			if err != nil {
				return nil, err
			}
			q := plegar(in.Q)
			fil := make([]AtletaComparable, 0, len(todos))
			for _, a := range todos {
				if (in.Nivel != "" && a.Nivel != in.Nivel) || (in.Sexo != "" && a.Sexo != in.Sexo) || (in.Categoria != "" && a.Categoria != in.Categoria) {
					continue
				}
				if q != "" && !strings.Contains(plegar(a.Nombre+" "+a.Apellidos+" "+a.Club), q) {
					continue
				}
				fil = append(fil, a)
			}
			tam := min(max(in.Tam, 1), tamPagina)
			o := ListaComparador{Total: len(fil), Pagina: max(in.Pagina, 1), Paginas: max((len(fil)+tam-1)/tam, 1)}
			o.Pagina = min(o.Pagina, o.Paginas)
			ini := (o.Pagina - 1) * tam
			o.Atletas = fil[ini:min(ini+tam, len(fil))]
			return &listOut{CacheControl: cache, Body: o}, nil
		})

	type parIn struct {
		Slug string `path:"slug" pattern:"^[a-z0-9-]{2,41}$"`
		A    string `query:"a" maxLength:"90" doc:"Slug del atleta A (vacío → el mejor por GL)"`
		B    string `query:"b" maxLength:"90" doc:"Slug del atleta B (vacío → el siguiente mejor de la categoría de A)"`
	}
	type parOut struct {
		CacheControl string `header:"Cache-Control"`
		Body         ParComparador
	}
	huma.Register(api, huma.Operation{OperationID: "comparador-par", Method: http.MethodGet, Path: pub, Summary: "Cara a cara de dos atletas", Tags: tagPub},
		func(ctx context.Context, in *parIn) (*parOut, error) {
			c, err := s.comps.Public(ctx, in.Slug)
			if err != nil {
				return nil, err
			}
			if in.A != "" && in.A == in.B {
				return nil, problem.Unprocessable("MISMO_ATLETA", "Elige dos atletas distintos.")
			}
			todos, err := s.comparables(ctx, c.ID)
			if err != nil {
				return nil, err
			}
			if len(todos) < 2 {
				return nil, problem.NotFound("Aún no hay dos atletas con marcas para comparar.")
			}
			buscar := func(slug string) (AtletaComparable, bool) {
				for _, a := range todos {
					if a.Slug == slug {
						return a, true
					}
				}
				return AtletaComparable{}, false
			}
			var a, b AtletaComparable
			var ok bool
			if in.A == "" {
				a = todos[0]
			} else if a, ok = buscar(in.A); !ok {
				return nil, problem.NotFound("Ese atleta no está en el comparador.")
			}
			if in.B == "" {
				// the best rival of A's own class, else the best other athlete
				for _, x := range todos {
					if x.Slug != a.Slug && x.Sexo == a.Sexo && x.Categoria == a.Categoria {
						b, ok = x, true
						break
					}
				}
				if b.Slug == "" {
					for _, x := range todos {
						if x.Slug != a.Slug {
							b = x
							break
						}
					}
				}
			} else if b, ok = buscar(in.B); !ok || b.Slug == a.Slug {
				return nil, problem.NotFound("Ese atleta no está en el comparador.")
			}
			g := map[string]string{"sq": ganador(a.SQ, b.SQ), "bp": ganador(a.BP, b.BP), "dl": ganador(a.DL, b.DL), "total": ganador(a.Total, b.Total), "gl": ""}
			if a.GL != nil && b.GL != nil {
				g["gl"] = ganador(*a.GL, *b.GL)
			}
			return &parOut{CacheControl: cache, Body: ParComparador{A: a, B: b, Ganador: g}}, nil
		})
}

// avisoComparador queues the public «reload» event for open /comparador pages (same transaction as the change).
func avisoComparador(ctx context.Context, tx pgx.Tx, cid uuid.UUID) error {
	return events.Enqueue(ctx, tx, events.New(ctx, eventoComparador, map[string]any{}, events.Competition(cid.String()), events.Audience(events.Public)))
}
