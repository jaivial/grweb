package openlifter

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAsignacionesDeHorario(t *testing.T) {
	ana, bea, juzgada := uuid.New(), uuid.New(), uuid.New()
	filas := []*fila{
		{EntryID: 1, AtletaID: &ana, Vinculo: "auto", Datos: Entrada{Name: "Ana"}},
		{EntryID: 2, AtletaID: &bea, Vinculo: "confirmado", Datos: Entrada{Name: "Bea"}},
		{EntryID: 3, AtletaID: &juzgada, Vinculo: "confirmado", Datos: Entrada{Name: "Juzgada", SquatStatus: []int{1}}},
		{EntryID: 4, Vinculo: "sin_coincidencia", Datos: Entrada{Name: "Sin atleta"}},
	}
	links := map[int]uuid.UUID{1: ana, 2: bea, 3: juzgada}
	// el horario publica el segundo día primero: el día sale de la fecha
	sn := &horarioPublicado{Numero: 9, Dias: []diaHorario{
		diaAep2("2026-12-19", 9, bea, 2),
		diaAep2("2026-12-18", 9, ana, 1),
	}}
	meet := map[string]any{"date": "2026-12-18", "lengthDays": float64(2)}
	got := asignacionesDeHorario(meet, filas, links, sn, niveles{1: "aep2", 2: "aep2"}, "aep2 · AEP 2 - GR STRENGTH CUP II · 2026-12-18", nil)

	quiero := map[int]asignacionHorario{
		1: {EntryID: 1, Day: 1, Platform: 1, Flight: "A", Lot: 1},
		2: {EntryID: 2, Day: 2, Platform: 1, Flight: "A", Lot: 2},
	}
	if len(got) != len(quiero) {
		t.Fatalf("asignaciones = %v, quiero %d (la juzgada y la sin atleta no se mueven)", got, len(quiero))
	}
	for _, a := range got {
		if q, ok := quiero[a.EntryID]; !ok || a != q {
			t.Errorf("entrada %d: %+v, quiero %+v", a.EntryID, a, quiero[a.EntryID])
		}
	}
}

func TestAsignarHorarioDiaDelMeetAtrasado(t *testing.T) {
	ana, bea, cara := uuid.New(), uuid.New(), uuid.New()
	hoy := time.Now().In(madrid).Format("2006-01-02")
	f, _ := time.Parse("2006-01-02", hoy)
	manana := f.AddDate(0, 0, 1).Format("2006-01-02")
	ayer := f.AddDate(0, 0, -1).Format("2006-01-02")
	filas := []*fila{
		{EntryID: 1, AtletaID: &ana, Vinculo: "auto", Datos: Entrada{Name: "Ana"}},
		{EntryID: 2, AtletaID: &bea, Vinculo: "confirmado", Datos: Entrada{Name: "Bea"}},
		{EntryID: 3, AtletaID: &cara, Vinculo: "confirmado", Datos: Entrada{Name: "Cara"}},
	}
	links := map[int]uuid.UUID{1: ana, 2: bea, 3: cara}
	// Meet de 1 día fechado hoy; el horario publicado tiene ayer, hoy y mañana: la mesa trabaja hoy y
	// mañana sin tocar el meet (el día sale por orden de fecha desde hoy) y ayer ya no entra.
	sn := &horarioPublicado{Numero: 9, Dias: []diaHorario{
		diaAep2(ayer, 9, cara, 3),
		diaAep2(hoy, 9, ana, 1),
		diaAep2(manana, 9, bea, 2),
	}}
	meet := map[string]any{"date": hoy, "lengthDays": float64(1)}
	got := asignacionesDeHorario(meet, filas, links, sn, nil, "", nil)
	quiero := map[int]asignacionHorario{
		1: {EntryID: 1, Day: 1, Platform: 1, Flight: "A", Lot: 1},
		2: {EntryID: 2, Day: 1, Platform: 1, Flight: "B", Lot: 2},
	}
	if len(got) != len(quiero) {
		t.Fatalf("asignaciones = %v, quiero %d (la sesión de ayer ya no entra)", got, len(quiero))
	}
	for _, a := range got {
		if q, ok := quiero[a.EntryID]; !ok || a != q {
			t.Errorf("entrada %d: %+v, quiero %+v", a.EntryID, a, q)
		}
	}
}
func TestAsignacionesDeHorarioSinHorario(t *testing.T) {
	ana := uuid.New()
	filas := []*fila{{EntryID: 1, AtletaID: &ana, Vinculo: "auto", Datos: Entrada{Name: "Ana"}}}
	if got := asignacionesDeHorario(map[string]any{"date": "2026-12-18", "lengthDays": float64(1)}, filas, map[int]uuid.UUID{1: ana}, nil, niveles{1: "aep2"}, "", nil); len(got) != 0 {
		t.Errorf("sin horario publicado no hay asignaciones: %v", got)
	}
}

// Mesa de un día con varias fechas: aunque las sesiones de ayer ya no entren, el flight es el grupo del listado
// oficial (Ord. 9xx = grupo 9 = I) y el lote su orden oficial, así no se repiten las letras de los grupos de ayer.
func TestAsignacionesDeHorarioGrupoDelListadoOficial(t *testing.T) {
	ana, bea := uuid.New(), uuid.New()
	hoy := time.Now().In(madrid).Format("2006-01-02")
	f, _ := time.Parse("2006-01-02", hoy)
	filas := []*fila{
		{EntryID: 1, AtletaID: &ana, Vinculo: "confirmado", Datos: Entrada{Name: "Ana"}},
		{EntryID: 2, AtletaID: &bea, Vinculo: "confirmado", Datos: Entrada{Name: "Bea"}},
	}
	links := map[int]uuid.UUID{1: ana, 2: bea}
	sn := &horarioPublicado{Numero: 11, Dias: []diaHorario{
		diaAep2(f.AddDate(0, 0, -1).Format("2006-01-02"), 9, uuid.New(), 1),
		{Fecha: hoy, Sesiones: []sesionHorario{{Prueba: "aep3", Inicio: f.Add(8 * time.Hour),
			Atletas: []atletaHorario{{ID: ana, Lote: 1}, {ID: bea, Lote: 2}}}}},
	}}
	meet := map[string]any{"date": "2026-12-18", "lengthDays": float64(1)}
	grupos := map[int]grupoOficial{1: {Grupo: 1, Global: 9, Orden: 917}, 2: {Grupo: 2, Global: 10, Orden: 1012}}
	got := asignacionesDeHorario(meet, filas, links, sn, nil, "", grupos)
	quiero := map[int]asignacionHorario{
		1: {EntryID: 1, Day: 1, Platform: 1, Flight: "I", Lot: 917},
		2: {EntryID: 2, Day: 1, Platform: 1, Flight: "J", Lot: 1012},
	}
	if len(got) != len(quiero) {
		t.Fatalf("asignaciones = %v, quiero %d", got, len(quiero))
	}
	for _, a := range got {
		if a != quiero[a.EntryID] {
			t.Errorf("entrada %d: %+v, quiero %+v", a.EntryID, a, quiero[a.EntryID])
		}
	}
}

func TestGlobalesOficiales(t *testing.T) {
	d18 := time.Date(2026, 12, 18, 16, 0, 0, 0, time.UTC)
	d20 := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	ofs := []oficial{{Sesion: 5, Grupo: 2, Inicio: d20}, {Sesion: 1, Grupo: 1, Inicio: d18}, {Sesion: 5, Grupo: 1, Inicio: d20}, {Sesion: 1, Grupo: 2, Inicio: d18}}
	g := globalesOficiales(ofs)
	if g[[2]int{1, 1}] != 1 || g[[2]int{1, 2}] != 2 || g[[2]int{5, 1}] != 3 || g[[2]int{5, 2}] != 4 {
		t.Errorf("grupos globales = %v", g)
	}
}
