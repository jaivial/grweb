package live

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// decidirSeguimiento paces the desk: the live keeps its sesion unless the signal is clear (nobody of the live
// sesion on the desk, or a strict majority of the desk held for seguidanzaMinima) and never goes back in days.
func TestDecidirSeguimiento(t *testing.T) {
	actual := uuid.Must(uuid.NewV7()) // the sesion the live shows
	otra := uuid.Must(uuid.NewV7())   // the sesion the desk's majority is in
	cur := &sesion{ID: actual, Dia: "2026-12-19", Hora: "09:00"}
	candidata := &sesion{ID: otra, Dia: "2026-12-19", Hora: "13:00"}
	candidataAyer := &sesion{ID: otra, Dia: "2026-12-18", Hora: "17:00"}
	ahora := time.UnixMilli(1_000_000)
	marca := &rachaSeguimiento{Sesion: otra, Desde: ahora.UnixMilli()}

	if actual == uuid.Nil || otra == uuid.Nil {
		t.Fatal("ids vacíos")
	}

	casos := []struct {
		nombre    string
		cur       *sesion
		f         *sesion
		votos     map[uuid.UUID]int
		racha     *rachaSeguimiento
		ahora     time.Time
		quiereF   *sesion // nil: keep the live where it is
		quiereR   *rachaSeguimiento
		quiereMot string
	}{
		{
			nombre: "la mesa muestra un grupo de un día anterior: no retrocede",
			cur:    cur, f: candidataAyer,
			votos: map[uuid.UUID]int{actual: 3, otra: 5},
			ahora: ahora,
			quiereMot: refusoDia,
		},
		{
			nombre: "nadie de la sesión en vivo está en la mesa: la sigue enseguida",
			cur:    cur, f: candidata,
			votos: map[uuid.UUID]int{actual: 0, otra: 4},
			ahora: ahora,
			quiereF:   candidata,
			quiereMot: "",
		},
		{
			nombre: "empate: se queda donde está",
			cur:    cur, f: candidata,
			votos: map[uuid.UUID]int{actual: 3, otra: 3},
			ahora: ahora,
			quiereMot: refusoMayoria,
		},
		{
			nombre: "minoría: se queda donde está",
			cur:    cur, f: candidata,
			votos: map[uuid.UUID]int{actual: 4, otra: 3},
			ahora: ahora,
			quiereMot: refusoMayoria,
		},
		{
			nombre: "mayoría estricta recién llegada: arranca la ventana",
			cur:    cur, f: candidata,
			votos: map[uuid.UUID]int{actual: 3, otra: 4},
			ahora: ahora,
			quiereR:   marca,
			quiereMot: refusoVentana,
		},
		{
			nombre: "mayoría sostenida dentro de la ventana: sigue contando",
			cur:    cur, f: candidata,
			votos:     map[uuid.UUID]int{actual: 3, otra: 4},
			racha:     &rachaSeguimiento{Sesion: otra, Desde: ahora.UnixMilli() - 5_000},
			ahora:     ahora,
			quiereR:   &rachaSeguimiento{Sesion: otra, Desde: ahora.UnixMilli() - 5_000}, // el Desde no se reinicia
			quiereMot: refusoVentana,
		},
		{
			nombre: "mayoría sostenida fuera de la ventana: la sigue",
			cur:    cur, f: candidata,
			votos:     map[uuid.UUID]int{actual: 3, otra: 4},
			racha:     &rachaSeguimiento{Sesion: otra, Desde: ahora.UnixMilli() - int64(seguidanzaMinima/time.Millisecond) - 1},
			ahora:     ahora,
			quiereF:   candidata,
			quiereMot: "",
		},
		{
			nombre: "la mayoría cambia de candidata: la ventana empieza de cero",
			cur:    cur, f: candidata,
			votos:     map[uuid.UUID]int{actual: 3, otra: 4},
			racha:     &rachaSeguimiento{Sesion: actual, Desde: ahora.UnixMilli() - int64(seguidanzaMinima/time.Millisecond) - 1},
			ahora:     ahora,
			quiereR:   marca,
			quiereMot: refusoVentana,
		},
	}

	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			f, racha, motivo := decidirSeguimiento(actual, c.cur, c.f, c.votos, c.racha, c.ahora)
			if motivo != c.quiereMot {
				t.Fatalf("motivo = %q, quiere %q", motivo, c.quiereMot)
			}
			switch {
			case c.quiereF == nil && f != nil:
				t.Fatalf("sesion = %v, quiere quedarse donde está", f.ID)
			case c.quiereF != nil && (f == nil || f.ID != c.quiereF.ID):
				t.Fatalf("sesion = %v, quiere %v", f, c.quiereF.ID)
			}
			switch {
			case c.quiereR == nil && racha != nil:
				t.Fatalf("racha = %+v, quiere ninguna", racha)
			case c.quiereR != nil && (racha == nil || racha.Sesion != c.quiereR.Sesion || racha.Desde != c.quiereR.Desde):
				t.Fatalf("racha = %+v, quiere %+v", racha, c.quiereR)
			}
		})
	}
}
