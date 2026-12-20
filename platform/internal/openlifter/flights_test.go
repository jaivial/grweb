package openlifter

import "testing"

func TestFlightsDe(t *testing.T) {
	if f := flightsDe(map[string]any{}); f != (FlightsMesa{"flight", "letras"}) {
		t.Errorf("por defecto: %+v", f)
	}
	if f := flightsDe(map[string]any{"grcupEtiquetaFlight": "grupo", "grcupNumeracionFlight": "numeros"}); f != (FlightsMesa{"grupo", "numeros"}) {
		t.Errorf("grupo y números: %+v", f)
	}
	if f := flightsDe(map[string]any{"grcupEtiquetaFlight": "otro", "grcupNumeracionFlight": 3}); f != (FlightsMesa{"flight", "letras"}) {
		t.Errorf("valores raros: %+v", f)
	}
}
