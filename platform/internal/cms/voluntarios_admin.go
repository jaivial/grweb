package cms

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-pdf/fpdf"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/charmap"

	"github.com/jaivial/grweb/platform/pkg/auth"
	"github.com/jaivial/grweb/platform/pkg/db"
	"github.com/jaivial/grweb/platform/pkg/events"
	"github.com/jaivial/grweb/platform/pkg/problem"
)

// ordenRoles is the order of the roles in the backoffice; objetivoPorDefecto, the people each role needs until the organiser
// sets its own numbers (Figma 68: 6 judges, 10 loaders, 2 at the scoring table, 2 for photo and video, 4 for accreditation).
var ordenRoles = []string{"jueces", "cargadores", "mesa", "foto", "acreditaciones", "montaje"}
var objetivoPorDefecto = map[string]int{"jueces": 6, "cargadores": 10, "mesa": 2, "foto": 2, "acreditaciones": 4, "montaje": 8}

// Puesto is a volunteer role with its target number of people and whether the public form offers it.
type Puesto struct {
	Rol      string `json:"rol"`
	Nombre   string `json:"nombre"`
	Objetivo int    `json:"objetivo" minimum:"0" maximum:"200"`
	Activo   bool   `json:"activo"`
}

// Beneficio is a «Qué te llevas» card of /voluntarios, editable from the backoffice.
type Beneficio struct {
	ID    uuid.UUID `json:"id"`
	Texto string    `json:"texto"`
}

func (s *Svc) puestos(ctx context.Context, cid uuid.UUID) ([]Puesto, error) {
	type filaPuesto struct {
		objetivo int
		activo   bool
	}
	obj := map[string]filaPuesto{}
	rows, err := s.a.DB.Query(ctx, `SELECT rol, objetivo, activo FROM voluntario_puestos WHERE competition_id = $1`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r string
		var f filaPuesto
		if err := rows.Scan(&r, &f.objetivo, &f.activo); err != nil {
			return nil, err
		}
		obj[r] = f
	}
	out := make([]Puesto, 0, len(ordenRoles))
	for _, r := range ordenRoles {
		f, ok := obj[r]
		activo, n := true, f.objetivo
		if ok {
			activo = f.activo
		} else {
			n = objetivoPorDefecto[r]
		}
		out = append(out, Puesto{Rol: r, Nombre: rolesVoluntario[r], Objetivo: n, Activo: activo})
	}
	return out, rows.Err()
}

// beneficiosLee las tarjetas «Qué te llevas» de la competición, en su orden.
func (s *Svc) beneficios(ctx context.Context, cid uuid.UUID, tx pgx.Tx) ([]Beneficio, error) {
	rows, err := tx.Query(ctx, `SELECT id, texto FROM voluntario_beneficios WHERE competition_id = $1 ORDER BY orden, created_at`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Beneficio{}
	for rows.Next() {
		var b Beneficio
		if err := rows.Scan(&b.ID, &b.Texto); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// beneficiosDefecto son las tarjetas de fábrica: se siembran en el primer GET del backoffice y las
// devuelve la pública mientras no haya filas, para que /voluntarios nunca salga sin «Qué te llevas».
var beneficiosDefecto = []string{"Camiseta oficial de voluntario", "Comida durante la jornada", "Certificado de voluntariado", "Ver la competición desde dentro"}

// eventosOpciones avisa al equipo (permiso web.editar) y al público (stream de /voluntarios) de un
// cambio en las opciones del formulario: sin datos personales, solo qué cambió.
func eventosOpciones(ctx context.Context, tx pgx.Tx, cid uuid.UUID, data map[string]any) error {
	if err := events.Enqueue(ctx, tx, events.New(ctx, "cms.voluntario_opciones", data, events.Competition(cid.String()), events.ForPermission("web.editar"))); err != nil {
		return err
	}
	return events.Enqueue(ctx, tx, events.New(ctx, "cms.voluntario_opciones", data, events.Competition(cid.String()), events.Audience(events.Public)))
}

// registerVoluntariosAdmin: Backoffice › Voluntarios (Figma page 68). Accept a request with a role, shift and person in
// charge (welcome email), turn it down with a reason (optional email), mark it «en revisión», and the target per role.
// The list, notes, the guardian's authorisation and deletion go through the generic «voluntarios» collection.
func (s *Svc) registerVoluntariosAdmin() {
	api := s.a.API
	tags := []string{"Web y contenidos"}
	base := "/api/admin/competiciones/{cid}/voluntarios"
	type vol struct {
		nombre, email, estado, autorizacion string
		menor                               bool
	}
	leer := func(ctx context.Context, tx pgx.Tx, cid, id uuid.UUID) (vol, error) {
		var v vol
		err := tx.QueryRow(ctx, `SELECT nombre, email::text, estado, autorizacion_url, es_menor FROM voluntarios WHERE competition_id = $1 AND id = $2 FOR UPDATE`, cid, id).
			Scan(&v.nombre, &v.email, &v.estado, &v.autorizacion, &v.menor)
		if err == pgx.ErrNoRows {
			return v, problem.NotFound("Esa solicitud no existe.")
		}
		return v, err
	}
	nombreCorto := func(n string) string {
		if f := strings.Fields(n); len(f) > 0 {
			return f[0]
		}
		return n
	}

	type aceptarIn struct {
		CID  uuid.UUID `path:"cid"`
		ID   uuid.UUID `path:"id"`
		Body struct {
			Puesto      string `json:"puesto" enum:"jueces,cargadores,mesa,foto,acreditaciones,montaje"`
			Turno       string `json:"turno" minLength:"2" maxLength:"80"`
			Responsable string `json:"responsable,omitempty" maxLength:"80"`
			Notas       string `json:"notas,omitempty" maxLength:"1000"`
			Avisar      bool   `json:"avisar" doc:"Email de bienvenida con el puesto, el turno y quién le coordina"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "voluntarios-aceptar", Method: http.MethodPost, Path: base + "/{id}/aceptar", Summary: "Aceptar a un voluntario y asignarle puesto y turno", Tags: tags, Security: bearer},
		func(ctx context.Context, in *aceptarIn) (*struct{}, error) {
			pr, err := auth.Require(ctx, in.CID.String(), "web.editar")
			if err != nil {
				return nil, err
			}
			b := in.Body
			trimAll(&b.Turno, &b.Responsable, &b.Notas)
			var v vol
			err = s.change(ctx, in.CID, "cms.voluntario_aceptado", map[string]any{"id": in.ID, "puesto": rolesVoluntario[b.Puesto], "turno": b.Turno, "avisar": b.Avisar}, func(tx pgx.Tx) error {
				if v, err = leer(ctx, tx, in.CID, in.ID); err != nil {
					return err
				}
				// a minor joins the team only with the signed authorisation of their guardian
				if v.menor && v.autorizacion == "" {
					return problem.Unprocessable("AUTORIZACION_OBLIGATORIA", "Es menor de edad: sube primero la autorización firmada de su tutor.")
				}
				if _, err := tx.Exec(ctx, `UPDATE voluntarios SET estado = 'confirmado', puesto = $3, turno = $4, responsable = $5, notas = CASE WHEN $6 <> '' THEN $6 ELSE notas END,
					motivo_rechazo = '', revisado_at = now(), revisado_por = $7, updated_at = now() WHERE competition_id = $1 AND id = $2`,
					in.CID, in.ID, b.Puesto, b.Turno, b.Responsable, b.Notas, pr.Name); err != nil {
					return err
				}
				if !b.Avisar {
					return nil
				}
				resp := b.Responsable
				if resp == "" {
					resp = "la organización"
				}
				return events.Enqueue(ctx, tx, events.New(ctx, "cms.email_solicitado", map[string]any{"para": v.email, "plantilla": "voluntario-aceptado",
					"vars": map[string]string{"nombre": nombreCorto(v.nombre), "puesto": rolesVoluntario[b.Puesto], "turno": b.Turno, "responsable": resp}},
					events.Competition(in.CID.String()), events.Audience(events.Internal)))
			})
			return nil, err
		})

	type rechazarIn struct {
		CID  uuid.UUID `path:"cid"`
		ID   uuid.UUID `path:"id"`
		Body struct {
			Motivo string `json:"motivo" minLength:"3" maxLength:"400"`
			Avisar bool   `json:"avisar"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "voluntarios-rechazar", Method: http.MethodPost, Path: base + "/{id}/rechazar", Summary: "Rechazar una solicitud de voluntariado con un motivo", Tags: tags, Security: bearer},
		func(ctx context.Context, in *rechazarIn) (*struct{}, error) {
			pr, err := auth.Require(ctx, in.CID.String(), "web.editar")
			if err != nil {
				return nil, err
			}
			motivo := strings.TrimSpace(in.Body.Motivo)
			if len([]rune(motivo)) < 3 {
				return nil, problem.Unprocessable("MOTIVO_OBLIGATORIO", "Escribe el motivo.")
			}
			var v vol
			err = s.change(ctx, in.CID, "cms.voluntario_rechazado", map[string]any{"id": in.ID, "avisar": in.Body.Avisar}, func(tx pgx.Tx) error {
				if v, err = leer(ctx, tx, in.CID, in.ID); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE voluntarios SET estado = 'descartado', motivo_rechazo = $3, revisado_at = now(), revisado_por = $4, updated_at = now()
					WHERE competition_id = $1 AND id = $2`, in.CID, in.ID, motivo, pr.Name); err != nil {
					return err
				}
				if !in.Body.Avisar {
					return nil
				}
				return events.Enqueue(ctx, tx, events.New(ctx, "cms.email_solicitado", map[string]any{"para": v.email, "plantilla": "voluntario-rechazado",
					"vars": map[string]string{"nombre": nombreCorto(v.nombre), "motivo": motivo}}, events.Competition(in.CID.String()), events.Audience(events.Internal)))
			})
			return nil, err
		})

	type estadoIn struct {
		CID  uuid.UUID `path:"cid"`
		ID   uuid.UUID `path:"id"`
		Body struct {
			Estado string `json:"estado" enum:"pendiente,revision" doc:"Volver a la cola o marcar «en revisión» (también para sacar a alguien del equipo)"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "voluntarios-estado", Method: http.MethodPost, Path: base + "/{id}/estado", Summary: "Marcar una solicitud como nueva o en revisión", Tags: tags, Security: bearer},
		func(ctx context.Context, in *estadoIn) (*struct{}, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "web.editar"); err != nil {
				return nil, err
			}
			d := map[string]any{"id": in.ID, "estado": in.Body.Estado}
			return nil, s.change(ctx, in.CID, "cms.voluntario_estado", d, func(tx pgx.Tx) error {
				var antes string
				err := tx.QueryRow(ctx, `UPDATE voluntarios v SET estado = $3, updated_at = now() FROM (SELECT id, estado FROM voluntarios WHERE competition_id = $1 AND id = $2 FOR UPDATE) a
					WHERE v.id = a.id RETURNING a.estado`, in.CID, in.ID, in.Body.Estado).Scan(&antes)
				if errors.Is(err, pgx.ErrNoRows) {
					return problem.NotFound("Esa solicitud no existe.")
				}
				d["quitado"] = antes == "confirmado" // the event is enqueued after this function: «sacó a … del equipo» in the audit
				return err
			})
		})

	type puestosOut struct{ Body []Puesto }
	huma.Register(api, huma.Operation{OperationID: "voluntarios-puestos", Method: http.MethodGet, Path: base + "/puestos", Summary: "Puestos de voluntariado y personas que necesita cada uno", Tags: tags, Security: bearer},
		func(ctx context.Context, in *cidPath) (*puestosOut, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "web.editar"); err != nil {
				return nil, err
			}
			p, err := s.puestos(ctx, in.CID)
			return &puestosOut{Body: p}, err
		})
	type objetivoIn struct {
		CID  uuid.UUID `path:"cid"`
		Rol  string    `path:"rol" enum:"jueces,cargadores,mesa,foto,acreditaciones,montaje"`
		Body struct {
			Objetivo int `json:"objetivo" minimum:"0" maximum:"200"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "voluntarios-objetivo", Method: http.MethodPut, Path: base + "/puestos/{rol}", Summary: "Cambiar cuántas personas necesita un puesto", Tags: tags, Security: bearer},
		func(ctx context.Context, in *objetivoIn) (*puestosOut, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "web.editar"); err != nil {
				return nil, err
			}
			err := s.change(ctx, in.CID, "cms.voluntario_puesto", map[string]any{"rol": rolesVoluntario[in.Rol], "objetivo": in.Body.Objetivo}, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `INSERT INTO voluntario_puestos (competition_id, rol, objetivo) VALUES ($1,$2,$3) ON CONFLICT (competition_id, rol) DO UPDATE SET objetivo = $3`, in.CID, in.Rol, in.Body.Objetivo)
				return err
			})
			if err != nil {
				return nil, err
			}
			p, err := s.puestos(ctx, in.CID)
			return &puestosOut{Body: p}, err
		})

	// «Enviar briefing» (whole team) and «Escribir al rol» (Figma 68): one email per confirmed volunteer, by messaging.
	type escribirIn struct {
		CID  uuid.UUID `path:"cid"`
		Body struct {
			Rol     string `json:"rol,omitempty" enum:",jueces,cargadores,mesa,foto,acreditaciones,montaje" doc:"Vacío = todo el equipo"`
			Asunto  string `json:"asunto" minLength:"3" maxLength:"120"`
			Mensaje string `json:"mensaje" minLength:"3" maxLength:"4000"`
		}
	}
	type escribirOut struct {
		Body struct {
			Enviados int `json:"enviados"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "voluntarios-escribir", Method: http.MethodPost, Path: base + "/escribir", Summary: "Escribir por email al equipo de voluntarios o a un rol", Tags: tags, Security: bearer},
		func(ctx context.Context, in *escribirIn) (*escribirOut, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "web.editar"); err != nil {
				return nil, err
			}
			b := in.Body
			trimAll(&b.Asunto, &b.Mensaje)
			if len([]rune(b.Asunto)) < 3 || len([]rune(b.Mensaje)) < 3 {
				return nil, problem.Unprocessable("MENSAJE_OBLIGATORIO", "Escribe el asunto y el mensaje.")
			}
			out := &escribirOut{}
			err := s.change(ctx, in.CID, "cms.voluntario_briefing", map[string]any{"rol": rolesVoluntario[b.Rol], "asunto": b.Asunto}, func(tx pgx.Tx) error {
				rows, err := tx.Query(ctx, `SELECT nombre, email::text, puesto, turno FROM voluntarios WHERE competition_id = $1 AND estado = 'confirmado' AND ($2 = '' OR puesto = $2) ORDER BY nombre`, in.CID, b.Rol)
				if err != nil {
					return err
				}
				type dest struct{ nombre, email, puesto, turno string }
				var ds []dest
				for rows.Next() {
					var d dest
					if err := rows.Scan(&d.nombre, &d.email, &d.puesto, &d.turno); err != nil {
						rows.Close()
						return err
					}
					ds = append(ds, d)
				}
				rows.Close()
				if err := rows.Err(); err != nil {
					return err
				}
				if len(ds) == 0 {
					return problem.Unprocessable("SIN_DESTINATARIOS", "No hay nadie confirmado en ese puesto.")
				}
				for _, d := range ds {
					if err := events.Enqueue(ctx, tx, events.New(ctx, "cms.email_solicitado", map[string]any{"para": d.email, "plantilla": "voluntario-briefing",
						"vars": map[string]string{"nombre": nombreCorto(d.nombre), "asunto": b.Asunto, "mensaje": b.Mensaje, "puesto": rolesVoluntario[d.puesto], "turno": d.turno}},
						events.Competition(in.CID.String()), events.Audience(events.Internal))); err != nil {
						return err
					}
				}
				out.Body.Enviados = len(ds)
				return nil
			})
			return out, err
		})

	// «Qué te llevas» (Figma 33): tarjetas editables desde el backoffice. El primer GET siembra las de
	// fábrica; la siembra es un solo INSERT protegido por candado de asesoría para no duplicarlas si
	// llegan dos peticiones a la vez.
	type beneficiosOut struct{ Body []Beneficio }
	huma.Register(api, huma.Operation{OperationID: "voluntarios-beneficios", Method: http.MethodGet, Path: base + "/beneficios", Summary: "Tarjetas «Qué te llevas» del formulario de voluntarios", Tags: tags, Security: bearer},
		func(ctx context.Context, in *cidPath) (*beneficiosOut, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "web.editar"); err != nil {
				return nil, err
			}
			out := &beneficiosOut{}
			err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1)::bigint)`, "voluntarios-beneficios-"+in.CID.String()); err != nil {
					return err
				}
				var n int
				if err := tx.QueryRow(ctx, `SELECT count(*) FROM voluntario_beneficios WHERE competition_id = $1`, in.CID).Scan(&n); err != nil {
					return err
				}
				if n == 0 {
					for i, texto := range beneficiosDefecto {
						if _, err := tx.Exec(ctx, `INSERT INTO voluntario_beneficios (id, competition_id, texto, orden) VALUES ($1, $2, $3, $4)`, newID(), in.CID, texto, i+1); err != nil {
							return err
						}
					}
				}
				bs, e := s.beneficios(ctx, in.CID, tx)
				if e != nil {
					return e
				}
				out.Body = bs
				return nil
			})
			return out, err
		})

	type beneficioIn struct {
		CID  uuid.UUID `path:"cid"`
		Body struct {
			Texto string `json:"texto" maxLength:"120"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "voluntarios-beneficio-crear", Method: http.MethodPost, Path: base + "/beneficios", Summary: "Añadir una tarjeta «Qué te llevas»", Tags: tags, Security: bearer},
		func(ctx context.Context, in *beneficioIn) (*beneficiosOut, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "web.editar"); err != nil {
				return nil, err
			}
			texto := strings.TrimSpace(in.Body.Texto)
			if len([]rune(texto)) < 2 {
				return nil, problem.Unprocessable("TEXTO_OBLIGATORIO", "Escribe el texto de la tarjeta.")
			}
			out := &beneficiosOut{}
			err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `INSERT INTO voluntario_beneficios (id, competition_id, texto, orden)
					SELECT $1, $2, $3, coalesce(max(orden), 0) + 1 FROM voluntario_beneficios WHERE competition_id = $2`, newID(), in.CID, texto); err != nil {
					return err
				}
				if err := eventosOpciones(ctx, tx, in.CID, map[string]any{"beneficios": "alta"}); err != nil {
					return err
				}
				bs, e := s.beneficios(ctx, in.CID, tx)
				if e != nil {
					return e
				}
				out.Body = bs
				return nil
			})
			return out, err
		})

	type beneficioTextoIn struct {
		CID  uuid.UUID `path:"cid"`
		ID   uuid.UUID `path:"id"`
		Body struct {
			Texto string `json:"texto" maxLength:"120"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "voluntarios-beneficio-guardar", Method: http.MethodPut, Path: base + "/beneficios/{id}", Summary: "Editar el texto de una tarjeta «Qué te llevas»", Tags: tags, Security: bearer},
		func(ctx context.Context, in *beneficioTextoIn) (*beneficiosOut, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "web.editar"); err != nil {
				return nil, err
			}
			texto := strings.TrimSpace(in.Body.Texto)
			if len([]rune(texto)) < 2 {
				return nil, problem.Unprocessable("TEXTO_OBLIGATORIO", "Escribe el texto de la tarjeta.")
			}
			out := &beneficiosOut{}
			err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				etq, err := tx.Exec(ctx, `UPDATE voluntario_beneficios SET texto = $3, updated_at = now() WHERE competition_id = $1 AND id = $2`, in.CID, in.ID, texto)
				if err != nil {
					return err
				}
				if etq.RowsAffected() == 0 {
					return problem.NotFound("Esa tarjeta no existe.")
				}
				if err := eventosOpciones(ctx, tx, in.CID, map[string]any{"beneficios": "editada"}); err != nil {
					return err
				}
				bs, e := s.beneficios(ctx, in.CID, tx)
				if e != nil {
					return e
				}
				out.Body = bs
				return nil
			})
			return out, err
		})

	type beneficioIdIn struct {
		CID uuid.UUID `path:"cid"`
		ID  uuid.UUID `path:"id"`
	}
	huma.Register(api, huma.Operation{OperationID: "voluntarios-beneficio-borrar", Method: http.MethodDelete, Path: base + "/beneficios/{id}", Summary: "Quitar una tarjeta «Qué te llevas»", Tags: tags, Security: bearer},
		func(ctx context.Context, in *beneficioIdIn) (*beneficiosOut, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "web.editar"); err != nil {
				return nil, err
			}
			out := &beneficiosOut{}
			err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				etq, err := tx.Exec(ctx, `DELETE FROM voluntario_beneficios WHERE competition_id = $1 AND id = $2`, in.CID, in.ID)
				if err != nil {
					return err
				}
				if etq.RowsAffected() == 0 {
					return problem.NotFound("Esa tarjeta no existe.")
				}
				if err := eventosOpciones(ctx, tx, in.CID, map[string]any{"beneficios": "baja"}); err != nil {
					return err
				}
				bs, e := s.beneficios(ctx, in.CID, tx)
				if e != nil {
					return e
				}
				out.Body = bs
				return nil
			})
			return out, err
		})

	// El formulario de /voluntarios solo ofrece los puestos activos (Figma 33): el backoffice los apaga y
	// enciende con un toggle; el cambio sale por el stream público para que la página se recargue sola.
	type puestoActivoIn struct {
		CID  uuid.UUID `path:"cid"`
		Rol  string    `path:"rol" enum:"jueces,cargadores,mesa,foto,acreditaciones,montaje"`
		Body struct {
			Activo bool `json:"activo"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "voluntarios-puesto-activo", Method: http.MethodPut, Path: base + "/puestos/{rol}/activo", Summary: "Mostrar u ocultar un puesto en el formulario de /voluntarios", Tags: tags, Security: bearer},
		func(ctx context.Context, in *puestoActivoIn) (*puestosOut, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "web.editar"); err != nil {
				return nil, err
			}
			err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `INSERT INTO voluntario_puestos (competition_id, rol, objetivo, activo) VALUES ($1, $2, $3, $4)
					ON CONFLICT (competition_id, rol) DO UPDATE SET activo = $4`, in.CID, in.Rol, objetivoPorDefecto[in.Rol], in.Body.Activo); err != nil {
					return err
				}
				return eventosOpciones(ctx, tx, in.CID, map[string]any{"rol": in.Rol, "activo": in.Body.Activo, "puesto": rolesVoluntario[in.Rol]})
			})
			if err != nil {
				return nil, err
			}
			p, err := s.puestos(ctx, in.CID)
			return &puestosOut{Body: p}, err
		})

	// La exportación del equipo es un fichero (CSV, Excel o PDF): handler plano con las cabeceras de descarga,
	// como la exportación de respuestas de formularios. Siempre lleva el turno: solo sale quien tiene puesto y
	// turno asignados, agrupado en una sección por puesto (el tipo de voluntariado).
	exportaVoluntarios := func(w http.ResponseWriter, req *http.Request, ext string) {
		cid, err := uuid.Parse(req.PathValue("cid"))
		if err != nil {
			http.NotFound(w, req)
			return
		}
		exp, err := func() (exportVoluntarios, error) {
			if _, err := auth.Require(req.Context(), cid.String(), "web.editar"); err != nil {
				return exportVoluntarios{}, err
			}
			return s.equipoExportar(req.Context(), cid)
		}()
		if err == nil {
			var data []byte
			tipo, nombre := "text/csv; charset=utf-8", "voluntarios-equipo.csv"
			switch ext {
			case "xlsx":
				tipo, nombre = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "voluntarios-equipo.xlsx"
				data, err = xlsxVoluntarios(exp)
			case "pdf":
				tipo, nombre = "application/pdf", "voluntarios-equipo.pdf"
				data, err = pdfVoluntarios(exp)
			default:
				data, err = csvVoluntarios(exp)
			}
			if err == nil {
				w.Header().Set("Content-Type", tipo)
				w.Header().Set("Content-Disposition", `attachment; filename="`+nombre+`"`)
				w.Header().Set("Cache-Control", "no-store")
				_, _ = w.Write(data)
				return
			}
		}
		if pe, ok := err.(*problem.Error); ok {
			problem.Write(w, pe)
		} else {
			problem.Write(w, problem.Internal())
		}
	}
	for _, ext := range []string{"csv", "xlsx", "pdf"} {
		s.a.Mux.HandleFunc("GET /api/admin/competiciones/{cid}/voluntarios/exportar."+ext, func(w http.ResponseWriter, req *http.Request) {
			exportaVoluntarios(w, req, ext)
		})
	}
}

// ---- exportación del equipo (CSV, Excel y PDF): una sección por tipo de voluntariado, siempre con el turno ----

// seccionVoluntarios es un bloque de la exportación: el equipo confirmado de un puesto.
type seccionVoluntarios struct {
	Titulo string
	Filas  [][]string
}

// exportVoluntarios es la exportación del equipo: la cabecera y una sección por puesto. Solo entra quien tiene
// puesto y turno asignados (los que faltan por asignar se quedan fuera: no hay descarga «sin turno»).
type exportVoluntarios struct {
	Cabecera  []string
	Secciones []seccionVoluntarios
}

// equipoExportar lee el equipo confirmado con puesto y turno, agrupado por puesto en el orden del backoffice.
func (s *Svc) equipoExportar(ctx context.Context, cid uuid.UUID) (exportVoluntarios, error) {
	exp := exportVoluntarios{Cabecera: []string{"Turno", "Nombre", "Email", "Teléfono", "Responsable", "Menor"}}
	rows, err := s.a.DB.Query(ctx, `SELECT puesto, turno, nombre, email::text, telefono, responsable, es_menor FROM voluntarios
		WHERE competition_id = $1 AND estado = 'confirmado' AND puesto <> '' AND turno <> '' ORDER BY puesto, turno, nombre`, cid)
	if err != nil {
		return exp, err
	}
	defer rows.Close()
	porPuesto := map[string][][]string{}
	for rows.Next() {
		var puesto, turno, nombre, email, telefono, responsable, menor string
		var esMenor bool
		if err := rows.Scan(&puesto, &turno, &nombre, &email, &telefono, &responsable, &esMenor); err != nil {
			return exp, err
		}
		if esMenor {
			menor = "sí"
		} else {
			menor = "no"
		}
		porPuesto[puesto] = append(porPuesto[puesto], []string{turno, nombre, email, telefono, responsable, menor})
	}
	if err := rows.Err(); err != nil {
		return exp, err
	}
	for _, rol := range ordenRoles {
		filas := porPuesto[rol]
		if len(filas) == 0 {
			continue
		}
		titulo := rolesVoluntario[rol]
		if len(filas) == 1 {
			titulo += " (1 persona)"
		} else {
			titulo += fmt.Sprintf(" (%d personas)", len(filas))
		}
		exp.Secciones = append(exp.Secciones, seccionVoluntarios{Titulo: titulo, Filas: filas})
	}
	return exp, nil
}

// csvVoluntarios escribe la exportación como CSV (con BOM para que Excel lea bien las tildes y «;» para que las
// columnas caigan en su sitio al abrirlo).
func csvVoluntarios(exp exportVoluntarios) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\uFEFF")
	w := csv.NewWriter(&buf)
	w.Comma = ';'
	if err := w.Write(exp.Cabecera); err != nil {
		return nil, err
	}
	for _, sec := range exp.Secciones {
		if err := w.Write([]string{sec.Titulo}); err != nil {
			return nil, err
		}
		for _, fila := range sec.Filas {
			if err := w.Write(celdasVoluntarias(fila)); err != nil {
				return nil, err
			}
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// xlsxVoluntarios escribe la exportación como Excel: una hoja, cabecera fija congelada y cada puesto como una
// sección en negrita.
func xlsxVoluntarios(exp exportVoluntarios) ([]byte, error) {
	x := excelize.NewFile()
	defer x.Close()
	hoja := x.GetSheetName(0)
	escribe := func(n int, vals []any) error {
		celda, _ := excelize.CoordinatesToCellName(1, n)
		return x.SetSheetRow(hoja, celda, &vals)
	}
	cabecera := make([]any, len(exp.Cabecera))
	for i, v := range exp.Cabecera {
		cabecera[i] = v
	}
	if err := escribe(1, cabecera); err != nil {
		return nil, err
	}
	negrita, _ := x.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	seccion, _ := x.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"EDEDED"}}})
	fin, _ := excelize.CoordinatesToCellName(len(exp.Cabecera), 1)
	_ = x.SetCellStyle(hoja, "A1", fin, negrita)
	fila := 2
	for _, sec := range exp.Secciones {
		if err := escribe(fila, []any{sec.Titulo}); err != nil {
			return nil, err
		}
		ini := fmt.Sprintf("A%d", fila)
		fin, _ := excelize.CoordinatesToCellName(len(exp.Cabecera), fila)
		if fin != ini {
			_ = x.MergeCell(hoja, ini, fin)
		}
		_ = x.SetCellStyle(hoja, ini, fin, seccion)
		fila++
		for _, f := range sec.Filas {
			vals := make([]any, len(f))
			for j, v := range f {
				vals[j] = v
			}
			if err := escribe(fila, vals); err != nil {
				return nil, err
			}
			fila++
		}
	}
	_ = x.SetPanes(hoja, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	var buf bytes.Buffer
	if err := x.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// pdfVoluntarios escribe la exportación como PDF: una tabla por puesto, lista para imprimir la hoja del día.
func pdfVoluntarios(exp exportVoluntarios) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetTitle("Voluntarios · equipo por puesto", true)
	pdf.SetMargins(12, 12, 12)
	pdf.SetAutoPageBreak(true, 14)
	// la primera página hay que abrirla antes de dibujar: sin AddPage el contenido se escribe
	// fuera del documento y el PDF sale sin la cabecera «%PDF-» (inválido para los visores)
	pdf.AddPage()
	const (
		altoLinea  = 4.2
		anchoTabla = 186.0 // A4 (210 mm) menos los márgenes (12 y 12)
	)
	anchos := []float64{38, 36, 50, 28, 22, 12}
	limite := func() float64 { _, h := pdf.GetPageSize(); return h - 14 }()

	// altoDe mide la fila con la fuente que la va a pintar: las celdas largas (emails, turnos con «–»)
	// parten en varias líneas. La estimación es conservadora (mide un poco más estrecho de lo que
	// MultiCell escribirá) para que una fila nunca se pise con la siguiente.
	altoDe := func(fila []string, estilo string, tamano float64) float64 {
		pdf.SetFont("Helvetica", estilo, tamano)
		alto := altoLinea
		for i, c := range fila {
			if n := lineasPDF(pdf, c, anchos[i]-4); float64(n)*altoLinea > alto {
				alto = float64(n) * altoLinea
			}
		}
		return alto + 1.4
	}

	cabeceraTabla := func() {
		pdf.SetFont("Helvetica", "B", 8)
		pdf.SetFillColor(237, 237, 237)
		for i, c := range exp.Cabecera {
			pdf.CellFormat(anchos[i], 6, aCp1252(c), "1", 0, "L", true, 0, "")
		}
		pdf.Ln(-1)
	}

	filaPDF := func(fila []string) {
		alto := altoDe(fila, "", 8)
		if pdf.GetY()+alto > limite {
			pdf.AddPage()
		}
		x0, y0 := pdf.GetX(), pdf.GetY()
		x := x0
		pdf.SetFont("Helvetica", "", 8)
		for i, c := range fila {
			pdf.Rect(x, y0, anchos[i], alto, "D")
			pdf.SetXY(x+1, y0+0.7)
			pdf.MultiCell(anchos[i]-2, altoLinea, aCp1252(c), "", "L", false)
			x += anchos[i]
		}
		pdf.SetXY(x0, y0+alto)
	}

	pdf.SetFont("Helvetica", "B", 14)
	pdf.CellFormat(0, 8, aCp1252("Voluntarios · equipo por puesto"), "", 1, "L", false, 0, "")
	total := 0
	for _, sec := range exp.Secciones {
		total += len(sec.Filas)
	}
	pdf.SetFont("Helvetica", "", 9)
	pdf.SetTextColor(110, 110, 110)
	subtitulo := fmt.Sprintf("Generado el %s · %d personas con puesto y turno", time.Now().Format("02/01/2006 15:04"), total)
	if total == 1 {
		subtitulo = fmt.Sprintf("Generado el %s · 1 persona con puesto y turno", time.Now().Format("02/01/2006 15:04"))
	}
	pdf.CellFormat(0, 6, aCp1252(subtitulo), "", 1, "L", false, 0, "")
	pdf.SetTextColor(0, 0, 0)
	pdf.Ln(2)

	if len(exp.Secciones) == 0 {
		pdf.SetFont("Helvetica", "", 9)
		pdf.MultiCell(anchoTabla, 5, aCp1252("Aún no hay nadie confirmado con puesto y turno asignados."), "", "L", false)
	}
	for _, sec := range exp.Secciones {
		// la sección no queda huérfana: título, cabecera y la primera fila caben juntas (o página nueva)
		if pdf.GetY()+13+6+altoDe(sec.Filas[0], "", 8) > limite {
			pdf.AddPage()
		}
		pdf.Ln(3)
		pdf.SetFont("Helvetica", "B", 10)
		pdf.CellFormat(0, 7, aCp1252(sec.Titulo), "", 1, "L", false, 0, "")
		cabeceraTabla()
		for _, f := range sec.Filas {
			filaPDF(f)
		}
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// aCp1252 convierte el texto UTF-8 a los bytes CP1252 de las fuentes core de fpdf (el render de fpdf
// no convierte, y sin esto «Voluntarios · …» sale con los bytes UTF-8 crudos bajo WinAnsiEncoding:
// «Â·» en el PDF). Los caracteres sin equivalente caen al byte de sustitución.
func aCp1252(txt string) string {
	if b, err := charmap.Windows1252.NewEncoder().String(txt); err == nil {
		return b
	}
	return txt
}

// lineasPDF estima las líneas en las que MultiCell partirá txt dentro de w con la fuente actual.
// fpdf renderiza las fuentes core sobre bytes CP1252, pero SplitText paniquea con runas fuera de ese
// rango (p. ej. el «–» de los turnos): aquí se convierte igual que hace el render y se mide con
// GetStringWidth, que trabaja sobre bytes y no se sale del mapa de anchos.
func lineasPDF(pdf *fpdf.Fpdf, txt string, w float64) int {
	s := aCp1252(txt)
	partir := func(palabra string) []string { // una palabra más ancha que la celda, en trozos que caben
		var trozos []string
		for pdf.GetStringWidth(palabra) > w && len(palabra) > 1 {
			corte := len(palabra)
			for corte > 1 && pdf.GetStringWidth(palabra[:corte]) > w {
				corte--
			}
			trozos = append(trozos, palabra[:corte])
			palabra = palabra[corte:]
		}
		if palabra != "" {
			trozos = append(trozos, palabra)
		}
		return trozos
	}
	lineas, actual := 0, ""
	for _, palabra := range strings.SplitAfter(s, " ") {
		if palabra == "" {
			continue
		}
		for _, trozo := range partir(palabra) {
			if actual == "" {
				actual = trozo
			} else if pdf.GetStringWidth(actual+trozo) <= w {
				actual += trozo
			} else {
				lineas++
				actual = trozo
			}
		}
	}
	if actual != "" || lineas == 0 {
		lineas++
	}
	return lineas
}

// celdasVoluntarias evita la inyección de fórmulas en Excel/CSV (los datos llegan del formulario público):
// una celda que empieza por = + - @ o tabulador se prefija con un apóstrofo.
func celdasVoluntarias(fila []string) []string {
	for i, c := range fila {
		if c != "" && strings.ContainsRune("=+-@\t\r", rune(c[0])) {
			fila[i] = "'" + c
		}
	}
	return fila
}

// ---- guardian's authorisation (minors): private file, never in the public media library ----

// tiposAutorizacion are the files accepted for the signed authorisation (photo or PDF).
var tiposAutorizacion = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "application/pdf": ".pdf"}

// autorizacionBase is the private path of a volunteer's authorisation without extension (mediaDir/privado/…, not served
// by GET /api/medios).
func (s *Svc) autorizacionBase(cid, id uuid.UUID) string {
	return filepath.Join(s.mediaDir, "privado", cid.String(), "autorizacion-"+id.String())
}

// borrarAutorizacion removes the authorisation file of a volunteer (any extension).
func (s *Svc) borrarAutorizacion(cid, id uuid.UUID) {
	for _, ext := range tiposAutorizacion {
		_ = os.Remove(s.autorizacionBase(cid, id) + ext)
	}
}

func (s *Svc) registerAutorizacion() {
	api := s.a.API
	tags := []string{"Web y contenidos"}
	path := "/api/admin/competiciones/{cid}/voluntarios/{id}/autorizacion"
	type subirIn struct {
		CID     uuid.UUID `path:"cid"`
		ID      uuid.UUID `path:"id"`
		RawBody multipart.Form
	}
	huma.Register(api, huma.Operation{OperationID: "voluntarios-autorizacion-subir", Method: http.MethodPost, Path: path, Summary: "Subir la autorización firmada del tutor (privada)", Tags: tags, Security: bearer,
		MaxBodyBytes: maxUpload, BodyReadTimeout: time.Minute, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *subirIn) (*struct{}, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "web.editar"); err != nil {
				return nil, err
			}
			files := in.RawBody.File["file"]
			if len(files) != 1 {
				return nil, problem.Unprocessable("ARCHIVO_OBLIGATORIO", "Adjunta un archivo en el campo «file».")
			}
			if files[0].Size > 10<<20 {
				return nil, problem.Unprocessable("ARCHIVO_GRANDE", "El archivo supera los 10 MB.")
			}
			f, err := files[0].Open()
			if err != nil {
				return nil, err
			}
			defer f.Close()
			datos, err := io.ReadAll(io.LimitReader(f, 10<<20+1))
			if err != nil {
				return nil, err
			}
			ext, ok := tiposAutorizacion[http.DetectContentType(datos)]
			if !ok {
				return nil, problem.Unprocessable("TIPO_NO_PERMITIDO", "Sube una foto (JPG, PNG, WebP) o un PDF.")
			}
			url := strings.Replace(strings.Replace(path, "{cid}", in.CID.String(), 1), "{id}", in.ID.String(), 1)
			return nil, s.change(ctx, in.CID, "cms.voluntario_autorizacion", map[string]any{"id": in.ID}, func(tx pgx.Tx) error {
				var menor bool
				if err := tx.QueryRow(ctx, `SELECT es_menor FROM voluntarios WHERE competition_id = $1 AND id = $2 FOR UPDATE`, in.CID, in.ID).Scan(&menor); err != nil {
					if err == pgx.ErrNoRows {
						return problem.NotFound("Esa solicitud no existe.")
					}
					return err
				}
				if err := os.MkdirAll(filepath.Dir(s.autorizacionBase(in.CID, in.ID)), 0o700); err != nil {
					return err
				}
				s.borrarAutorizacion(in.CID, in.ID)
				if err := os.WriteFile(s.autorizacionBase(in.CID, in.ID)+ext, datos, 0o600); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `UPDATE voluntarios SET autorizacion_url = $3, updated_at = now() WHERE competition_id = $1 AND id = $2`, in.CID, in.ID, url)
				return err
			})
		})

	type verOut struct {
		ContentType  string `header:"Content-Type"`
		Disposition  string `header:"Content-Disposition"`
		CacheControl string `header:"Cache-Control"`
		Nosniff      string `header:"X-Content-Type-Options"`
		Body         []byte
	}
	huma.Register(api, huma.Operation{OperationID: "voluntarios-autorizacion-ver", Method: http.MethodGet, Path: path, Summary: "Ver la autorización del tutor (solo el equipo)", Tags: tags, Security: bearer},
		func(ctx context.Context, in *idPath) (*verOut, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "web.editar"); err != nil {
				return nil, err
			}
			for tipo, ext := range tiposAutorizacion {
				b, err := os.ReadFile(s.autorizacionBase(in.CID, in.ID) + ext)
				if err != nil {
					continue
				}
				return &verOut{ContentType: tipo, Disposition: mime.FormatMediaType("inline", map[string]string{"filename": "autorizacion" + ext}), CacheControl: "private, no-store", Nosniff: "nosniff", Body: b}, nil
			}
			return nil, problem.NotFound("No hay autorización subida.")
		})
}
