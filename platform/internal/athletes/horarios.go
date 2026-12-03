package athletes

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/auth"
	"github.com/jaivial/grweb/platform/pkg/db"
)

// Asignacion is the published date of an athlete and its lot (written by schedule).
type Asignacion struct {
	AtletaID     uuid.UUID `json:"atletaId"`
	Dia          string    `json:"dia" format:"date"`
	Lote         int       `json:"lote" minimum:"1"`
	Inicio       time.Time `json:"inicio"`
	PesajeInicio time.Time `json:"pesajeInicio"`
	PesajeFin    time.Time `json:"pesajeFin"`
	Sesion       string    `json:"sesion,omitempty" doc:"BIZ-202: sexo y categorías de peso de la sesión"`
	Nivel        string    `json:"nivel,omitempty" doc:"BIZ-202: AEP-1/2/3"`
	Antes        string    `json:"antes,omitempty" doc:"BIZ-202: horario publicado anterior"`
	Grupo        string    `json:"grupo,omitempty" doc:"«Sesión 2 · Grupo 3»"`
}

// huellaSinHorario is the fingerprint of an athlete without a session: they can be told that their schedule is
// pending, and not told it twice.
const huellaSinHorario = "sin"

// huellaHorario is the schedule of an athlete as one string: day, start and weigh-in times, AEP level and group. It is
// stored when the notice is queued, so a publication only tells an athlete whose schedule changed. Two things are left
// out on purpose: the lot (it is renumbered when another athlete joins the queue) and the session's classes (they are
// derived from the athletes of the session, so a newcomer would rename the session for everybody).
func huellaHorario(a Asignacion) string {
	if a.Dia == "" {
		return huellaSinHorario
	}
	return strings.Join([]string{a.Dia, a.Inicio.UTC().Format(time.RFC3339), a.PesajeInicio.UTC().Format(time.RFC3339),
		a.PesajeFin.UTC().Format(time.RFC3339), a.Nivel, a.Grupo}, "|")
}

// AsignacionHorario is what schedule answers when an athlete approved after the horarios were planned is placed in
// their session (empty when no group of the draft has their AEP level, sex and weight class).
type AsignacionHorario struct {
	Asignado bool   `json:"asignado"`
	Sesion   string `json:"sesion,omitempty"`
	Nivel    string `json:"nivel,omitempty"`
	Grupo    string `json:"grupo,omitempty"`
}

// asignaHorario asks schedule to place an athlete approved after the horarios were planned in the group of their AEP
// level, sex and weight class. Schedule keeps the date in the profile and queues the notice («Tu horario», email and
// WhatsApp) when the horarios are published. Best effort: the approval stands even if the assignment cannot be done.
func (s *Svc) asignaHorario(ctx context.Context, cid, atleta uuid.UUID) {
	var res AsignacionHorario // huma answers the body flat (no «body» wrapper)
	path := "/internal/competiciones/" + cid.String() + "/horarios/asignar/" + atleta.String()
	if err := s.sched.Do(ctx, http.MethodPost, path, map[string]bool{"publicar": true}, &res); err != nil {
		s.a.Log.Warn("alta aprobada sin asignar el horario", "atleta", atleta.String(), "err", err)
		return
	}
	s.a.Log.Info("athletes_horario_asignado", "competition_id", cid, "atleta_id", atleta, "asignado", res.Asignado,
		"grupo", res.Grupo, "sesion", res.Sesion, "nivel", res.Nivel)
}

// registerHorarios: schedule publishes a version → every confirmed athlete gets its date, lot and times (athletes not
// in the version are cleared), with a history entry, and the affected ones (and their followers, if asked) an email.
// Notices are idempotent per version, so a retried publication does not email twice.
func (s *Svc) registerHorarios() {
	type in struct {
		CID  uuid.UUID `path:"cid"`
		Body struct {
			Version          int          `json:"version" minimum:"1"`
			Asignaciones     []Asignacion `json:"asignaciones" maxItems:"2000"`
			Afectados        []uuid.UUID  `json:"afectados" maxItems:"2000"`
			AvisarAtletas    bool         `json:"avisarAtletas"`
			AvisarSeguidores bool         `json:"avisarSeguidores"`
		}
	}
	type out struct {
		Body struct {
			Actualizados     int `json:"actualizados"`
			AvisosAtletas    int `json:"avisosAtletas"`
			AvisosSeguidores int `json:"avisosSeguidores"`
		}
	}
	huma.Register(s.a.API, huma.Operation{OperationID: "internal-horarios", Method: http.MethodPut, Path: "/internal/competiciones/{cid}/horarios", Summary: "Aplicar los horarios publicados (solo schedule)", Tags: []string{"Interno"}, Hidden: true, MaxBodyBytes: 2 << 20},
		func(ctx context.Context, in *in) (*out, error) {
			if _, err := auth.RequireService(ctx); err != nil {
				return nil, err
			}
			o := &out{}
			b := in.Body
			loc := madrid
			if c, err := s.comps.ByID(ctx, in.CID); err == nil && c.ZonaHoraria != "" {
				if l, err := time.LoadLocation(c.ZonaHoraria); err == nil {
					loc = l
				}
			}
			hm := func(t time.Time) string { return t.In(loc).Format("15:04") }
			dia := func(t time.Time) string {
				return strings.ToLower(diasSemana[t.In(loc).Weekday()]) + " " + t.In(loc).Format("2/1")
			}
			afectado := map[uuid.UUID]bool{}
			for _, id := range b.Afectados {
				afectado[id] = true
			}
			nueva := map[uuid.UUID]Asignacion{}
			ids := make([]uuid.UUID, 0, len(b.Asignaciones))
			for _, a := range b.Asignaciones {
				nueva[a.AtletaID] = a
				ids = append(ids, a.AtletaID)
			}
			err := s.change(ctx, in.CID, "", nil, func(tx pgx.Tx) error {
				// Clear whoever no longer has a date.
				rows, err := tx.Query(ctx, `UPDATE atletas SET jornada = NULL, lote = NULL, hora_inicio = NULL, pesaje_inicio = NULL, pesaje_fin = NULL, sesion = '', sesion_nivel = '', sesion_grupo = '', updated_at = now(), version = version + 1
					WHERE competition_id = $1 AND jornada IS NOT NULL AND NOT (id = ANY($2)) RETURNING id`, in.CID, ids)
				if err != nil {
					return err
				}
				quitados, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
				if err != nil {
					return err
				}
				for _, id := range quitados {
					o.Body.Actualizados++
					if err := hist(ctx, tx, id, "Horario retirado", fmt.Sprintf("Ya no tiene fecha de competición (v%d)", b.Version)); err != nil {
						return err
					}
				}
				for _, a := range b.Asignaciones {
					// BIZ-202: the profile also keeps the session (sex / weight classes) and its AEP level.
					tag, err := tx.Exec(ctx, `UPDATE atletas SET jornada = $3::date, lote = $4, hora_inicio = $5, pesaje_inicio = $6, pesaje_fin = $7, sesion = $8, sesion_nivel = $9,
						sesion_grupo = $10, updated_at = now(), version = version + 1
						WHERE competition_id = $1 AND id = $2 AND (jornada, lote, hora_inicio, pesaje_inicio, pesaje_fin, sesion, sesion_nivel, sesion_grupo) IS DISTINCT FROM ($3::date, $4, $5, $6, $7, $8, $9, $10)`,
						in.CID, a.AtletaID, a.Dia, a.Lote, a.Inicio, a.PesajeInicio, a.PesajeFin, a.Sesion, a.Nivel, a.Grupo)
					if err != nil {
						return err
					}
					if tag.RowsAffected() == 0 {
						if afectado[a.AtletaID] { // BIZ-202: same time, but the session's classes or AEP level changed
							if err := hist(ctx, tx, a.AtletaID, "Horario actualizado", fmt.Sprintf("v%d · %s %s%s", b.Version, dia(a.Inicio), hm(a.Inicio), sesionNivel(a))); err != nil {
								return err
							}
						}
						continue
					}
					o.Body.Actualizados++
					if err := hist(ctx, tx, a.AtletaID, "Horario publicado", fmt.Sprintf("v%d · %s %s · lote %d · pesaje %s–%s%s",
						b.Version, dia(a.Inicio), hm(a.Inicio), a.Lote, hm(a.PesajeInicio), hm(a.PesajeFin), sesionNivel(a))); err != nil {
						return err
					}
				}
				if len(afectado) == 0 || (!b.AvisarAtletas && !b.AvisarSeguidores) {
					return nil
				}
				list, err := listRows(ctx, tx, `a.competition_id = $1 AND a.id = ANY($2)`, in.CID, b.Afectados)
				if err != nil {
					return err
				}
				for _, r := range list {
					a, tiene := nueva[r.ID]
					// The schedule of this version, as one string: the athlete is told only when it is not the one that was
					// already sent to them (a publication that leaves it as it was does not repeat the notice).
					huella := huellaSinHorario
					if tiene {
						huella = huellaHorario(a)
					}
					if huella == r.HorarioAvisado {
						continue
					}
					vars := map[string]string{"nombre": r.Nombre, "atleta": r.nombreCompleto(), "horarios": s.webURL + "/horarios", "version": fmt.Sprint(b.Version)}
					plantilla, plantillaSeg := "horario-cambio", "horario-seguidor"
					if r.HorarioAvisado == "" || r.HorarioAvisado == huellaSinHorario {
						plantilla = "horario-publicado" // «Tu horario»: it is the first time this athlete is told a schedule
					}
					if tiene {
						vars["lote"], vars["dia"], vars["hora"] = fmt.Sprint(a.Lote), dia(a.Inicio), hm(a.Inicio)
						vars["pesaje"] = hm(a.PesajeInicio) + "–" + hm(a.PesajeFin)
						// BIZ-202: previous schedule, sex / weight classes and AEP level of the session.
						vars["sesion"], vars["nivel"], vars["antes"], vars["grupo"] = a.Sesion, a.Nivel, a.Antes, a.Grupo
						if vars["antes"] == "" {
							vars["antes"] = "sin horario"
						}
					} else {
						plantilla, plantillaSeg = "horario-sin-fecha", ""
					}
					conEmail := r.Email != nil && *r.Email != ""
					if b.AvisarAtletas && (conEmail || r.Telefono != "") && r.Estado == "confirmado" { // BIZ-202: WhatsApp also without email
						vars["enlace"] = s.webURL + "/area-atleta"
						if ok, err := s.avisoNuevo(ctx, tx, in.CID, b.Version, r.ID); err != nil {
							return err
						} else if ok {
							if conEmail {
								if err := email(ctx, tx, in.CID, *r.Email, plantilla, vars); err != nil {
									return err
								}
							}
							if r.Telefono != "" { // the same notice by WhatsApp (interactive buttons) when there is a phone
								if err := whatsapp(ctx, tx, in.CID, r.Telefono, false, plantilla, vars, ""); err != nil {
									return err
								}
							}
							// The schedule is now the one this athlete knows: a later publication only tells them again when it
							// changes (an automatic publication of a new athlete does not repeat everybody else's notice).
							if _, err := tx.Exec(ctx, `UPDATE atletas SET horario_avisado = $2, horario_avisado_at = now() WHERE id = $1`, r.ID, huella); err != nil {
								return err
							}
							s.a.Log.Info("[BIZ-202] athletes_aviso_horario_encolado", "competition_id", in.CID, "atleta_id", r.ID, "version", b.Version,
								"plantilla", plantilla, "email", conEmail, "whatsapp", r.Telefono != "", "antes", vars["antes"], "ahora", vars["dia"]+" "+vars["hora"], "sesion", vars["sesion"], "nivel", vars["nivel"])
							o.Body.AvisosAtletas++
						}
					}
					if !b.AvisarSeguidores || plantillaSeg == "" || r.Estado != "confirmado" {
						continue
					}
					segs, err := tx.Query(ctx, `SELECT id, email::text FROM seguimientos WHERE atleta_id = $1 AND confirmado_at IS NOT NULL AND baja_at IS NULL`, r.ID)
					if err != nil {
						return err
					}
					type seg struct {
						id    uuid.UUID
						email string
					}
					var ss []seg
					for segs.Next() {
						var x seg
						if err := segs.Scan(&x.id, &x.email); err != nil {
							segs.Close()
							return err
						}
						ss = append(ss, x)
					}
					if err := segs.Err(); err != nil {
						return err
					}
					for _, x := range ss {
						if ok, err := s.avisoNuevo(ctx, tx, in.CID, b.Version, x.id); err != nil {
							return err
						} else if !ok {
							continue
						}
						v := map[string]string{"atleta": r.nombreCompleto(), "lote": vars["lote"], "dia": vars["dia"], "hora": vars["hora"], "horarios": vars["horarios"],
							"baja": s.webURL + "/atletas/" + r.Slug + "?baja=" + s.bajaToken(x.id)}
						if r.Slug != "" {
							v["enlace"] = s.webURL + "/atletas/" + r.Slug
						}
						if err := email(ctx, tx, in.CID, x.email, plantillaSeg, v); err != nil {
							return err
						}
						o.Body.AvisosSeguidores++
					}
				}
				return nil
			})
			return o, err
		})
}

// sesionNivel: « · Femenino −57 kg · AEP-2» for the athlete's history (BIZ-202).
func sesionNivel(a Asignacion) string {
	t := ""
	for _, x := range []string{a.Sesion, a.Nivel} {
		if x != "" {
			t += " · " + x
		}
	}
	return t
}

var diasSemana = [...]string{"Domingo", "Lunes", "Martes", "Miércoles", "Jueves", "Viernes", "Sábado"}

// avisoNuevo records that a recipient (athlete or follower) got the notice of a version; false if it already did.
func (s *Svc) avisoNuevo(ctx context.Context, tx pgx.Tx, cid uuid.UUID, version int, dest uuid.UUID) (bool, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO avisos_horario (competition_id, version, destinatario) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, cid, version, dest)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// bajaToken is the unsubscribe link of a follow (b.<id>.<hmac>): stable, so every notice can carry it without
// keeping the confirmation token.
func (s *Svc) bajaToken(id uuid.UUID) string {
	m := hmac.New(sha256.New, s.qrKey)
	m.Write([]byte("baja:" + id.String()))
	return "b." + id.String() + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:16])
}

func (s *Svc) validBaja(tok string) (uuid.UUID, bool) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 || parts[0] != "b" {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return uuid.Nil, false
	}
	return id, hmac.Equal([]byte(s.bajaToken(id)), []byte(tok))
}

// avisosSalida emails the confirmed followers of every athlete whose date starts in about 30 minutes (published
// time plus the live delay of the date set at the competition desk). Runs every minute; each published start
// time is notified once.
func (s *Svc) avisosSalida(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := s.avisarSalidas(ctx); err != nil && ctx.Err() == nil {
			s.a.Log.Warn("avisos de salida", "err", err)
		}
	}
}

func (s *Svc) avisarSalidas(ctx context.Context) error {
	rows, err := s.a.DB.Query(ctx, `SELECT a.id, a.competition_id, a.nombre || ' ' || a.apellidos, a.hora_inicio, COALESCE(r.retraso_min, 0), COALESCE(p.slug, '') FROM atletas a
		LEFT JOIN perfiles p ON p.atleta_id = a.id
		LEFT JOIN retrasos r ON r.competition_id = a.competition_id AND r.dia = a.jornada
		WHERE a.estado = 'confirmado' AND a.hora_inicio + make_interval(mins => COALESCE(r.retraso_min, 0)) BETWEEN now() + interval '20 minutes' AND now() + interval '31 minutes'
		AND NOT EXISTS (SELECT 1 FROM avisos_salida x WHERE x.atleta_id = a.id AND x.hora_inicio = a.hora_inicio)
		AND EXISTS (SELECT 1 FROM seguimientos f WHERE f.atleta_id = a.id AND f.confirmado_at IS NOT NULL AND f.baja_at IS NULL) LIMIT 200`)
	if err != nil {
		return err
	}
	type sal struct {
		id, cid      uuid.UUID
		nombre, slug string
		hora         time.Time
		retraso      int
	}
	var list []sal
	for rows.Next() {
		var x sal
		if err := rows.Scan(&x.id, &x.cid, &x.nombre, &x.hora, &x.retraso, &x.slug); err != nil {
			rows.Close()
			return err
		}
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `INSERT INTO avisos_salida (atleta_id, hora_inicio) VALUES ($1,$2) ON CONFLICT DO NOTHING`, x.id, x.hora)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			segs, err := tx.Query(ctx, `SELECT id, email::text FROM seguimientos WHERE atleta_id = $1 AND confirmado_at IS NOT NULL AND baja_at IS NULL`, x.id)
			if err != nil {
				return err
			}
			type seg struct {
				id   uuid.UUID
				mail string
			}
			var ss []seg
			for segs.Next() {
				var g seg
				if err := segs.Scan(&g.id, &g.mail); err != nil {
					segs.Close()
					return err
				}
				ss = append(ss, g)
			}
			segs.Close()
			hora := x.hora.Add(time.Duration(x.retraso) * time.Minute).In(madrid).Format("15:04")
			for _, g := range ss {
				v := map[string]string{"atleta": x.nombre, "hora": hora, "horarios": s.webURL + "/horarios", "baja": s.webURL + "/atletas/" + x.slug + "?baja=" + s.bajaToken(g.id)}
				if x.slug != "" {
					v["enlace"] = s.webURL + "/atletas/" + x.slug
				}
				if err := email(ctx, tx, x.cid, g.mail, "atleta-sale-30min", v); err != nil {
					return err
				}
			}
			_, err = tx.Exec(ctx, `UPDATE avisos_salida SET enviados = $3 WHERE atleta_id = $1 AND hora_inicio = $2`, x.id, x.hora, len(ss))
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// registerRGPD: crm forwards the right to erasure of a contact. Follows of that address are deleted (their notices
// stop at once). A registered athlete keeps the record (managed in «Atletas», with its own erasure and the legal
// retention of registrations and payments): crm is told so it can say it.
func (s *Svc) registerRGPD() {
	type in struct {
		CID  uuid.UUID `path:"cid"`
		Body struct {
			Email    string `json:"email,omitempty" maxLength:"254"`
			Telefono string `json:"telefono,omitempty" maxLength:"30"`
		}
	}
	type out struct {
		Body struct {
			Seguimientos int  `json:"seguimientos"`
			Atleta       bool `json:"atleta" doc:"Es atleta inscrito: su ficha se gestiona en «Atletas»"`
		}
	}
	huma.Register(s.a.API, huma.Operation{OperationID: "internal-rgpd-supresion", Method: http.MethodPost, Path: "/internal/competiciones/{cid}/rgpd/supresion", Summary: "Derecho de supresión (solo crm)", Tags: []string{"Interno"}, Hidden: true},
		func(ctx context.Context, in *in) (*out, error) {
			if _, err := auth.RequireService(ctx); err != nil {
				return nil, err
			}
			o := &out{}
			e := strings.ToLower(strings.TrimSpace(in.Body.Email))
			if e == "" {
				return o, nil
			}
			err := s.change(ctx, in.CID, "", nil, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, `DELETE FROM seguimientos WHERE competition_id = $1 AND email = $2`, in.CID, e)
				if err != nil {
					return err
				}
				o.Body.Seguimientos = int(tag.RowsAffected())
				return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM atletas WHERE competition_id = $1 AND email = $2)`, in.CID, e).Scan(&o.Body.Atleta)
			})
			return o, err
		})
}
