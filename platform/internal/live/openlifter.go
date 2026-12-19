package live

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/auth"
	"github.com/jaivial/grweb/platform/pkg/db"
	"github.com/jaivial/grweb/platform/pkg/events"
)

// The OpenLifter desk (openlifter service) is the source of truth of the weights and of good / no lift while it
// runs the competition: it sends the state it has, and live reconciles its attempts with it. It emits the same
// events as the backoffice desk, so /en-directo, /horarios, the arena screen and the backoffice follow it by SSE.
//
// Rules:
//   - an attempt OpenLifter has (weight > 0) and live has not: created, judged if OpenLifter judged it;
//   - pending in live: OpenLifter's weight and result win;
//   - judged in live with another result or weight: corrected, with «OpenLifter» as the reason (audit);
//   - judged in live and pending in OpenLifter (lights entered first from another device): kept;
//   - live never deletes an attempt because OpenLifter has none: the next attempt may just not be declared yet.
//
// OpenLifter only knows good / no lift: the lights (votos) stay empty unless they came from the judges.

// IntentoOL is an attempt as the OpenLifter desk has it.
type IntentoOL struct {
	Movimiento string  `json:"movimiento" enum:"sq,bp,dl"`
	Numero     int     `json:"numero" minimum:"1" maximum:"3"`
	Peso       float64 `json:"peso" minimum:"0" maximum:"600"`
	Resultado  string  `json:"resultado" enum:"pendiente,valido,nulo"`
}

// AtletaOL is an athlete's attempts on the OpenLifter desk.
type AtletaOL struct {
	AtletaID uuid.UUID   `json:"atletaId"`
	Intentos []IntentoOL `json:"intentos" maxItems:"9"`
}

// SyncOL is what the openlifter service sends.
type SyncOL struct {
	Por    string `json:"por" maxLength:"120" doc:"Quién opera la mesa (auditoría)"`
	Estado *struct {
		Atletas    []uuid.UUID `json:"atletas" maxItems:"100" doc:"Atletas del grupo que la mesa tiene en pantalla: el sesion en directo es el suyo"`
		Movimiento string      `json:"movimiento" enum:"sq,bp,dl"`
		Juzgado    *bool       `json:"juzgado,omitempty" doc:"La mesa ya ha juzgado algún intento de ese grupo. Sin juzgar, el directo solo lo sigue si ya está en directo"`
	} `json:"estado,omitempty" doc:"Grupo y movimiento que la mesa tiene en pantalla"`
	Turno   *TurnoOL   `json:"turno,omitempty" doc:"Orden de la mesa: quién está en la barra y quién sigue, también sin perfil en GR Cup"`
	Atletas []AtletaOL `json:"atletas" maxItems:"500"`
}

// TurnoAtletaOL is an entry of the desk's order. Without AtletaID the lifter has no athlete in GR Cup: the live shows
// the turn with the name on the desk, flagged «no registrado», instead of skipping it.
type TurnoAtletaOL struct {
	AtletaID   *uuid.UUID `json:"atletaId,omitempty"`
	Nombre     string     `json:"nombre" maxLength:"200"`
	Sexo       string     `json:"sexo" maxLength:"2"`
	Categoria  string     `json:"categoria" maxLength:"10"`
	Movimiento string     `json:"movimiento" enum:"sq,bp,dl"`
	Numero     int        `json:"numero" minimum:"1" maximum:"3"`
	Peso       float64    `json:"peso" minimum:"0" maximum:"600"`
	// Resultado of that attempt as the desk has it (OpenLifter only knows good / no lift): it carries the lights
	// for lifters without a GR Cup profile, or of another sesion of a mixed group, whose verdicts never reach the
	// intentos of the sesion the live shows.
	Resultado string `json:"resultado,omitempty" enum:"valido,nulo"`
	// Nivel AEP of the lifter (the athlete's own when linked; the desk meet's for its day otherwise).
	Nivel string `json:"nivel,omitempty" enum:"aep2,aep3"`
}

// TurnoOL is the desk's lifting order.
type TurnoOL struct {
	Actual     *TurnoAtletaOL  `json:"actual,omitempty"`
	Siguientes []TurnoAtletaOL `json:"siguientes" maxItems:"10"`
}

// turnoMesa is the desk's order kept for the public live (Redis, 12 h): valid while the live shows that sesion and lift.
type turnoMesa struct {
	Sesion     uuid.UUID `json:"sesion"`
	Movimiento string    `json:"movimiento"`
	Turno      TurnoOL   `json:"turno"`
	// The last verdict the desk carried for its lifter on the platform, held while the desk moves to the next
	// one (the snapshot's ultimo keeps it and the frontend's window expires it; falling back to the intentos of
	// the sesion would flash an older athlete on every transition). JuzgadoAt is when that verdict arrived: a
	// re-sent identical turno reuses it, so the stored JSON stays stable between syncs.
	Veredicto *TurnoAtletaOL `json:"veredicto,omitempty"`
	JuzgadoAt *time.Time     `json:"juzgadoAt,omitempty"`
}

func (s *Svc) turnoKey(cid uuid.UUID) string { return s.a.Keys.Of("live", "turno-mesa", cid.String()) }

// juzgadoDe stamps the moment the desk's verdict arrived (nil while the lifter on the platform is still lifting).
func juzgadoDe(t *TurnoOL) *time.Time {
	if t.Actual == nil || t.Actual.Resultado == "" {
		return nil
	}
	n := time.Now()
	return &n
}

// guardarTurno keeps the desk's order of the sesion its group resolved to and, when it changed, bumps the live
// version and emits directo.turno so /en-directo and the arena screen refetch. Only while the live shows that sesion:
// a desk on another group never paints its order on the sesion in progress.
func (s *Svc) guardarTurno(ctx context.Context, cid, sesion uuid.UUID, t *TurnoOL) {
	e, err := s.estadoLeer(ctx, cid)
	if err != nil || e.Fase != "en_directo" || e.SesionID == nil || *e.SesionID != sesion {
		return
	}
	raw, _ := s.a.Redis.Get(ctx, s.turnoKey(cid)).Bytes()
	var previa turnoMesa
	// Mismo intento en plataforma (atleta, intento y veredicto): se reutiliza el veredicto y su sello, y el JSON
	// queda estable entre syncs (la deduplicación de abajo funciona y el chip del frontend expira a los 8 s de
	// su momento real). Un turno distinto sella con el momento de la llegada.
	// El veredicto de la mesa se sostiene (con su sello) mientras la barra no cambie; un turno nuevo con
	// veredicto lo reemplaza con el momento de la llegada. Sin esto, al avanzar la mesa el veredicto
	// sostenido perdería su sello y el chip del frontend no tendría su ventana.
	veredicto, juzgado := previa.Veredicto, previa.JuzgadoAt
	if t.Actual != nil && t.Actual.Resultado != "" && !reflect.DeepEqual(previa.Turno, *t) {
		veredicto, juzgado = t.Actual, juzgadoDe(t)
	}
	v, err := json.Marshal(turnoMesa{Sesion: *e.SesionID, Movimiento: e.Movimiento, Turno: *t, Veredicto: veredicto, JuzgadoAt: juzgado})
	if err != nil {
		return
	}
	if string(raw) == string(v) {
		return
	}
	if err := s.a.Redis.Set(ctx, s.turnoKey(cid), v, 12*time.Hour).Err(); err != nil {
		s.a.Log.Warn("directo.turno_mesa", "err", err)
		return
	}
	s.bump(ctx, cid)
	_ = db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
		return evento(ctx, tx, cid, "directo.turno", map[string]any{"movimiento": e.Movimiento})
	})
}

// rachaSeguimiento is the strict majority the desk has held for another sesion (Redis, 10 min): the live only
// follows it when it holds for seguidanzaMinima, so a flip of one athlete never moves the live.
type rachaSeguimiento struct {
	Sesion uuid.UUID `json:"sesion"`
	Desde  int64     `json:"desde"` // Unix ms of the first sync with that strict majority
}

// seguidanzaMinima is the time a strict majority of the desk must hold before the live follows it to another
// sesion. The desk syncs every few seconds, so it is a handful of syncs.
const seguidanzaMinima = 10 * time.Second

// Motives of decidirSeguimiento when it refuses to follow the desk.
const (
	refusoDia     = "dia"     // the candidate is a sesion of an earlier day
	refusoMayoria = "mayoria" // the candidate has no strict majority of the desk
	refusoVentana = "ventana" // the strict majority has not held for seguidanzaMinima yet
)

// decidirSeguimiento decides whether the desk's candidate sesion f may move the live off actual (see
// syncOpenLifter). cur is the sesion the live shows (nil when it is no longer published) and votos are the
// athletes of the desk per published sesion. It returns the sesion to show (nil: keep the live where it is),
// the pending strict majority to store (nil: drop it) and, when refused, why.
func decidirSeguimiento(actual uuid.UUID, cur, f *sesion, votos map[uuid.UUID]int, racha *rachaSeguimiento, ahora time.Time) (*sesion, *rachaSeguimiento, string) {
	if cur != nil && f.Dia < cur.Dia {
		return nil, nil, refusoDia
	}
	if votos[actual] == 0 {
		return f, nil, "" // nobody of the live sesion is on the desk: the desk moved on, follow it at once
	}
	if votos[f.ID] <= votos[actual] {
		return nil, nil, refusoMayoria // ties keep the sesion the live shows
	}
	if racha != nil && racha.Sesion == f.ID {
		if time.Duration(ahora.UnixMilli()-racha.Desde)*time.Millisecond >= seguidanzaMinima {
			return f, nil, "" // the strict majority held: the live follows the desk
		}
		return nil, racha, refusoVentana // still inside the window: keep counting
	}
	return nil, &rachaSeguimiento{Sesion: f.ID, Desde: ahora.UnixMilli()}, refusoVentana // the window starts over
}

func (s *Svc) rachaSeguimientoKey(cid uuid.UUID) string {
	return s.a.Keys.Of("live", "racha-mesa", cid.String())
}

// rachaSeguimiento reads the pending strict majority (nil when there is none or Redis fails: the live then just
// keeps its sesion).
func (s *Svc) rachaSeguimiento(ctx context.Context, cid uuid.UUID) *rachaSeguimiento {
	raw, err := s.a.Redis.Get(ctx, s.rachaSeguimientoKey(cid)).Bytes()
	if err != nil {
		return nil
	}
	var r rachaSeguimiento
	if json.Unmarshal(raw, &r) != nil {
		return nil
	}
	return &r
}

// guardarRachaSeguimiento stores or drops the pending strict majority (best effort: it only paces the desk).
func (s *Svc) guardarRachaSeguimiento(ctx context.Context, cid uuid.UUID, r *rachaSeguimiento) {
	if r == nil {
		_ = s.a.Redis.Del(ctx, s.rachaSeguimientoKey(cid)).Err()
		return
	}
	if b, err := json.Marshal(r); err == nil {
		_ = s.a.Redis.Set(ctx, s.rachaSeguimientoKey(cid), b, 10*time.Minute).Err()
	}
}

// leerTurno is the desk's order (with the verdict it carries, if any) when it belongs to the sesion and lift
// the live shows.
func (s *Svc) leerTurno(ctx context.Context, cid, sesion uuid.UUID, mov string) *turnoMesa {
	v, err := s.a.Redis.Get(ctx, s.turnoKey(cid)).Bytes()
	if err != nil {
		return nil
	}
	var t turnoMesa
	if json.Unmarshal(v, &t) != nil || t.Sesion != sesion || t.Movimiento != mov {
		return nil
	}
	return &t
}

// AvisoOL is something that could not be applied.
type AvisoOL struct {
	AtletaID uuid.UUID `json:"atletaId,omitempty"`
	Mensaje  string    `json:"mensaje"`
}

// ResultadoSyncOL counts what changed.
type ResultadoSyncOL struct {
	Intentos     int       `json:"intentos" doc:"Intentos creados o con el peso cambiado"`
	Veredictos   int       `json:"veredictos"`
	Correcciones int       `json:"correcciones"`
	Estado       bool      `json:"estado" doc:"Cambió el sesion o el movimiento en directo"`
	Avisos       []AvisoOL `json:"avisos"`
}

func (s *Svc) registerOpenLifter() {
	type in struct {
		CID  uuid.UUID `path:"cid"`
		Body SyncOL
	}
	type out struct{ Body ResultadoSyncOL }
	huma.Register(s.a.API, huma.Operation{OperationID: "internal-directo-openlifter", Method: http.MethodPut, Path: "/internal/competiciones/{cid}/directo/openlifter",
		Summary: "Estado de la mesa de OpenLifter (solo openlifter)", Tags: []string{"Interno"}, Hidden: true, MaxBodyBytes: 2 << 20},
		func(ctx context.Context, x *in) (*out, error) {
			if _, err := auth.RequireService(ctx); err != nil {
				return nil, err
			}
			r, err := s.syncOpenLifter(ctx, x.CID, x.Body)
			if err != nil {
				return nil, err
			}
			return &out{Body: r}, nil
		})
}

func (s *Svc) syncOpenLifter(ctx context.Context, cid uuid.UUID, b SyncOL) (ResultadoSyncOL, error) {
	res := ResultadoSyncOL{Avisos: []AvisoOL{}}
	por := strings.TrimSpace(b.Por)
	if por == "" {
		por = "OpenLifter"
	}
	p, err := s.cargarPlan(ctx, cid)
	if err != nil {
		return res, err
	}
	var f *sesion
	votos := map[uuid.UUID]int{}
	sinCandidato := false
	if b.Estado != nil {
		// OpenLifter groups its own sesiones: the live sesion is the published one most of the group's athletes are in.
		for _, id := range b.Estado.Atletas {
			if a := p.Atletas[id]; a != nil && a.Sesion != uuid.Nil {
				votos[a.Sesion]++
				if f == nil || votos[a.Sesion] > votos[f.ID] {
					f = p.sesion(a.Sesion)
				}
			}
		}
		sinCandidato = f == nil
	}
	err = db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
		res = ResultadoSyncOL{Avisos: []AvisoOL{}}
		e, err := s.estado(ctx, tx, cid, true)
		if err != nil {
			return err
		}
		t, err := cargarIntentos(ctx, tx, cid)
		if err != nil {
			return err
		}
		for _, x := range b.Atletas {
			a := p.Atletas[x.AtletaID]
			if a == nil || a.Sesion == uuid.Nil {
				res.Avisos = append(res.Avisos, AvisoOL{x.AtletaID, "No está en los horarios publicados: sus intentos no salen en el directo."})
				continue
			}
			// Los intentos juzgados que la mesa ya no tiene (borrados en OpenLifter) se quitan de la web: una vez por
			// atleta, también cuando la mesa ya no le manda ningún intento.
			movs := make([]string, 0, len(x.Intentos))
			nums := make([]int32, 0, len(x.Intentos))
			for _, it := range x.Intentos {
				if it.Peso > 0 {
					movs = append(movs, it.Movimiento)
					nums = append(nums, int32(it.Numero))
				}
			}
			tag, err := tx.Exec(ctx, `DELETE FROM intentos cur WHERE cur.competition_id = $1 AND cur.atleta_id = $2 AND cur.resultado <> 'pendiente' AND cur.numero <= 3
				AND NOT EXISTS (SELECT 1 FROM unnest($3::text[], $4::int[]) AS enviados(mov, numero) WHERE enviados.mov = cur.movimiento AND enviados.numero = cur.numero)`, cid, a.ID, movs, nums)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				res.Correcciones++
				if err := evento(ctx, tx, cid, "directo.correccion", map[string]any{"sesionId": a.Sesion}); err != nil {
					return err
				}
				t, err = cargarIntentos(ctx, tx, cid) // the deleted ones are no longer «current»
				if err != nil {
					return err
				}
			}
			for _, it := range x.Intentos {
				if it.Peso <= 0 {
					continue
				}
				// Los intentos juzgados que la mesa ya no tiene (borrados en OpenLifter) se quitan de la web.
				movs := make([]string, 0, len(x.Intentos))
				nums := make([]int32, 0, len(x.Intentos))
				for _, it2 := range x.Intentos {
					movs = append(movs, it2.Movimiento)
					nums = append(nums, int32(it2.Numero))
				}
				if _, err := tx.Exec(ctx, `DELETE FROM intentos cur WHERE cur.competition_id = $1 AND cur.atleta_id = $2 AND cur.resultado <> "pendiente" AND cur.numero <= 3
				AND NOT EXISTS (SELECT 1 FROM unnest($3::text[], $4::int[]) AS enviados(mov, numero) WHERE enviados.mov = cur.movimiento AND enviados.numero = cur.numero)`, cid, a.ID, movs, nums); err != nil {
					return err
				}
				if err := s.reconciliar(ctx, tx, cid, a, t.get(a.ID, it.Movimiento, it.Numero), it, por, &res); err != nil {
					return err
				}
			}
		}
		if res.Veredictos > 0 {
			if _, err := tx.Exec(ctx, `UPDATE estado SET turno_at = now() WHERE competition_id = $1`, cid); err != nil {
				return err
			}
		}
		// A desk whose group mixes athletes of several published sesiones made the live flip between them on every
		// sync (2026-12-19: 21 flips among three sesiones in one morning, one of them of the day before). While the
		// live shows a sesion, the desk only moves it with a clear signal: nobody of the live sesion is on the desk
		// (the desk moved on), or the candidate keeps a strict majority of the desk for seguidanzaMinima; and it
		// never follows the desk to a sesion of an earlier day (Directo › estado is the way back).
		if f != nil && e.Fase == "en_directo" && e.SesionID != nil && !eqID(e.SesionID, &f.ID) {
			candidato, racha, motivo := decidirSeguimiento(*e.SesionID, p.sesion(*e.SesionID), f, votos, s.rachaSeguimiento(ctx, cid), time.Now())
			s.guardarRachaSeguimiento(ctx, cid, racha)
			if candidato == nil {
				if motivo == refusoDia {
					res.Avisos = append(res.Avisos, AvisoOL{Mensaje: "La mesa muestra un grupo de un día anterior: el directo no retrocede de día."})
				}
				f = nil // the live keeps its sesion
			} else {
				s.a.Log.Info("directo: la mesa mueve el directo tras mayoría sostenida", "cid", cid, "sesion", candidato.ID)
			}
		}
		// Nothing to do when the live already shows that sesion and lift, or the organiser ended the live on it
		// (a desk left open after the last sesion must not reopen it).
		sinJuzgar := b.Estado != nil && b.Estado.Juzgado != nil && !*b.Estado.Juzgado
		if f == nil || (sinJuzgar && e.Fase != "en_directo") || (eqID(e.SesionID, &f.ID) && (e.Fase == "finalizado" || (e.Fase == "en_directo" && e.Movimiento == b.Estado.Movimiento))) {
			return nil
		}
		// The desk moved to another sesion or lift: the live follows it (same events as Directo › estado).
		res.Estado = true
		if err := abrir(ctx, tx, cid, p, f, b.Estado.Movimiento); err != nil {
			return err
		}
		retraso := e.RetrasoMin
		if e.SesionID != nil {
			if prev := p.sesion(*e.SesionID); prev != nil && prev.Dia != f.Dia {
				retraso = 0 // a new day starts on time
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE estado SET fase = 'en_directo', sesion_id = $2, movimiento = $3, pausa = false, retraso_min = $4, turno_at = now(),
			version = version + 1, updated_at = now() WHERE competition_id = $1`, cid, f.ID, b.Estado.Movimiento, retraso); err != nil {
			return err
		}
		d := map[string]any{"fase": "en_directo", "movimiento": b.Estado.Movimiento, "pausa": false, "retrasoMin": retraso, "sesionId": f.ID, "hora": f.Hora}
		sub := "sesión de las " + f.Hora
		if err := evento(ctx, tx, cid, "directo.estado", d, events.Subject(sub)); err != nil {
			return err
		}
		return events.Enqueue(ctx, tx, events.New(ctx, "directo.cambio", map[string]any{"antes": map[string]any{"fase": e.Fase, "pausa": e.Pausa, "retrasoMin": e.RetrasoMin},
			"despues": d, "por": por}, events.Competition(cid.String()), events.ForPermission("directo.operar"), events.Subject(sub)))
	})
	if err != nil {
		return res, err
	}
	if sinCandidato {
		res.Avisos = append(res.Avisos, AvisoOL{Mensaje: "Ningún atleta del grupo en pantalla está en los horarios publicados: el directo no cambia de sesión."})
	}
	if b.Turno != nil && f != nil {
		s.guardarTurno(ctx, cid, f.ID, b.Turno)
	}
	if res.Intentos+res.Veredictos+res.Correcciones > 0 || res.Estado {
		s.bump(ctx, cid)
		if p, err := s.cargarPlan(ctx, cid); err == nil {
			if t, err := cargarIntentos(ctx, s.a.DB, cid); err == nil {
				if e, err := s.estadoLeer(ctx, cid); err == nil {
					s.sincronizarHorarios(ctx, cid, p, e, t)
					s.publicarAuto(ctx, cid, p, t, e)
				}
			}
		}
	}
	return res, nil
}

// reconciliar applies one OpenLifter attempt to live (see the rules above).
func (s *Svc) reconciliar(ctx context.Context, tx pgx.Tx, cid uuid.UUID, a *atleta, cur *intento, it IntentoOL, por string, res *ResultadoSyncOL) error {
	peso := float64(int64(it.Peso*10+0.5)) / 10 // numeric(5,1)
	juzgar := it.Resultado == "valido" || it.Resultado == "nulo"
	veredicto := func(fl uuid.UUID, votos string) error {
		res.Veredictos++
		return evento(ctx, tx, cid, "directo.veredicto", map[string]any{"sesionId": fl, "movimiento": it.Movimiento, "numero": it.Numero, "peso": peso,
			"votos": votos, "resultado": it.Resultado})
	}
	switch {
	case cur == nil:
		if _, err := tx.Exec(ctx, `INSERT INTO intentos (id, competition_id, atleta_id, sesion_id, movimiento, numero, peso, resultado, juzgado_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8, CASE WHEN $8 = 'pendiente' THEN NULL ELSE now() END)
			ON CONFLICT (competition_id, atleta_id, movimiento, numero) DO NOTHING`, newID(), cid, a.ID, a.Sesion, it.Movimiento, it.Numero, peso, it.Resultado); err != nil {
			return err
		}
		res.Intentos++
		if err := evento(ctx, tx, cid, "directo.intento", map[string]any{"sesionId": a.Sesion, "movimiento": it.Movimiento, "numero": it.Numero, "peso": peso}); err != nil {
			return err
		}
		if juzgar {
			return veredicto(a.Sesion, "")
		}
		return nil

	case cur.Resultado == "pendiente":
		if cur.Peso != peso {
			if _, err := tx.Exec(ctx, `UPDATE intentos SET peso = $2, updated_at = now() WHERE id = $1`, cur.ID, peso); err != nil {
				return err
			}
			res.Intentos++
			if err := evento(ctx, tx, cid, "directo.intento", map[string]any{"sesionId": cur.SesionID, "movimiento": it.Movimiento, "numero": it.Numero, "peso": peso}); err != nil {
				return err
			}
		}
		if !juzgar {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE intentos SET resultado = $2, juzgado_at = now(), updated_at = now() WHERE id = $1`, cur.ID, it.Resultado); err != nil {
			return err
		}
		return veredicto(cur.SesionID, cur.Votos)

	case !juzgar: // judged in live (judges' lights), still pending in OpenLifter: live keeps it
		return nil

	case cur.Resultado == it.Resultado && cur.Peso == peso:
		return nil
	}

	// Judged in both with a different result or weight: OpenLifter's desk corrects it.
	votos := cur.Votos
	if votos != "" && (strings.Count(votos, "B") >= 2) != (it.Resultado == "valido") {
		votos = "" // the lights no longer match the decision
	}
	motivo := "Cambiado en la mesa de OpenLifter"
	if _, err := tx.Exec(ctx, `UPDATE intentos SET votos = $2, resultado = $3, peso = $4, corregido_por = $5, motivo = $6, updated_at = now() WHERE id = $1`,
		cur.ID, votos, it.Resultado, peso, por, motivo); err != nil {
		return err
	}
	res.Correcciones++
	if err := evento(ctx, tx, cid, "directo.correccion", map[string]any{"sesionId": cur.SesionID, "movimiento": it.Movimiento, "numero": it.Numero}); err != nil {
		return err
	}
	return events.Enqueue(ctx, tx, events.New(ctx, "directo.correccion_registrada", map[string]any{"intentoId": cur.ID, "movimiento": movNombre[it.Movimiento], "numero": it.Numero,
		"antes": map[string]any{"resultado": cur.Resultado, "votos": cur.Votos, "peso": cur.Peso}, "despues": map[string]any{"resultado": it.Resultado, "votos": votos, "peso": peso},
		"motivo": motivo, "por": por}, events.Competition(cid.String()), events.ForPermission("directo.operar"), events.Subject("intento:"+cur.ID.String())))
}
