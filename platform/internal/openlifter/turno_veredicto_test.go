package openlifter

import "testing"

// OpenLifter pasa al siguiente en cuanto se pulsa Good Lift: el turno llega con el siguiente en la barra y el
// veredicto del que acaba de levantar (sin perfil en GR Cup) viaja como «veredicto».
func TestTurnoLiveVeredictoDeLaBarraAnterior(t *testing.T) {
	filas := []*fila{
		{EntryID: 1, Vinculo: "padron", Datos: Entrada{Name: "Fernandez Gil Victor", SquatKg: []float64{140}, SquatStatus: []int{1}}},
		{EntryID: 2, Vinculo: "padron", Datos: Entrada{Name: "Coch", SquatKg: []float64{150}, SquatStatus: []int{0}}},
	}
	turno := &Turno{Actual: &TurnoEntrada{EntryID: 2, Numero: 1}}
	out := turnoLive(turno, "S", filas, nil, niveles{}, 1, "", &barraPrevia{EntryID: 1, Numero: 1, Lift: "S", Pendiente: true})
	v, ok := out["veredicto"].(map[string]any)
	if !ok || v["nombre"] != "Fernandez Gil Victor" || v["resultado"] != "valido" || v["numero"] != 1 {
		t.Fatalf("veredicto = %v", out["veredicto"])
	}
	// ya estaba juzgado en el envío anterior (el operario navega por intentos): no se repite
	out = turnoLive(turno, "S", filas, nil, niveles{}, 1, "", &barraPrevia{EntryID: 1, Numero: 1, Lift: "S"})
	if out["veredicto"] != nil {
		t.Errorf("veredicto repetido: %v", out["veredicto"])
	}
	// sigue en la barra: sin veredicto aparte
	out = turnoLive(&Turno{Actual: &TurnoEntrada{EntryID: 1, Numero: 1}}, "S", filas, nil, niveles{}, 1, "", &barraPrevia{EntryID: 1, Numero: 1, Lift: "S", Pendiente: true})
	if out["veredicto"] != nil {
		t.Errorf("veredicto con el mismo en la barra: %v", out["veredicto"])
	}
}
