// cuotas.go: the odds of the porra. Every market starts from a prior (our own ranking of its athletes from the
// profile: best lifts, total and IPF GL with the bodyweight) turned into a virtual stake per athlete, the «semilla».
// The live odds blend that prior with the real bets: cuota = (bote + semillas) / (apostado + semilla del atleta), so
// the most backed athlete goes down and the least backed goes up, and nobody is ever below 1,01 (a winning pick
// always earns something). The semillas are virtual coins: they are never paid to anybody, only shape the odds.
package juegos

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/db"
	"github.com/jaivial/grweb/platform/pkg/ipfgl"
)

const (
	// CuotaMinima: the lowest odds of any athlete (×1: a winning pick still earns one coin via premioGanador).
	CuotaMinima = 1.00
	// semillaPorAtleta: virtual coins per athlete of the market. The bigger, the slower real bets move the odds.
	semillaPorAtleta = 1000
	// CuotaMaxima: the highest odds (a long shot without data never shows ×200).
	CuotaMaxima = 50.0
	// pesoUniforme: share of the prior that is equal for everybody when every athlete has data (the profile is a
	// guess, not a certainty). It grows up to pesoUniforme+pesoSinDatos as fewer athletes of the market have data.
	pesoUniforme = 0.35
	pesoSinDatos = 0.45
	// beta: one (robust) standard deviation above the market median multiplies the chance by e^beta.
	beta = 0.9
	// dispersionMin: floor of the log-strength spread (about 5 %), so near-equal athletes do not split into extremes.
	dispersionMin = 0.05
	// ratioMaximo: the strongest athlete's weight is at most this many times the weakest one's.
	ratioMaximo = 10.0
	// probMaxFavorito: no prior gives anybody more than this chance. The AEP sheet is authoritative now,
	// so a clear favourite may start noticeably lower (×1,33) and the bets keep pushing it towards ×1.
	probMaxFavorito = 0.75
	// zSinDatosMin: an athlete without data counts as slightly below the weakest known one, but never more than one
	// deviation under the median (an empty profile is not proof of being the worst).
	zSinDatosMin = -1.0
)

// perfilAtleta is what the odds read of an athlete: declared best lifts and weigh-in (athletes service).
type perfilAtleta struct {
	SQ, BP, DL, Total, Peso *float64
	Sexo, Categoria         string
}

// atletaInterno mirrors the fields of GET /internal/competiciones/{cid}/atletas that the odds need.
type atletaInterno struct {
	ID            uuid.UUID `json:"id"`
	Sexo          string    `json:"sexo"`
	Categoria     string    `json:"categoria"`
	TotalPrevisto *float64  `json:"totalPrevisto"`
	PesoCorporal  *float64  `json:"pesoCorporal"`
	Marcas        struct {
		SQ *float64 `json:"sq"`
		BP *float64 `json:"bp"`
		DL *float64 `json:"dl"`
	} `json:"marcas"`
}

// perfiles reads the athletes' profiles (1 min in memory). Without the athletes service the odds stay uniform.
func (s *Svc) perfiles(ctx context.Context, cid uuid.UUID) map[uuid.UUID]perfilAtleta {
	v, err := s.perfMemo.get(cid.String(), time.Minute, func() (any, error) {
		var ats []atletaInterno
		if err := s.ath.Do(ctx, http.MethodGet, "/internal/competiciones/"+cid.String()+"/atletas", nil, &ats); err != nil {
			return nil, err
		}
		out := make(map[uuid.UUID]perfilAtleta, len(ats))
		for _, a := range ats {
			out[a.ID] = perfilAtleta{SQ: a.Marcas.SQ, BP: a.Marcas.BP, DL: a.Marcas.DL, Total: a.TotalPrevisto, Peso: a.PesoCorporal, Sexo: a.Sexo, Categoria: a.Categoria}
		}
		// «Total previo» de la hoja AEP: manda sobre el total del perfil (hay perfiles vacíos o con marcas
		// imprecisas). Solo da forma a la base de las cuotas: las apuestas siguen pesando encima.
		previos, err := previosDe(ctx, s.a.DB, cid)
		if err != nil {
			s.a.Log.Warn("previos AEP de la porra", "cid", cid, "err", err)
		} else {
			for id, total := range previos {
				if p, ok := out[id]; ok {
					t := total
					p.Total = &t
					out[id] = p
				}
			}
		}
		return out, nil
	})
	if err != nil {
		s.a.Log.Warn("perfiles de atletas para las cuotas", "cid", cid, "err", err)
		return nil
	}
	return v.(map[uuid.UUID]perfilAtleta)
}

// previosDe reads the AEP-sheet totals that override the profiles (empty when there are none).
func previosDe(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, cid uuid.UUID) (map[uuid.UUID]float64, error) {
	rows, err := q.Query(ctx, `SELECT atleta_id, total FROM mercados_previos WHERE competition_id = $1`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]float64{}
	for rows.Next() {
		var id uuid.UUID
		var total float64
		if err := rows.Scan(&id, &total); err != nil {
			return nil, err
		}
		out[id] = total
	}
	return out, rows.Err()
}

func pos(v *float64) (float64, bool) {
	if v == nil || *v <= 0 {
		return 0, false
	}
	return *v, true
}

// pesoDeCategoria: the bodyweight assumed when the weigh-in is missing («-83» → 83, «+84» → 90).
func pesoDeCategoria(c string) float64 {
	f, err := strconv.ParseFloat(strings.Trim(c, "+-−kg "), 64)
	if err != nil {
		return 0
	}
	if strings.Contains(c, "+") {
		return f + 6
	}
	return f
}

// fuerza is the athlete's strength for one market: total (categoría), IPF GL points (gl) or the lift (movimiento).
// The live scoreboard counts too once the athlete has lifted more than his profile says.
func fuerza(p perfilAtleta, vivo *MarcadorAtleta, mc mercadoRow) (float64, bool) {
	total, ok := pos(p.Total)
	if !ok {
		sq, a := pos(p.SQ)
		bp, b := pos(p.BP)
		dl, c := pos(p.DL)
		if a && b && c {
			total, ok = sq+bp+dl, true
		}
	}
	if vivo != nil {
		if t, okv := pos(vivo.Total); okv && t > total {
			total, ok = t, true
		}
	}
	switch mc.Tipo {
	case "categoria":
		return total, ok
	case "gl":
		if !ok {
			return 0, false
		}
		peso, okp := pos(p.Peso)
		if !okp {
			cat := p.Categoria
			if cat == "" && vivo != nil {
				cat = vivo.Categoria
			}
			peso = pesoDeCategoria(cat)
		}
		sexo := p.Sexo
		if sexo == "" {
			sexo = mc.Sexo
		}
		return ipfgl.Puntos(total, peso, sexo, false, false)
	default:
		var m *float64
		switch mc.Movimiento {
		case "sq":
			m = p.SQ
		case "bp":
			m = p.BP
		case "dl":
			m = p.DL
		}
		v, okm := pos(m)
		if vivo != nil {
			if lv, okl := pos(vivo.Mejor[mc.Movimiento]); okl && lv > v {
				v, okm = lv, true
			}
		}
		if !okm || mc.Categoria != "" {
			return v, okm // one weight class: plain kg compare fine
		}
		// every weight class in one market: kg per bodyweight^(2/3), so the heaviest does not win by default
		peso, okp := pos(p.Peso)
		if !okp {
			cat := p.Categoria
			if cat == "" && vivo != nil {
				cat = vivo.Categoria
			}
			peso = pesoDeCategoria(cat)
		}
		if peso <= 0 {
			return 0, false
		}
		return v / math.Pow(peso, 2.0/3.0), true
	}
}

// probabilidades is our prior. Strengths become robust z-scores of their log (median and MAD of the athletes with
// data), so every market (kg, GL points, kg per bodyweight) has the same sensitivity: w = e^(beta*z). Athletes without
// data sit just under the weakest known one (at most one deviation below the median). The weights keep a max/min
// ratio of ratioMaximo, the equal share grows as fewer athletes have data and nobody gets more than probMaxFavorito.
func probabilidades(opciones []uuid.UUID, fuerzas map[uuid.UUID]float64) map[uuid.UUID]float64 {
	n := len(opciones)
	out := make(map[uuid.UUID]float64, n)
	if n == 0 {
		return out
	}
	var logs []float64
	for _, a := range opciones {
		if f, ok := fuerzas[a]; ok && f > 0 {
			logs = append(logs, math.Log(f))
		}
	}
	k := len(logs)
	if k == 0 {
		for _, a := range opciones {
			out[a] = 1 / float64(n)
		}
		return out
	}
	med := mediana(logs)
	dev := make([]float64, k)
	for i, l := range logs {
		dev[i] = math.Abs(l - med)
	}
	sigma := math.Max(mediana(dev)*1.4826, dispersionMin)
	zmin := math.Inf(1)
	for _, l := range logs {
		zmin = math.Min(zmin, (l-med)/sigma)
	}
	zSin := math.Max(zmin-0.1, zSinDatosMin)
	lim := math.Log(ratioMaximo) / beta / 2 // e^(beta*(zmax-zmin)) <= ratioMaximo
	pesos := make(map[uuid.UUID]float64, n)
	var total float64
	for _, a := range opciones {
		z := zSin
		if f, ok := fuerzas[a]; ok && f > 0 {
			z = (math.Log(f) - med) / sigma
		}
		z = math.Max(-lim, math.Min(lim, z))
		w := math.Exp(beta * z)
		pesos[a] = w
		total += w
	}
	uni := pesoUniforme + pesoSinDatos*(1-float64(k)/float64(n))
	for _, a := range opciones {
		out[a] = (1-uni)*pesos[a]/total + uni/float64(n)
	}
	return topeFavorito(opciones, out)
}

// topeFavorito caps every chance at probMaxFavorito and spreads the excess over the rest in proportion.
func topeFavorito(opciones []uuid.UUID, p map[uuid.UUID]float64) map[uuid.UUID]float64 {
	if len(opciones) < 2 {
		return p
	}
	for range opciones {
		var exceso, resto float64
		for _, a := range opciones {
			if p[a] > probMaxFavorito {
				exceso += p[a] - probMaxFavorito
				p[a] = probMaxFavorito
			} else if p[a] < probMaxFavorito {
				resto += p[a]
			}
		}
		if exceso <= 1e-12 || resto <= 0 {
			break
		}
		for _, a := range opciones {
			if p[a] < probMaxFavorito {
				p[a] += exceso * p[a] / resto
			}
		}
	}
	return p
}

func mediana(v []float64) float64 {
	c := append([]float64(nil), v...)
	sort.Float64s(c)
	m := len(c) / 2
	if len(c)%2 == 1 {
		return c[m]
	}
	return (c[m-1] + c[m]) / 2
}

// semillasDe turns the prior into virtual stakes (they add up to semillaPorAtleta × athletes).
func semillasDe(opciones []uuid.UUID, prob map[uuid.UUID]float64) map[string]int64 {
	total := float64(semillaPorAtleta * len(opciones))
	out := make(map[string]int64, len(opciones))
	for _, a := range opciones {
		v := int64(math.Round(total * prob[a]))
		if v < 1 {
			v = 1
		}
		out[a.String()] = v
	}
	return out
}

// cuotaDe: (pot + every seed) / (stake on the athlete + his seed), between CuotaMinima and CuotaMaxima, 2 decimals.
func cuotaDe(bote, semillas, apostado, semilla int64) float64 {
	den := apostado + semilla
	c := CuotaMinima
	if den > 0 {
		c = math.Min(CuotaMaxima, math.Max(CuotaMinima, float64(bote+semillas)/float64(den)))
	}
	return math.Round(c*100) / 100
}

// premioGanador: what a winning bet gets with the odds of the winners at the close, at least importe × 1,01 and
// one coin more than the bet.
func premioGanador(importe int64, cuota float64) int64 {
	p := int64(math.Floor(float64(importe) * cuota))
	if m := importe * 101 / 100; p < m {
		p = m
	}
	if p <= importe {
		p = importe + 1
	}
	return p
}

// semillasMercado reads the stored seeds of a market (empty when it has none yet).
func semillasMercado(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, mercadoID uuid.UUID) map[string]int64 {
	var raw []byte
	out := map[string]int64{}
	if err := q.QueryRow(ctx, `SELECT semillas FROM mercados WHERE id = $1`, mercadoID).Scan(&raw); err == nil {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

// sumaSemillas adds the seeds of the market's current options.
func sumaSemillas(opciones []uuid.UUID, sem map[string]int64) int64 {
	var t int64
	for _, a := range opciones {
		t += sem[a.String()]
	}
	return t
}

// actualizarSemillas recomputes the prior of every open market of the jornada from the profiles and the scoreboard
// and stores it when it changed (live odds go out with porra.mercado). A closed market keeps its seeds: they settle it.
func (s *Svc) actualizarSemillas(ctx context.Context, cid uuid.UUID, j jornada, m *Marcador) error {
	perf := s.perfiles(ctx, cid)
	vivo := map[uuid.UUID]*MarcadorAtleta{}
	if m != nil {
		for i := range m.Atletas {
			vivo[m.Atletas[i].AtletaID] = &m.Atletas[i]
		}
	}
	return db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
		mercados, err := cargarMercadosTx(ctx, tx, j.ID)
		if err != nil {
			return err
		}
		for _, mc := range mercados {
			if mc.Estado != "abierto" || len(mc.Opciones) == 0 {
				continue
			}
			fz := map[uuid.UUID]float64{}
			for _, a := range mc.Opciones {
				if f, ok := fuerza(perf[a], vivo[a], mc); ok {
					fz[a] = f
				}
			}
			nuevas := semillasDe(mc.Opciones, probabilidades(mc.Opciones, fz))
			if igualesSemillas(nuevas, semillasMercado(ctx, tx, mc.ID)) {
				continue
			}
			b, _ := json.Marshal(nuevas)
			if _, err := tx.Exec(ctx, `UPDATE mercados SET semillas = $2, updated_at = now() WHERE id = $1 AND estado = 'abierto'`, mc.ID, b); err != nil {
				return err
			}
			if err := encolarCuotasTx(ctx, tx, cid, mc); err != nil {
				return err
			}
		}
		return nil
	})
}

func igualesSemillas(a, b map[string]int64) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
