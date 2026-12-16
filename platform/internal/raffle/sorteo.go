package raffle

// Sorteo presencial: participants added by hand at the venue and the draw itself. The winner is always chosen on the
// server with crypto/rand (uniform among the participants), inside a transaction with its history row and outbox event.

import (
	"context"
	"crypto/rand"
	"math/big"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/auth"
	"github.com/jaivial/grweb/platform/pkg/db"
	"github.com/jaivial/grweb/platform/pkg/events"
	"github.com/jaivial/grweb/platform/pkg/problem"
)

var tagSorteo = []string{"Sorteo"}

// ParticipanteSorteo is one person with a cash ticket in the draw.
type ParticipanteSorteo struct {
	ID        uuid.UUID `json:"id"`
	Nombre    string    `json:"nombre"`
	CreatedAt time.Time `json:"createdAt"`
}

// ResultadoSorteo is one draw: the winner name is frozen and survives participant deletions.
type ResultadoSorteo struct {
	ID                 uuid.UUID `json:"id"`
	ParticipanteID     uuid.UUID `json:"participanteId"`
	ParticipanteNombre string    `json:"participanteNombre"`
	Total              int       `json:"total"`
	Actor              string    `json:"actor"`
	CreatedAt          time.Time `json:"createdAt"`
}

type listaParticipantes struct {
	Items []ParticipanteSorteo `json:"items"`
	Total int                  `json:"total"`
}

type participantesOut struct{ Body *listaParticipantes }
type resultadoOut struct{ Body ResultadoSorteo }
type historialOut struct {
	Body *struct {
		Items []ResultadoSorteo `json:"items"`
	}
}

type queryQ interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// permitirSorteo accepts any of the given permissions (401 is already handled by autenticado).
func permitirSorteo(ctx context.Context, cid uuid.UUID, perms ...string) error {
	p, err := auth.User(ctx)
	if err != nil {
		return err
	}
	for _, perm := range perms {
		if p.Can(cid.String(), perm) {
			return nil
		}
	}
	return problem.Forbidden("Tu rol no tiene el permiso «" + strings.Join(perms, "» ni «") + "» en esta competición.")
}

func (s *Svc) participantesLista(ctx context.Context, q queryQ, cid uuid.UUID, limite int) (*listaParticipantes, error) {
	rows, err := q.Query(ctx, `SELECT id, nombre, created_at,
		CASE WHEN $2 > 0 THEN (SELECT COUNT(*) FROM sorteo_participantes WHERE competition_id = $1) ELSE 0 END
		FROM sorteo_participantes WHERE competition_id = $1
		ORDER BY created_at DESC, id DESC LIMIT NULLIF($2, 0)`, cid, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &listaParticipantes{Items: []ParticipanteSorteo{}}
	for rows.Next() {
		var p ParticipanteSorteo
		if err := rows.Scan(&p.ID, &p.Nombre, &p.CreatedAt, &out.Total); err != nil {
			return nil, err
		}
		out.Items = append(out.Items, p)
	}
	if limite == 0 {
		out.Total = len(out.Items)
	}
	return out, rows.Err()
}

func eventoParticipantes(ctx context.Context, tx pgx.Tx, cid, participanteID uuid.UUID, accion string, total int) error {
	return events.Enqueue(ctx, tx, events.New(ctx, "sorteo.participantes_actualizados", map[string]any{
		"accion": accion, "participanteId": participanteID, "total": total,
	}, events.Competition(cid.String()), events.ForPermission("sorteo.gestionar"), events.Subject("sorteo")))
}

func (s *Svc) registerSorteo() {
	api := s.a.API
	base := "/api/admin/competiciones/{cid}/sorteo"
	adminMw := huma.Middlewares{autenticado}
	type cidIn struct {
		CID uuid.UUID `path:"cid"`
	}

	type listaIn struct {
		CID    uuid.UUID `path:"cid"`
		Limite int       `query:"limite" minimum:"0" maximum:"16" doc:"Máximo de filas para la ruleta (0 devuelve la lista completa); total cuenta todos los boletos"`
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-participantes-listar", Method: http.MethodGet, Path: base + "/participantes", Summary: "Participantes del sorteo presencial (más recientes primero)", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *listaIn) (*participantesOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar", "sorteo.sortear"); err != nil {
				return nil, err
			}
			lista, err := s.participantesLista(ctx, s.a.DB, in.CID, in.Limite)
			if err != nil {
				return nil, err
			}
			return &participantesOut{Body: lista}, nil
		})

	type crearParticipanteIn struct {
		CID  uuid.UUID `path:"cid"`
		Body struct {
			Nombre string `json:"nombre" doc:"Nombre del participante (1 a 100 caracteres tras recortar)"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-participante-crear", Method: http.MethodPost, Path: base + "/participantes", Summary: "Añadir un participante al sorteo", Tags: tagSorteo, Security: bearer, DefaultStatus: http.StatusCreated, Middlewares: adminMw},
		func(ctx context.Context, in *crearParticipanteIn) (*participantesOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar"); err != nil {
				return nil, err
			}
			nombre := strings.TrimSpace(in.Body.Nombre)
			if nombre == "" {
				return nil, problem.Unprocessable("FALTA_NOMBRE", "Indica el nombre del participante.")
			}
			if utf8.RuneCountInString(nombre) > 100 {
				return nil, problem.Unprocessable("NOMBRE_LARGO", "El nombre admite como máximo 100 caracteres.")
			}
			id := newID()
			var out *listaParticipantes
			if err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `INSERT INTO sorteo_participantes (id, competition_id, nombre) VALUES ($1, $2, $3)`, id, in.CID, nombre); err != nil {
					return err
				}
				lista, err := s.participantesLista(ctx, tx, in.CID, 0)
				if err != nil {
					return err
				}
				out = lista
				return eventoParticipantes(ctx, tx, in.CID, id, "alta", lista.Total)
			}); err != nil {
				return nil, err
			}
			return &participantesOut{Body: out}, nil
		})

	type borrarParticipanteIn struct {
		CID uuid.UUID `path:"cid"`
		ID  uuid.UUID `path:"id"`
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-participante-borrar", Method: http.MethodDelete, Path: base + "/participantes/{id}", Summary: "Borrar un participante del sorteo", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *borrarParticipanteIn) (*participantesOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar"); err != nil {
				return nil, err
			}
			var out *listaParticipantes
			if err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, `DELETE FROM sorteo_participantes WHERE competition_id = $1 AND id = $2`, in.CID, in.ID)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					return problem.NotFound("Participante no encontrado.")
				}
				lista, err := s.participantesLista(ctx, tx, in.CID, 0)
				if err != nil {
					return err
				}
				out = lista
				return eventoParticipantes(ctx, tx, in.CID, in.ID, "baja", lista.Total)
			}); err != nil {
				return nil, err
			}
			return &participantesOut{Body: out}, nil
		})

	huma.Register(api, huma.Operation{OperationID: "sorteo-realizar", Method: http.MethodPost, Path: base + "/realizar", Summary: "Elegir un ganador al azar (criptográficamente uniforme)", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *cidIn) (*resultadoOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.sortear"); err != nil {
				return nil, err
			}
			var res ResultadoSorteo
			// Count and select from the same snapshot, even if tickets are added or removed during the draw.
			if err := pgx.BeginTxFunc(ctx, s.a.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
				var total int64
				if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM sorteo_participantes WHERE competition_id = $1`, in.CID).Scan(&total); err != nil {
					return err
				}
				if total == 0 {
					return problem.Unprocessable("SIN_PARTICIPANTES", "Aún no hay participantes para realizar el sorteo.")
				}
				n, err := rand.Int(rand.Reader, big.NewInt(total))
				if err != nil {
					return err
				}
				res = ResultadoSorteo{ID: newID(), Total: int(total), Actor: actor(ctx)}
				if err := tx.QueryRow(ctx, `SELECT id, nombre FROM sorteo_participantes WHERE id = (
					SELECT id FROM sorteo_participantes WHERE competition_id = $1
					ORDER BY created_at DESC, id DESC LIMIT 1 OFFSET $2
				)`, in.CID, n.Int64()).Scan(&res.ParticipanteID, &res.ParticipanteNombre); err != nil {
					return err
				}
				if err := tx.QueryRow(ctx, `INSERT INTO sorteo_resultados (id, competition_id, participante_id, participante_nombre, total, actor)
					VALUES ($1, $2, $3, $4, $5, $6) RETURNING created_at`,
					res.ID, in.CID, res.ParticipanteID, res.ParticipanteNombre, res.Total, res.Actor).Scan(&res.CreatedAt); err != nil {
					return err
				}
				return events.Enqueue(ctx, tx, events.New(ctx, "sorteo.realizado", res,
					events.Competition(in.CID.String()), events.ForPermission("sorteo.sortear"), events.Subject("sorteo")))
			}); err != nil {
				return nil, err
			}
			return &resultadoOut{Body: res}, nil
		})

	huma.Register(api, huma.Operation{OperationID: "sorteo-historial", Method: http.MethodGet, Path: base + "/historial", Summary: "Últimos sorteos realizados (100 como máximo)", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *cidIn) (*historialOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar", "sorteo.sortear"); err != nil {
				return nil, err
			}
			rows, err := s.a.DB.Query(ctx, `SELECT id, participante_id, participante_nombre, total, actor, created_at
				FROM sorteo_resultados WHERE competition_id = $1 ORDER BY created_at DESC, id DESC LIMIT 100`, in.CID)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			items := []ResultadoSorteo{}
			for rows.Next() {
				var r ResultadoSorteo
				if err := rows.Scan(&r.ID, &r.ParticipanteID, &r.ParticipanteNombre, &r.Total, &r.Actor, &r.CreatedAt); err != nil {
					return nil, err
				}
				items = append(items, r)
			}
			if err := rows.Err(); err != nil {
				return nil, err
			}
			out := &historialOut{Body: &struct {
				Items []ResultadoSorteo `json:"items"`
			}{Items: items}}
			return out, nil
		})
}
