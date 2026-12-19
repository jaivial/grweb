package raffle

import "testing"

func TestPremioPublico(t *testing.T) {
	if premio(nil, nil, nil, nil, false) != nil {
		t.Fatal("un boleto sin ítem no tiene premio")
	}
	n, d, img := "Cinturón SBD", "Talla a elegir", "https://cdn/x.webp"
	p := premio(&n, &d, &img, map[string]string{"nombre": "SBD belt"}, false)
	if p.Nombre != n || p.Descripcion != d || p.ImagenURL == nil || *p.ImagenURL != img {
		t.Fatalf("premio en español: %+v", p)
	}
	p = premio(&n, &d, nil, map[string]string{"nombre": "SBD belt"}, true)
	if p.Nombre != "SBD belt" || p.Descripcion != d || p.ImagenURL != nil {
		t.Fatalf("en inglés traduce lo que hay y conserva el resto: %+v", p)
	}
}
