package live

import (
	"context"
	"crypto/hmac"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/jaivial/grweb/platform/pkg/compref"
	"github.com/jaivial/grweb/platform/pkg/problem"
)

var tagPub = []string{"Público"}

// EnPlataforma is an athlete on (or waiting for) the platform, as the public sees it: name and club of every
// confirmed athlete (as the public start list /participantes); the profile link only with a public profile.
type EnPlataforma struct {
	Nombre     string     `json:"nombre"`
	Slug       string     `json:"slug,omitempty"`
	Club       string     `json:"club,omitempty"`
	Sexo       string     `json:"sexo"`
	Categoria  string     `json:"categoria"`
	Division   string     `json:"division,omitempty"`
	Movimiento string     `json:"movimiento"`
	Numero     int        `json:"numero"`
	Peso       float64    `json:"peso"`
	Votos      string     `json:"votos,omitempty"`
	Resultado  string     `json:"resultado,omitempty"`
	JuzgadoAt  *time.Time `json:"juzgadoAt,omitempty"`
	// NoRegistrado: a lifter of the OpenLifter desk without an athlete in GR Cup (name as on the desk, no profile).
	NoRegistrado bool   `json:"noRegistrado,omitempty"`
	Nivel        string `json:"nivel,omitempty" enum:"aep2,aep3"`
}

// Directo is the public live snapshot (/en-directo, the arena screen).
type Directo struct {
	Fase          string `json:"fase" enum:"antes,en_directo,finalizado"`
	Pausa         bool   `json:"pausa"`
	RetrasoMin    int    `json:"retrasoMin"`
	StreamURL     string `json:"streamUrl,omitempty"`
	ReplayURL     string `json:"replayUrl,omitempty"`
	StreamHome    bool   `json:"streamHome,omitempty" doc:"La home muestra la emisión (solo en directo)"`
	TarimaVisible bool   `json:"tarimaVisible" doc:"/en-directo muestra la pestaña «En la tarima»"`
	Espectadores  int    `json:"espectadores"`
	Sesion        *struct {
		Hora   string `json:"hora" doc:"Hora de inicio (HH:MM, Europe/Madrid)"`
		Titulo string `json:"titulo"`
	} `json:"sesion,omitempty"`
	Movimiento string         `json:"movimiento"`
	Ronda      int            `json:"ronda"`
	TurnoAt    *time.Time     `json:"turnoAt,omitempty"`
	Actual     *EnPlataforma  `json:"actual,omitempty"`
	Ultimo     *EnPlataforma  `json:"ultimo,omitempty" doc:"Último intento juzgado (de la sesión; el de la mesa para atletas sin perfil de la competición o de otra sesión del grupo mezclado)"`
	Siguientes []EnPlataforma `json:"siguientes"`
	// The provisional ranking of the categories of the current sesion.
	Clasificacion []Categoria `json:"clasificacion"`
	// Before the event: the first block (and the time it starts). Without published schedule the flights are not
	// exposed: Titulo stays empty and Inicio is the start of the event (doors), so the page can only count down to it.
	Proximo *struct {
		Titulo string    `json:"titulo"`
		Inicio time.Time `json:"inicio"`
	} `json:"proximo,omitempty"`
	// HorariosPublicados: the «Publicar horarios» switch. While false the page must not offer the flights (nor the
	// calendar of the schedule, which answers 404).
	HorariosPublicados   bool `json:"horariosPublicados"`
	ResultadosPublicados bool `json:"resultadosPublicados"`
}

// inicioEvento is the start the live page counts down to while the schedule is not public: the doors (08:30, the
// planner's default) of the first date of the event.
func inicioEvento(c compref.Comp) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", c.FechaInicio+" 08:30", madrid)
	if err != nil {
		return time.Time{}
	}
	return t
}

func enPlataforma(a *atleta, mov string, n int, peso float64) *EnPlataforma {
	x := &EnPlataforma{Nombre: a.Nombre, Club: a.Club, Sexo: a.Sexo, Categoria: a.Categoria, Division: a.DivisionNombre, Movimiento: mov, Numero: n, Peso: peso, Nivel: a.Prueba}
	if a.Publico {
		x.Slug = a.Slug
	}
	return x
}

// desdeMesa is an entry of the OpenLifter desk's order on the public live.
func desdeMesa(p *plan, x *TurnoAtletaOL) *EnPlataforma {
	if x.AtletaID != nil {
		if a := p.Atletas[*x.AtletaID]; a != nil {
			return enPlataforma(a, x.Movimiento, x.Numero, x.Peso)
		}
	}
	return &EnPlataforma{Nombre: x.Nombre, Sexo: x.Sexo, Categoria: x.Categoria, Movimiento: x.Movimiento, Numero: x.Numero, Peso: x.Peso, Nivel: x.Nivel, NoRegistrado: true}
}

func (s *Svc) directoPublico(ctx context.Context, c compref.Comp) (*Directo, error) {
	key := "dir:" + c.ID.String() + ":" + s.version(ctx, c.ID)
	var d Directo
	if s.cache.Get(ctx, key, &d) {
		d.Espectadores = s.espectadores(ctx, c.ID)
		return &d, nil
	}
	e, err := s.estadoLeer(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	p, err := s.cargarPlan(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	t, err := cargarIntentos(ctx, s.a.DB, c.ID)
	if err != nil {
		return nil, err
	}
	recs, err := cargarRecords(ctx, s.a.DB, c.ID)
	if err != nil {
		return nil, err
	}
	d = Directo{Fase: e.Fase, Pausa: e.Pausa, RetrasoMin: e.RetrasoMin, Movimiento: e.Movimiento, TarimaVisible: e.TarimaVisible,
		Siguientes: []EnPlataforma{}, Clasificacion: []Categoria{}, HorariosPublicados: p.HorariosPublicados}
	if e.StreamVisible { // hidden from the backoffice: no video at all, in any phase
		d.StreamURL, d.ReplayURL = e.StreamURL, e.ReplayURL
		d.StreamHome = e.StreamHome && e.Fase == "en_directo" && e.StreamURL != ""
	}
	var n int
	_ = s.a.DB.QueryRow(ctx, `SELECT count(*) FROM resultados WHERE competition_id = $1`, c.ID).Scan(&n)
	d.ResultadosPublicados = n > 0
	// First block: the earliest sesion not finished (before the event, what /en-directo counts down to). Only with the
	// schedule published («Publicar horarios»): while it is hidden the page counts down to the start of the event and
	// names no block (the published version is the desk's plan, not public information).
	if p.HorariosPublicados {
		for i := range p.Sesiones {
			f := &p.Sesiones[i]
			if sesionCompleta(f, t) {
				continue
			}
			if d.Proximo == nil || f.Inicio.Before(d.Proximo.Inicio) {
				d.Proximo = &struct {
					Titulo string    `json:"titulo"`
					Inicio time.Time `json:"inicio"`
				}{f.Titulo, f.Inicio}
			}
		}
	} else if ini := inicioEvento(c); !ini.IsZero() {
		d.Proximo = &struct {
			Titulo string    `json:"titulo"`
			Inicio time.Time `json:"inicio"`
		}{"", ini}
	}
	if e.SesionID != nil && e.Fase != "antes" {
		if f := p.sesion(*e.SesionID); f != nil {
			d.Sesion = &struct {
				Hora   string `json:"hora" doc:"Hora de inicio (HH:MM, Europe/Madrid)"`
				Titulo string `json:"titulo"`
			}{f.Hora, f.Titulo}
			ronda, cola := orden(p, f, t, e.Movimiento)
			d.Ronda = ronda
			d.TurnoAt = e.TurnoAt
			if len(cola) > 0 && cola[0].Numero == ronda && e.Fase == "en_directo" {
				d.Actual = enPlataforma(cola[0].Atleta, e.Movimiento, cola[0].Numero, cola[0].Peso)
				for _, x := range cola[1:] {
					if len(d.Siguientes) == 3 {
						break
					}
					d.Siguientes = append(d.Siguientes, *enPlataforma(x.Atleta, e.Movimiento, x.Numero, x.Peso))
				}
			}
			// The OpenLifter desk runs this sesion and lift: its order wins, lifters without a GR Cup profile included.
			var mesa *turnoMesa
			if tm := s.leerTurno(ctx, c.ID, f.ID, e.Movimiento); tm != nil && e.Fase == "en_directo" {
				mesa = tm
				d.Actual, d.Siguientes = nil, []EnPlataforma{}
				if tm.Turno.Actual != nil {
					d.Actual = desdeMesa(p, tm.Turno.Actual)
					d.Ronda = tm.Turno.Actual.Numero
				}
				for i := range tm.Turno.Siguientes {
					if len(d.Siguientes) == 3 {
						break
					}
					d.Siguientes = append(d.Siguientes, *desdeMesa(p, &tm.Turno.Siguientes[i]))
				}
			}
			// last judged attempt of this sesion (lights on the screen)
			var last *intento
			for _, x := range f.Atletas {
				for _, m := range movs {
					for k := 1; k <= 3; k++ {
						if it := t.get(x.ID, m, k); it.resuelto() && it.JuzgadoAt != nil && (last == nil || it.JuzgadoAt.After(*last.JuzgadoAt)) {
							last = it
						}
					}
				}
			}
			if last != nil && p.Atletas[last.AtletaID] != nil {
				u := enPlataforma(p.Atletas[last.AtletaID], last.Mov, last.Numero, last.Peso)
				u.Votos, u.Resultado, u.JuzgadoAt = last.Votos, last.Resultado, last.JuzgadoAt
				d.Ultimo = u
			}
			// The lifter on the platform owns the lights when the desk carries their verdict: a lifter without a GR
			// Cup profile, or of another sesion of a mixed group, never reaches the intentos of this sesion (the
			// intentos-based ultimo would stay on an older athlete of the sesion). The verdict is HELD while the
			// desk moves to the next lifter, so the snapshot never flashes the sesion's older athlete in between.
			if mesa != nil && mesa.Veredicto != nil {
				propia := last != nil && mesa.Veredicto.AtletaID != nil && last.AtletaID == *mesa.Veredicto.AtletaID &&
					last.Mov == mesa.Veredicto.Movimiento && last.Numero == mesa.Veredicto.Numero
				if !propia {
					u := desdeMesa(p, mesa.Veredicto)
					u.Resultado, u.JuzgadoAt = mesa.Veredicto.Resultado, mesa.JuzgadoAt
					d.Ultimo = u
				}
			}
			seen := map[string]bool{}
			for _, x := range f.Atletas {
				if a := p.Atletas[x.ID]; a != nil {
					k := clave(a.Sexo, a.Categoria)
					if !seen[k] {
						seen[k] = true
						d.Clasificacion = append(d.Clasificacion, clasificar(p, t, recs, k, true))
					}
				}
			}
			ordenarCategorias(d.Clasificacion)
		}
	}
	s.cache.Set(ctx, key, d, 5*time.Second) // short: a phase change without a version bump shows within 5 s
	d.Espectadores = s.espectadores(ctx, c.ID)
	return &d, nil
}

func (s *Svc) registerPublic() {
	api := s.a.API
	type slugIn struct {
		Slug string `path:"slug" pattern:"^[a-z0-9-]{2,41}$"`
	}
	type dirOut struct {
		CacheControl string `header:"Cache-Control"`
		Body         *Directo
	}
	huma.Register(api, huma.Operation{OperationID: "directo-publico", Method: http.MethodGet, Path: "/api/competiciones/{slug}/directo", Summary: "Directo: quién está en la plataforma, siguientes y clasificación provisional", Tags: tagPub},
		func(ctx context.Context, in *slugIn) (*dirOut, error) {
			c, err := s.comps.Public(ctx, in.Slug)
			if err != nil {
				return nil, err
			}
			d, err := s.directoPublico(ctx, c)
			if err != nil {
				return nil, err
			}
			return &dirOut{CacheControl: "no-cache", Body: d}, nil
		})

	type espOut struct {
		CacheControl string `header:"Cache-Control"`
		Body         struct {
			Espectadores int `json:"espectadores"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "directo-espectadores", Method: http.MethodGet, Path: "/api/competiciones/{slug}/directo/espectadores", Summary: "Directo: personas con /en-directo abierto (sondeo ligero del contador)", Tags: tagPub},
		func(ctx context.Context, in *slugIn) (*espOut, error) {
			c, err := s.comps.Public(ctx, in.Slug)
			if err != nil {
				return nil, err
			}
			o := &espOut{CacheControl: "no-cache"}
			o.Body.Espectadores = s.espectadores(ctx, c.ID)
			return o, nil
		})

	type resOut struct {
		CacheControl string `header:"Cache-Control"`
		Body         *ResultadosPublicos
	}
	huma.Register(api, huma.Operation{OperationID: "resultados-publicos", Method: http.MethodGet, Path: "/api/competiciones/{slug}/resultados", Summary: "Resultados publicados por categoría y mejores levantadores (GL)", Tags: tagPub},
		func(ctx context.Context, in *slugIn) (*resOut, error) {
			o, err := s.resultadosPublicos(ctx, in.Slug)
			if err != nil {
				return nil, err
			}
			return &resOut{CacheControl: "public, max-age=30", Body: o}, nil
		})

	// The arena screen: the live snapshot plus its settings, behind the signed URL of «Pantalla del pabellón».
	type panIn struct {
		Slug   string `path:"slug" pattern:"^[a-z0-9-]{2,41}$"`
		Token  string `query:"token" maxLength:"64"`
		Previa bool   `query:"previa" doc:"Vista previa del backoffice: no cuenta como pantalla en línea"`
	}
	type panOut struct {
		CacheControl string `header:"Cache-Control"`
		Body         struct {
			Directo  *Directo `json:"directo"`
			Pantalla Pantalla `json:"pantalla"`
			Nombre   string   `json:"nombre"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "pantalla-publica", Method: http.MethodGet, Path: "/api/competiciones/{slug}/pantalla", Summary: "Pantalla del pabellón (enlace firmado)", Tags: tagPub},
		func(ctx context.Context, in *panIn) (*panOut, error) {
			c, err := s.comps.Public(ctx, in.Slug)
			if err != nil {
				return nil, err
			}
			e, err := s.estadoLeer(ctx, c.ID)
			if err != nil {
				return nil, err
			}
			if !hmac.Equal([]byte(s.tokenPantalla(c.ID, max(e.Pantalla.Ver, 1))), []byte(strings.TrimSpace(in.Token))) {
				return nil, problem.New(http.StatusForbidden, "PANTALLA_ENLACE_NO_VALIDO", "Este enlace de pantalla ya no vale. Copia el nuevo desde «Directo › Pantalla del pabellón».")
			}
			d, err := s.directoPublico(ctx, c)
			if err != nil {
				return nil, err
			}
			if !in.Previa {
				_ = s.a.Redis.Set(ctx, s.a.Keys.Of("live", "pantalla-ping", c.ID.String()), time.Now().Unix(), 24*time.Hour).Err()
			}
			o := &panOut{CacheControl: "no-store"}
			o.Body.Directo, o.Body.Pantalla, o.Body.Nombre = d, e.Pantalla, c.Nombre
			return o, nil
		})
}

var _ = uuid.Nil
