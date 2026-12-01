package juegos

import (
	"math"
	"testing"

	"github.com/google/uuid"
)

// ---- pure rules: clause variation (contract §6.3 + coordinator update) ----

func TestVariarClausula(t *testing.T) {
	const min, max = int64(50000), int64(5000000)
	casos := []struct {
		nombre   string
		clausula int64
		pct      float64
		esperada int64
		delta    int64
	}{
		{"un punto de nota +4 %", 200000, 4, 208000, 8000},
		{"un nulo −0,3 → −1,2 %", 200000, -1.2, 198000, -2000},
		{"blanqueo −30 %", 200000, -30, 140000, -60000},
		{"demanda +3 %", 200000, 3, 206000, 6000},
		{"nota +0,56 → +2,24 %", 200000, 2.24, 204000, 4000},
		{"redondeo a 1.000", 50500, 5, 53000, 2500}, // 53.025 → 53.000
		{"mínimo 50.000", 50500, -4, 50000, -500},   // 48.480 → 50.000 (tope)
		{"máximo 5.000.000", 4900000, 25, 5000000, 100000},
		{"sin cambio", 200000, 0, 200000, 0},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			nueva, delta := variarClausula(c.clausula, c.pct, min, max)
			if nueva != c.esperada || delta != c.delta {
				t.Fatalf("variarClausula(%d, %v) = (%d, %d); quería (%d, %d)", c.clausula, c.pct, nueva, delta, c.esperada, c.delta)
			}
		})
	}
}

// ---- pure rules: payout with the odds of the close (seeds + real bets, minimum 1,01; tie and nobody hit) ----

func TestRepartoBote(t *testing.T) {
	A, B, C := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	b1, b2, b3 := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	t.Run("sin semillas paga el bote", func(t *testing.T) {
		// pot 4.000, winner A took 1.000 → odds 4,00 → 4.000.
		premios := repartoBote([]apuestaLote{{ID: b1, AtletaID: A, FanID: uuid.Must(uuid.NewV7()), Importe: 1000},
			{ID: b2, AtletaID: B, FanID: uuid.Must(uuid.NewV7()), Importe: 3000}}, []uuid.UUID{A}, nil)
		if len(premios) != 1 || premios[0].ApuestaID != b1 || premios[0].Importe != 4000 {
			t.Fatalf("reparto incorrecto: %+v", premios)
		}
	})

	t.Run("con semillas", func(t *testing.T) {
		// pot 1.000 only on A, seeds A 1.000 / B 1.000 → (1.000+2.000)/(1.000+1.000) = 1,5 → 1.500.
		premios := repartoBote([]apuestaLote{{ID: b1, AtletaID: A, FanID: uuid.Must(uuid.NewV7()), Importe: 1000}},
			[]uuid.UUID{A}, map[string]int64{A.String(): 1000, B.String(): 1000})
		if premios[0].Importe != 1500 {
			t.Fatalf("cuota con semillas incorrecta: %+v", premios)
		}
	})

	t.Run("mínimo 1,01", func(t *testing.T) {
		// everything on the favourite: the payout never goes below the bet × 1,01.
		premios := repartoBote([]apuestaLote{{ID: b1, AtletaID: A, FanID: uuid.Must(uuid.NewV7()), Importe: 1000}}, []uuid.UUID{A}, nil)
		if premios[0].Importe != 1010 {
			t.Fatalf("mínimo 1,01 incumplido: %+v", premios)
		}
	})

	t.Run("empate reparte la misma cuota", func(t *testing.T) {
		f1, f2 := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
		premios := repartoBote([]apuestaLote{{ID: b1, AtletaID: A, FanID: f1, Importe: 1000},
			{ID: b2, AtletaID: B, FanID: f2, Importe: 1000}, {ID: b3, AtletaID: C, FanID: f2, Importe: 2000}}, []uuid.UUID{A, B}, nil)
		if len(premios) != 2 || premios[0].Importe != 2000 || premios[1].Importe != 2000 {
			t.Fatalf("reparto con empate incorrecto: %+v", premios)
		}
	})

	t.Run("nadie acierta devolución", func(t *testing.T) {
		f1, f2 := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
		premios := repartoBote([]apuestaLote{{ID: b1, AtletaID: A, FanID: f1, Importe: 700},
			{ID: b2, AtletaID: B, FanID: f2, Importe: 300}}, []uuid.UUID{C}, map[string]int64{A.String(): 500})
		if len(premios) != 2 {
			t.Fatalf("devolución incompleta: %+v", premios)
		}
		for _, p := range premios {
			esperado := int64(700)
			if p.ApuestaID == b2 {
				esperado = 300
			}
			if p.Importe != esperado {
				t.Fatalf("devolución incorrecta: %+v", premios)
			}
		}
	})
}

// ---- starting odds from the profile ----

func TestCuotasDePartida(t *testing.T) {
	A, B, C := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	ops := []uuid.UUID{A, B, C}
	f := func(v float64) *float64 { return &v }
	mc := mercadoRow{Tipo: "categoria", Sexo: "M", Categoria: "-83"}
	perf := map[uuid.UUID]perfilAtleta{A: {Total: f(700)}, B: {SQ: f(220), BP: f(140), DL: f(260)}}
	fz := map[uuid.UUID]float64{}
	for _, a := range ops {
		if v, ok := fuerza(perf[a], nil, mc); ok {
			fz[a] = v
		}
	}
	sem := semillasDe(ops, probabilidades(ops, fz))
	tot := sumaSemillas(ops, sem)
	cA, cB, cC := cuotaDe(0, tot, 0, sem[A.String()]), cuotaDe(0, tot, 0, sem[B.String()]), cuotaDe(0, tot, 0, sem[C.String()])
	if !(cA < cB && cB < cC) || cA < CuotaMinima {
		t.Fatalf("orden de cuotas de partida: A %.2f B %.2f C %.2f", cA, cB, cC)
	}
	// a bet on C lowers C and raises A
	c2C, c2A := cuotaDe(5000, tot, 5000, sem[C.String()]), cuotaDe(5000, tot, 0, sem[A.String()])
	if !(c2C < cC && c2A > cA) {
		t.Fatalf("las apuestas no mueven la cuota: C %.2f→%.2f A %.2f→%.2f", cC, c2C, cA, c2A)
	}
	// without data, equal odds and never below 1,01
	u := semillasDe(ops, probabilidades(ops, nil))
	if u[A.String()] != u[C.String()] || cuotaDe(0, 0, 0, 0) != CuotaMinima || cuotaDe(0, 100000, 0, 1) != CuotaMaxima {
		t.Fatalf("sin datos: %+v", u)
	}
	// GL with bodyweight
	if g, ok := fuerza(perfilAtleta{Total: f(600), Peso: f(80), Sexo: "M"}, nil, mercadoRow{Tipo: "gl", Sexo: "M"}); !ok || g < 70 || g > 100 {
		t.Fatalf("GL fuera de rango: %v", g)
	}
}

// TestCuotasDePartidaNormalizadas reproduces the AEP-3 press market of production: 47 athletes, 3 with data and one
// outlier. Before: favourite x1,57 and 46 athletes stuck at x50 (x134 without the cap).
func TestCuotasDePartidaNormalizadas(t *testing.T) {
	ops := make([]uuid.UUID, 47)
	for i := range ops {
		ops[i] = uuid.Must(uuid.NewV7())
	}
	fz := map[uuid.UUID]float64{ops[0]: 220, ops[1]: 125, ops[2]: 115}
	sem := semillasDe(ops, probabilidades(ops, fz))
	tot := sumaSemillas(ops, sem)
	fav, enTope := cuotaDe(0, tot, 0, sem[ops[0].String()]), 0
	for _, a := range ops {
		if cuotaDe(0, tot, 0, sem[a.String()]) >= CuotaMaxima {
			enTope++
		}
	}
	if fav < 1.8 || enTope > 0 {
		t.Fatalf("favorito x%.2f y %d atletas en el tope", fav, enTope)
	}
	// a single absurd mark (typo) never leaves the favourite below x1,8
	ab := map[uuid.UUID]float64{ops[0]: 2000, ops[1]: 200, ops[2]: 190, ops[3]: 185}
	p := probabilidades(ops[:4], ab)
	if p[ops[0]] > probMaxFavorito+1e-9 {
		t.Fatalf("favorito sin tope: %.3f", p[ops[0]])
	}
	// one athlete with data in a big market: almost uniform
	p = probabilidades(ops, map[uuid.UUID]float64{ops[0]: 250})
	if r := p[ops[0]] / p[ops[1]]; r > 1.6 {
		t.Fatalf("con 1 de 47 con datos el prior no es casi uniforme: ratio %.2f", r)
	}
	// probabilities add up to 1
	var s float64
	for _, v := range probabilidades(ops, fz) {
		s += v
	}
	if math.Abs(s-1) > 1e-9 {
		t.Fatalf("suma %.6f", s)
	}
	// open movement market: kg per bodyweight, a lighter athlete with a better ratio is stronger
	f := func(v float64) *float64 { return &v }
	mc := mercadoRow{Tipo: "movimiento", Sexo: "M", Movimiento: "bp"}
	ligero, _ := fuerza(perfilAtleta{BP: f(150), Peso: f(66)}, nil, mc)
	pesado, _ := fuerza(perfilAtleta{BP: f(180), Peso: f(120)}, nil, mc)
	if ligero <= pesado {
		t.Fatalf("movimiento sin normalizar por peso: %.2f vs %.2f", ligero, pesado)
	}
}
