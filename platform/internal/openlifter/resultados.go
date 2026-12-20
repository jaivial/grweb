package openlifter

// Resultados públicos de la competición calculados desde las mesas de OpenLifter: todos los levantadores (también los
// del padrón AEP sin perfil en GR Cup) por nivel AEP, sexo y categoría de peso, con el ganador absoluto por puntos
// IPF GL de cada sexo y nivel y el mejor de cada movimiento en cada categoría. Sin datos personales más allá de lo
// que publica un acta (nombre, club, peso corporal y marcas).

import (
	"context"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/jaivial/grweb/platform/pkg/ipfgl"
)

// IntentoPublico is one attempt: kg 0 = not declared; resultado valido | nulo | pendiente.
type IntentoPublico struct {
	Kg        float64 `json:"kg"`
	Resultado string  `json:"resultado" enum:"valido,nulo,pendiente"`
}

// LevantadorPublico is a lifter of a category.
type LevantadorPublico struct {
	Puesto       int                         `json:"puesto,omitempty" doc:"0: sin total (aún sin acabar o descalificado)"`
	Nombre       string                      `json:"nombre"`
	Club         string                      `json:"club"`
	PesoCorporal float64                     `json:"pesoCorporal,omitempty"`
	Registrado   bool                        `json:"registrado" doc:"Tiene perfil de atleta en GR Cup"`
	SQ           float64                     `json:"sq,omitempty"`
	BP           float64                     `json:"bp,omitempty"`
	DL           float64                     `json:"dl,omitempty"`
	Total        float64                     `json:"total,omitempty"`
	GL           float64                     `json:"gl,omitempty"`
	Intentos     map[string][]IntentoPublico `json:"intentos" doc:"sq, bp, dl: los tres intentos"`
}

// GanadorMovimiento is the best lift of a category.
type GanadorMovimiento struct {
	Nombre string  `json:"nombre"`
	Club   string  `json:"club"`
	Kg     float64 `json:"kg"`
}

// CategoriaPublica is a weight class of a sex and level.
type CategoriaPublica struct {
	Categoria    string                        `json:"categoria" doc:"-83, 120+"`
	Levantadores []LevantadorPublico           `json:"levantadores"`
	Mejores      map[string]*GanadorMovimiento `json:"mejores" doc:"sq, bp, dl: mejor levantamiento válido de la categoría"`
}

// SexoPublico is a sex of a level, with its absolute winner by IPF GL points.
type SexoPublico struct {
	Sexo       string             `json:"sexo" enum:"F,M"`
	Absoluto   *LevantadorPublico `json:"absoluto,omitempty" doc:"Más puntos IPF GL con total"`
	Categorias []CategoriaPublica `json:"categorias"`
}

// NivelPublico is an AEP level.
type NivelPublico struct {
	Nivel string        `json:"nivel" doc:"aep2, aep3"`
	Sexos []SexoPublico `json:"sexos"`
}

// ResultadosOL is the public results page.
type ResultadosOL struct {
	Niveles      []NivelPublico `json:"niveles"`
	Levantadores int            `json:"levantadores"`
	Actualizado  time.Time      `json:"actualizado"`
}

var reNivel = regexp.MustCompile(`(?i)aep\s*-?\s*(\d)`)

// nivelDivision: «AEP 3 …», «AEP3» → aep3.
func nivelDivision(divs []string) string {
	for _, d := range divs {
		if m := reNivel.FindStringSubmatch(d); m != nil {
			return "aep" + m[1]
		}
	}
	return ""
}

// clasesDe reads the weight classes of a sex from the meet («weightClassesKgMen» / «…Women»).
func clasesDe(meet map[string]any, sexo string) []float64 {
	k := "weightClassesKgMen"
	if sexo == "F" {
		k = "weightClassesKgWomen"
	}
	xs, _ := meet[k].([]any)
	var out []float64
	for _, x := range xs {
		if f, ok := x.(float64); ok && f > 0 {
			out = append(out, f)
		}
	}
	sort.Float64s(out)
	return out
}

func numero(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// categoriaDe is the weight class by the bodyweight (before the weigh-in, the declared one or the official list's):
// «-83», «120+».
func categoriaDe(e Entrada, clases []float64, oficial string) string {
	p := e.BodyweightKg
	if p <= 0 {
		d := strings.TrimSpace(e.IntendedWeightClassKg)
		if d == "" {
			d = strings.TrimSpace(oficial)
		}
		if d == "" {
			return ""
		}
		if strings.HasSuffix(d, "+") {
			return d
		}
		return "-" + strings.TrimPrefix(d, "-")
	}
	for _, c := range clases {
		if p <= c {
			return "-" + numero(c)
		}
	}
	if len(clases) > 0 {
		return numero(clases[len(clases)-1]) + "+"
	}
	return ""
}

// ordenCategoria: -43 … -120, 120+.
func ordenCategoria(c string) float64 {
	if c == "" {
		return 1e9 // without a class: last
	}
	f, _ := strconv.ParseFloat(strings.Trim(c, "+-"), 64)
	if strings.HasSuffix(c, "+") {
		f += 0.5
	}
	return f
}

func intentosPublicos(kgs []float64, st []int) ([]IntentoPublico, float64) {
	out := make([]IntentoPublico, 3)
	mejor := 0.0
	for i := 0; i < 3; i++ {
		var kg float64
		var s int
		if i < len(kgs) {
			kg = kgs[i]
		}
		if i < len(st) {
			s = st[i]
		}
		r := "pendiente"
		switch {
		case s > 0:
			r = "valido"
			if kg > mejor {
				mejor = kg
			}
		case s < 0:
			r = "nulo"
		}
		out[i] = IntentoPublico{Kg: kg, Resultado: r}
	}
	return out, mejor
}

// fallados: the three attempts of a lift are no lift (no total).
func fallados(xs []IntentoPublico) bool {
	for _, x := range xs {
		if x.Resultado != "nulo" {
			return false
		}
	}
	return true
}

// calcularResultados builds the public results from the entries of the desks (one or more meets); oficiales gives the
// weight class of the official list per desk and entry (fallback before the weigh-in).
func calcularResultados(meets map[string]map[string]any, filas map[string][]*fila, oficiales map[string]map[int]grupoOficial) ResultadosOL {
	type clave struct{ nivel, sexo, cat string }
	grupos := map[clave][]LevantadorPublico{}
	total := 0
	for mesa, fs := range filas {
		meet := meets[mesa]
		for _, f := range fs {
			e := f.Datos
			sexo := strings.ToUpper(e.Sex)
			if sexo != "M" && sexo != "F" {
				continue
			}
			nivel := nivelDivision(e.Divisions)
			cat := categoriaDe(e, clasesDe(meet, sexo), oficiales[mesa][f.EntryID].Categoria)
			l := LevantadorPublico{Nombre: e.Name, Club: e.Team, PesoCorporal: e.BodyweightKg, Intentos: map[string][]IntentoPublico{},
				Registrado: f.AtletaID != nil && (f.Vinculo == "auto" || f.Vinculo == "confirmado")}
			var sq, bp, dl []IntentoPublico
			sq, l.SQ = intentosPublicos(e.SquatKg, e.SquatStatus)
			bp, l.BP = intentosPublicos(e.BenchKg, e.BenchStatus)
			dl, l.DL = intentosPublicos(e.DeadliftKg, e.DeadliftStatus)
			l.Intentos["sq"], l.Intentos["bp"], l.Intentos["dl"] = sq, bp, dl
			if l.SQ > 0 && l.BP > 0 && l.DL > 0 && !fallados(sq) && !fallados(bp) && !fallados(dl) {
				l.Total = l.SQ + l.BP + l.DL
				peso := e.BodyweightKg
				if peso <= 0 {
					peso, _ = ipfgl.PesoCategoria(cat)
				}
				equipado := strings.EqualFold(e.Equipment, "Single-ply") || strings.EqualFold(e.Equipment, "Multi-ply")
				l.GL, _ = ipfgl.Puntos(l.Total, peso, sexo, equipado, false)
			}
			k := clave{nivel, sexo, cat}
			grupos[k] = append(grupos[k], l)
			total++
		}
	}
	porNivel := map[string]map[string][]CategoriaPublica{}
	for k, ls := range grupos {
		sort.SliceStable(ls, func(i, j int) bool {
			a, b := ls[i], ls[j]
			if a.Total != b.Total {
				return a.Total > b.Total
			}
			if a.Total > 0 && a.PesoCorporal != b.PesoCorporal { // IPF: tie → lighter lifter first
				return a.PesoCorporal < b.PesoCorporal
			}
			if s := a.SQ + a.BP + a.DL - (b.SQ + b.BP + b.DL); s != 0 {
				return s > 0
			}
			return a.Nombre < b.Nombre
		})
		for i := range ls {
			if ls[i].Total > 0 {
				ls[i].Puesto = i + 1
			}
		}
		c := CategoriaPublica{Categoria: k.cat, Levantadores: ls, Mejores: map[string]*GanadorMovimiento{}}
		for _, m := range []string{"sq", "bp", "dl"} {
			for _, l := range ls {
				kg := map[string]float64{"sq": l.SQ, "bp": l.BP, "dl": l.DL}[m]
				if kg > 0 && (c.Mejores[m] == nil || kg > c.Mejores[m].Kg) {
					c.Mejores[m] = &GanadorMovimiento{Nombre: l.Nombre, Club: l.Club, Kg: kg}
				}
			}
		}
		if porNivel[k.nivel] == nil {
			porNivel[k.nivel] = map[string][]CategoriaPublica{}
		}
		porNivel[k.nivel][k.sexo] = append(porNivel[k.nivel][k.sexo], c)
	}
	out := ResultadosOL{Niveles: []NivelPublico{}, Levantadores: total}
	niveles := make([]string, 0, len(porNivel))
	for n := range porNivel {
		niveles = append(niveles, n)
	}
	sort.Slice(niveles, func(i, j int) bool { return niveles[i] != "" && (niveles[j] == "" || niveles[i] < niveles[j]) })
	for _, n := range niveles {
		np := NivelPublico{Nivel: n, Sexos: []SexoPublico{}}
		for _, s := range []string{"F", "M"} {
			cs := porNivel[n][s]
			if len(cs) == 0 {
				continue
			}
			sort.Slice(cs, func(i, j int) bool { return ordenCategoria(cs[i].Categoria) < ordenCategoria(cs[j].Categoria) })
			sp := SexoPublico{Sexo: s, Categorias: cs}
			for _, c := range cs {
				for i := range c.Levantadores {
					l := &c.Levantadores[i]
					if l.GL > 0 && (sp.Absoluto == nil || l.GL > sp.Absoluto.GL) {
						x := *l
						sp.Absoluto = &x
					}
				}
			}
			np.Sexos = append(np.Sexos, sp)
		}
		out.Niveles = append(out.Niveles, np)
	}
	return out
}

// resultadosCache keeps the last computation of each competition for a few seconds (every viewer of the page asks
// again on each desk change).
type resultadosCache struct {
	mu sync.Mutex
	m  map[uuid.UUID]struct {
		r  ResultadosOL
		at time.Time
	}
}

func (s *Svc) resultados(ctx context.Context, cid uuid.UUID) (ResultadosOL, error) {
	s.resMu.mu.Lock()
	if c, ok := s.resMu.m[cid]; ok && time.Since(c.at) < 2*time.Second {
		s.resMu.mu.Unlock()
		return c.r, nil
	}
	s.resMu.mu.Unlock()
	rows, err := s.a.DB.Query(ctx, `SELECT mesa, meet, niveles FROM meets WHERE competition_id = $1`, cid)
	if err != nil {
		return ResultadosOL{}, err
	}
	meets := map[string]map[string]any{}
	nivs := map[string]niveles{}
	for rows.Next() {
		var mesa string
		var meet map[string]any
		var raw map[string]string
		if err := rows.Scan(&mesa, &meet, &raw); err != nil {
			rows.Close()
			return ResultadosOL{}, err
		}
		meets[mesa], nivs[mesa] = meet, leerNiveles(raw)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return ResultadosOL{}, err
	}
	filas := map[string][]*fila{}
	oficiales := map[string]map[int]grupoOficial{}
	for mesa := range meets {
		fs, err := cargar(ctx, s.a.DB, cid, mesa)
		if err != nil {
			return ResultadosOL{}, err
		}
		filas[mesa] = fs
		nombres := map[int]string{}
		for _, f := range fs {
			nombres[f.EntryID] = f.Datos.Name
		}
		oficiales[mesa] = s.gruposOficiales(ctx, cid, mesa, nivs[mesa], nombres)
	}
	r := calcularResultados(meets, filas, oficiales)
	r.Actualizado = time.Now().UTC()
	s.resMu.mu.Lock()
	if s.resMu.m == nil {
		s.resMu.m = map[uuid.UUID]struct {
			r  ResultadosOL
			at time.Time
		}{}
	}
	s.resMu.m[cid] = struct {
		r  ResultadosOL
		at time.Time
	}{r, time.Now()}
	s.resMu.mu.Unlock()
	return r, nil
}

func (s *Svc) registerResultados() {
	type in struct {
		Slug string `path:"slug" pattern:"^[a-z0-9-]{2,41}$"`
	}
	type out struct {
		CacheControl string `header:"Cache-Control"`
		Body         ResultadosOL
	}
	huma.Register(s.a.API, huma.Operation{OperationID: "openlifter-resultados-publicos", Method: http.MethodGet, Path: "/api/competiciones/{slug}/openlifter/resultados",
		Summary: "Resultados de todas las mesas de OpenLifter por nivel AEP, sexo y categoría (público; se actualiza con el evento openlifter.resultados)", Tags: tag},
		func(ctx context.Context, i *in) (*out, error) {
			cid, err := s.comps.ID(ctx, i.Slug)
			if err != nil {
				return nil, err
			}
			r, err := s.resultados(ctx, cid)
			if err != nil {
				return nil, err
			}
			return &out{CacheControl: "no-cache", Body: r}, nil
		})
}
