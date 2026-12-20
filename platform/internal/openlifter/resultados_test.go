package openlifter

import (
	"testing"

	"github.com/google/uuid"
)

func TestCalcularResultados(t *testing.T) {
	meet := map[string]any{"weightClassesKgMen": []any{float64(93), float64(105), float64(120)}, "weightClassesKgWomen": []any{float64(63)}}
	ana := uuid.New()
	f := func(id int, nombre, sexo string, div string, bw float64, sq, bp, dl []float64, st [3][]int, atleta *uuid.UUID) *fila {
		v := ""
		if atleta != nil {
			v = "confirmado"
		}
		return &fila{EntryID: id, AtletaID: atleta, Vinculo: v, Datos: Entrada{ID: id, Name: nombre, Sex: sexo, Divisions: []string{div}, BodyweightKg: bw,
			SquatKg: sq, BenchKg: bp, DeadliftKg: dl, SquatStatus: st[0], BenchStatus: st[1], DeadliftStatus: st[2]}}
	}
	ok3 := []int{1, 1, 1}
	filas := []*fila{
		// AEP 3 -105: Badía 200+150+250 = 600, Padrón (sin perfil) 210+140+240 = 590 con la sentadilla más alta
		f(1, "Badia", "M", "AEP3", 104, []float64{180, 190, 200}, []float64{140, 145, 150}, []float64{230, 240, 250}, [3][]int{ok3, ok3, ok3}, &ana),
		f(2, "Padron", "M", "AEP 3 Absoluto", 100, []float64{200, 210, 215}, []float64{140, 0, 0}, []float64{240, 0, 0}, [3][]int{{1, 1, -1}, {1}, {1}}, nil),
		// tres nulos en banca: sin total
		f(3, "Nulo", "M", "AEP3", 95, []float64{150}, []float64{100, 100, 100}, []float64{200}, [3][]int{{1}, {-1, -1, -1}, {1}}, nil),
		// sin peso corporal: la categoría declarada
		f(4, "Mujer", "F", "AEP2", 0, []float64{100}, []float64{50}, []float64{120}, [3][]int{{1}, {1}, {1}}, nil),
	}
	r := calcularResultados(map[string]map[string]any{"m": meet}, map[string][]*fila{"m": filas}, map[string]map[int]grupoOficial{"m": {4: {Categoria: "63"}}})
	if r.Levantadores != 4 || len(r.Niveles) != 2 || r.Niveles[0].Nivel != "aep2" || r.Niveles[1].Nivel != "aep3" {
		t.Fatalf("niveles: %+v", r.Niveles)
	}
	m := r.Niveles[1].Sexos[0]
	if m.Sexo != "M" || len(m.Categorias) != 1 || m.Categorias[0].Categoria != "-105" {
		t.Fatalf("aep3 M: %+v", m)
	}
	c := m.Categorias[0]
	if c.Levantadores[0].Nombre != "Badia" || c.Levantadores[0].Puesto != 1 || c.Levantadores[0].Total != 600 || !c.Levantadores[0].Registrado {
		t.Errorf("primero: %+v", c.Levantadores[0])
	}
	if c.Levantadores[1].Nombre != "Padron" || c.Levantadores[1].Total != 590 || c.Levantadores[1].Registrado {
		t.Errorf("segundo: %+v", c.Levantadores[1])
	}
	if c.Levantadores[2].Nombre != "Nulo" || c.Levantadores[2].Puesto != 0 || c.Levantadores[2].Total != 0 {
		t.Errorf("sin total: %+v", c.Levantadores[2])
	}
	if c.Mejores["sq"].Nombre != "Padron" || c.Mejores["sq"].Kg != 210 || c.Mejores["dl"].Nombre != "Badia" || c.Mejores["bp"].Kg != 150 {
		t.Errorf("mejores: sq %+v bp %+v dl %+v", c.Mejores["sq"], c.Mejores["bp"], c.Mejores["dl"])
	}
	if c.Levantadores[1].Intentos["sq"][2].Resultado != "nulo" || c.Levantadores[1].Intentos["bp"][1].Resultado != "pendiente" {
		t.Errorf("intentos: %+v", c.Levantadores[1].Intentos)
	}
	if m.Absoluto == nil || m.Absoluto.Nombre == "" || m.Absoluto.GL <= 0 {
		t.Errorf("absoluto: %+v", m.Absoluto)
	}
	if r.Niveles[0].Sexos[0].Categorias[0].Categoria != "-63" {
		t.Errorf("mujer aep2: %+v", r.Niveles[0].Sexos[0].Categorias[0])
	}
}

func TestCategoriaDe(t *testing.T) {
	cl := []float64{105, 120}
	for _, c := range []struct {
		e    Entrada
		want string
	}{{Entrada{BodyweightKg: 104.2}, "-105"}, {Entrada{BodyweightKg: 121}, "120+"}, {Entrada{IntendedWeightClassKg: "120+"}, "120+"}, {Entrada{IntendedWeightClassKg: "105"}, "-105"}} {
		if g := categoriaDe(c.e, cl, ""); g != c.want {
			t.Errorf("%+v: %s, quiero %s", c.e, g, c.want)
		}
	}
}

func TestResultadosReordenanCategoriaCompartidaEntreSesiones(t *testing.T) {
	meet := map[string]any{"weightClassesKgMen": []any{float64(83), float64(93)}}
	filaSesion := func(nombre, flight string, peso, muerto float64, fallo int) *fila {
		return &fila{Datos: Entrada{
			Name: nombre, Flight: flight, Sex: "M", Divisions: []string{"AEP3"}, BodyweightKg: peso,
			SquatKg: []float64{200}, BenchKg: []float64{125}, DeadliftKg: []float64{muerto},
			SquatStatus: []int{1}, BenchStatus: []int{1}, DeadliftStatus: []int{fallo},
		}}
	}
	primera := filaSesion("Primera sesión", "I", 82, 240, 1)
	segunda := filaSesion("Segunda sesión", "K", 81, 255, 0)
	otra := filaSesion("Otra categoría", "K", 90, 260, 1)
	mesas := map[string]map[string]any{"mesa": meet}
	entradas := map[string][]*fila{"mesa": {primera, segunda, otra}}

	antes := calcularResultados(mesas, entradas, nil).Niveles[0].Sexos[0].Categorias
	if len(antes) != 2 || antes[0].Categoria != "-83" || antes[0].Levantadores[0].Nombre != primera.Datos.Name || antes[0].Levantadores[1].Puesto != 0 {
		t.Fatalf("clasificación provisional: %+v", antes)
	}
	segunda.Datos.DeadliftStatus[0] = 1
	despues := calcularResultados(mesas, entradas, nil).Niveles[0].Sexos[0].Categorias
	ls := despues[0].Levantadores
	if ls[0].Nombre != segunda.Datos.Name || ls[0].Puesto != 1 || ls[0].Total != 580 || ls[1].Nombre != primera.Datos.Name || ls[1].Puesto != 2 || ls[1].Total != 565 {
		t.Fatalf("clasificación acumulada: %+v", ls)
	}
	if despues[0].Mejores["dl"].Nombre != segunda.Datos.Name || despues[1].Levantadores[0].Puesto != 1 {
		t.Fatalf("mejores marcas y categoría independiente: %+v", despues)
	}
}
