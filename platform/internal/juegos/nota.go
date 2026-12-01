// nota.go: the 0–10 grade of an athlete (BIZ-143). Pure functions over the live scoreboard: a jury correction just
// yields another grade on the next sync, so the recalculation is idempotent by construction.
//
//	nota = A + B + M + G + C − nulo × nulos, acotada a 0–10
//	A = intentos × válidos ÷ 9 · B = puesto en su categoría (total, lo que más pesa)
//	M = podio de cada movimiento (mejor sentadilla, banca y peso muerto) en su categoría y nivel
//	G = posición relativa en IPF GL en su nivel y sexo (de +0,75 el primero a −0,75 el último)
//	C = pleno 9/9, récord y total (tope 2,0)
//	3 nulos en un mismo movimiento (blanqueo) = 0,0 absoluto.
package juegos

import (
	"math"
	"sort"
	"time"

	"github.com/google/uuid"
)

// topeBonus caps C (pleno + récord + total).
const topeBonus = 2.0

// podioMovimiento is M: what 1.º, 2.º and 3.º in the best lift of a movement add (category and level), always
// below B, the place by total.
var podioMovimiento = [3]float64{0.4, 0.25, 0.1}

// rangoGL is G at both ends: the GL leader of the level and sex gets +rangoGL, the last one −rangoGL.
const rangoGL = 0.75

// notaLinea is one line of the breakdown of a grade («Intentos válidos 6/9 · +3,33»).
type notaLinea struct {
	Concepto string  `json:"concepto" enum:"intentos,puesto,movimiento,gl,pleno,record_personal,record_competicion,total,nulos,blanqueo"`
	Valor    float64 `json:"valor"`
}

// notaAtleta is the grade of one athlete with its breakdown.
type notaAtleta struct {
	Nota float64 `json:"valor" doc:"0,00–10,00"`
	// TieneNota is false while no attempt of the athlete has been judged: he does not count in the provisional
	// average of a lineup.
	TieneNota bool        `json:"tieneNota"`
	Blanqueo  bool        `json:"blanqueo" doc:"3 nulos en un mismo movimiento: nota 0,0"`
	Validos   int         `json:"validos"`
	Nulos     int         `json:"nulos"`
	Desglose  []notaLinea `json:"desglose"`
}

// notaExtras are the bonuses the scoreboard does not bring yet.
// shortcut: live does not expose personal or competition records per athlete, so both stay false; wire them here
// when the scoreboard brings them.
type notaExtras struct {
	RecordPersonal    bool
	RecordCompeticion bool
	// PuestoMov is the place in the best lift of each movement inside his weight class and level (0 = none).
	PuestoMov map[string]int
	// PuestoGL / TotalGL: place by IPF GL inside his level and sex, and how many have GL there.
	PuestoGL, TotalGL int
}

// extrasDelMarcador ranks every athlete by best lift (weight class + level) and by GL (level + sex), the
// relative places that feed M and G.
func extrasDelMarcador(m *Marcador) map[uuid.UUID]notaExtras {
	out := map[uuid.UUID]notaExtras{}
	if m == nil {
		return out
	}
	type par struct {
		id uuid.UUID
		v  float64
	}
	rank := func(grupos map[string][]par, fijar func(id uuid.UUID, pos, n int)) {
		for _, g := range grupos {
			sort.SliceStable(g, func(i, k int) bool { return g[i].v > g[k].v })
			for i := range g {
				pos := i + 1
				if i > 0 && g[i].v == g[i-1].v { // empate: mismo puesto
					pos = 0
					for k := i - 1; k >= 0 && g[k].v == g[i].v; k-- {
						pos = k + 1
					}
				}
				fijar(g[i].id, pos, len(g))
			}
		}
	}
	for i := range m.Atletas {
		out[m.Atletas[i].AtletaID] = notaExtras{PuestoMov: map[string]int{}}
	}
	for _, mv := range movimientos {
		grupos := map[string][]par{}
		for i := range m.Atletas {
			ma := &m.Atletas[i]
			if v := ma.Mejor[mv]; v != nil && *v > 0 && ma.Categoria != "" {
				k := ma.Sexo + "|" + ma.Prueba + "|" + ma.Categoria
				grupos[k] = append(grupos[k], par{ma.AtletaID, *v})
			}
		}
		rank(grupos, func(id uuid.UUID, pos, _ int) { out[id].PuestoMov[mv] = pos })
	}
	grupos := map[string][]par{}
	for i := range m.Atletas {
		ma := &m.Atletas[i]
		if ma.GL != nil && *ma.GL > 0 {
			k := ma.Sexo + "|" + ma.Prueba
			grupos[k] = append(grupos[k], par{ma.AtletaID, *ma.GL})
		}
	}
	rank(grupos, func(id uuid.UUID, pos, n int) {
		e := out[id]
		e.PuestoGL, e.TotalGL = pos, n
		out[id] = e
	})
	return out
}

func redondeo2(v float64) float64 { return math.Round(v*100) / 100 }

// calcularNota grades one athlete of the scoreboard.
func calcularNota(p PuntosCfg, ma *MarcadorAtleta, ex notaExtras) notaAtleta {
	n := notaAtleta{Desglose: []notaLinea{}}
	for _, mv := range movimientos {
		for _, mi := range ma.Intentos[mv] {
			switch mi.Resultado {
			case "valido":
				n.Validos++
			case "nulo":
				n.Nulos++
			}
		}
		if ma.Blanqueo[mv] {
			n.Blanqueo = true
		}
	}
	n.TieneNota = n.Validos+n.Nulos > 0 || n.Blanqueo
	if n.Blanqueo {
		n.Desglose = append(n.Desglose, notaLinea{"blanqueo", 0})
		return n
	}
	if !n.TieneNota {
		return n
	}
	linea := func(concepto string, v float64) float64 {
		if v != 0 {
			n.Desglose = append(n.Desglose, notaLinea{concepto, redondeo2(v)})
		}
		return v
	}
	total := linea("intentos", p.Intentos*float64(n.Validos)/9)
	if ma.PuestoCategoria >= 1 && ma.PuestoCategoria <= len(p.Puesto) {
		total += linea("puesto", p.Puesto[ma.PuestoCategoria-1])
	}
	mov := 0.0
	for _, mv := range movimientos {
		if pos := ex.PuestoMov[mv]; pos >= 1 && pos <= len(podioMovimiento) {
			mov += podioMovimiento[pos-1]
		}
	}
	total += linea("movimiento", mov)
	if ex.TotalGL >= 2 && ex.PuestoGL >= 1 {
		total += linea("gl", rangoGL*(1-2*float64(ex.PuestoGL-1)/float64(ex.TotalGL-1)))
	}
	bonus := 0.0
	sumar := func(concepto string, v float64) {
		if v = math.Min(v, topeBonus-bonus); v > 0 {
			bonus += linea(concepto, v)
		}
	}
	if n.Validos == 9 {
		sumar("pleno", p.Pleno)
	}
	if ex.RecordCompeticion { // replaces the personal record
		sumar("record_competicion", p.RecordCompeticion)
	} else if ex.RecordPersonal {
		sumar("record_personal", p.RecordPersonal)
	}
	if ma.Total != nil && ma.Terminado {
		sumar("total", p.Total)
	}
	total += bonus + linea("nulos", -p.Nulo*float64(n.Nulos))
	n.Nota = redondeo2(math.Max(0, math.Min(10, total)))
	return n
}

// eventoNota is one judged attempt of an athlete and what it did to his grade.
type eventoNota struct {
	Movimiento string  `json:"movimiento" enum:"sq,bp,dl"`
	N          int     `json:"n"`
	Peso       float64 `json:"peso"`
	Resultado  string  `json:"resultado" enum:"valido,nulo"`
	// Hora: when it was judged (live stamps it on arrival; OpenLifter sends no time). Only lift / no lift exists:
	// the judges' lights never reach the platform.
	Hora  *time.Time `json:"hora,omitempty"`
	Delta float64    `json:"delta" doc:"Lo que el intento movió la nota"`
	Nota  float64    `json:"nota" doc:"Nota de intentos tras este (sin puesto ni bonus, que llegan al cerrar)"`
	// Blanqueo: this attempt was the third no lift of the movement, the grade drops to 0,0 for good.
	Blanqueo bool `json:"blanqueo,omitempty"`
}

// eventosNota replays the judged attempts of an athlete in the order they were judged: each valid one adds
// intentos ÷ 9, each no lift subtracts nulo, and the attempt that completes a bomb-out leaves 0,0. Place and
// bonuses are not events (they depend on the others and land at the end): the breakdown of the grade has them.
func eventosNota(p PuntosCfg, ma *MarcadorAtleta) []eventoNota {
	out := []eventoNota{}
	porMov := map[string]int{}
	for _, mv := range movimientos {
		for _, mi := range ma.Intentos[mv] {
			if mi.Resultado == "valido" || mi.Resultado == "nulo" {
				out = append(out, eventoNota{Movimiento: mv, N: mi.N, Peso: mi.Peso, Resultado: mi.Resultado, Hora: mi.JuzgadoAt})
				porMov[mv]++
			}
		}
	}
	// Judged time first; attempts without it keep the order of the competition (sq, bp, dl and attempt number).
	sort.SliceStable(out, func(i, k int) bool {
		a, b := out[i].Hora, out[k].Hora
		return a != nil && b != nil && a.Before(*b)
	})
	validos, nulos, nota, blanqueado := 0, 0, 0.0, false
	for i := range out {
		e := &out[i]
		if e.Resultado == "valido" {
			validos++
		} else {
			nulos++
		}
		porMov[e.Movimiento]--
		if porMov[e.Movimiento] == 0 && ma.Blanqueo[e.Movimiento] && !blanqueado {
			blanqueado, e.Blanqueo = true, true
		}
		nueva := 0.0
		if !blanqueado {
			nueva = redondeo2(math.Max(0, math.Min(10, p.Intentos*float64(validos)/9-p.Nulo*float64(nulos))))
		}
		e.Delta, e.Nota = redondeo2(nueva-nota), nueva
		nota = nueva
	}
	return out
}

// notasDelMarcador grades every athlete of a scoreboard.
func notasDelMarcador(p PuntosCfg, m *Marcador) map[uuid.UUID]notaAtleta {
	out := map[uuid.UUID]notaAtleta{}
	if m == nil {
		return out
	}
	ex := extrasDelMarcador(m)
	for i := range m.Atletas {
		out[m.Atletas[i].AtletaID] = calcularNota(p, &m.Atletas[i], ex[m.Atletas[i].AtletaID])
	}
	return out
}

// notaAlineacion is the grade of a lineup: the average of its 5 athletes. Provisional (the day is not over):
// athletes without a judged attempt do not count and an empty slot counts 0. Final: always ÷ 5 (an athlete who
// never lifted, DNS, counts 0).
func notaAlineacion(notas []notaAtleta, huecos int, final bool) (media float64, conNota int) {
	suma := 0.0
	for _, n := range notas {
		if n.TieneNota {
			conNota++
			suma += n.Nota
		}
	}
	div := conNota + huecos
	if final {
		div = len(notas) + huecos
	}
	if div == 0 {
		return 0, conNota
	}
	return redondeo2(suma / float64(div)), conNota
}

// plazasSala is the size of a room: floor(athletes of the day ÷ lineup), at most 10; under 2 no room can exist.
func plazasSala(atletas, alineacion int) (int, bool) {
	if alineacion <= 0 {
		return 0, false
	}
	p := atletas / alineacion
	if p > 10 {
		p = 10
	}
	return p, p >= 2
}
