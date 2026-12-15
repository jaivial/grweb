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

func (s *Svc) participantesLista(ctx context.Context, q queryQ, cid uuid.UUID) ([]ParticipanteSorteo, error) {
	rows, err := q.Query(ctx, `SELECT id, nombre, created_at FROM sorteo_participantes WHERE competition_id = $1
		ORDER BY created_at DESC, id DESC`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ParticipanteSorteo{}
	for rows.Next() {
		var p ParticipanteSorteo
		if err := rows.Scan(&p.ID, &p.Nombre, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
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

	huma.Register(api, huma.Operation{OperationID: "sorteo-participantes-listar", Method: http.MethodGet, Path: base + "/participantes", Summary: "Participantes del sorteo presencial (más recientes primero)", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *cidIn) (*participantesOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar", "sorteo.sortear"); err != nil {
				return nil, err
			}
			it, err := s.participantesLista(ctx, s.a.DB, in.CID)
			if err != nil {
				return nil, err
			}
			return &participantesOut{Body: &listaParticipantes{Items: it, Total: len(it)}}, nil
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
				it, err := s.participantesLista(ctx, tx, in.CID)
				if err != nil {
					return err
				}
				out = &listaParticipantes{Items: it, Total: len(it)}
				return eventoParticipantes(ctx, tx, in.CID, id, "alta", len(it))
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
				it, err := s.participantesLista(ctx, tx, in.CID)
				if err != nil {
					return err
				}
				out = &listaParticipantes{Items: it, Total: len(it)}
				return eventoParticipantes(ctx, tx, in.CID, in.ID, "baja", len(it))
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
			if err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				type candidato struct {
					id     uuid.UUID
					nombre string
				}
				rows, err := tx.Query(ctx, `SELECT id, nombre FROM sorteo_participantes WHERE competition_id = $1 ORDER BY created_at DESC, id DESC`, in.CID)
				if err != nil {
					return err
				}
				candidatos := []candidato{}
				for rows.Next() {
					var c candidato
					if err := rows.Scan(&c.id, &c.nombre); err != nil {
						rows.Close()
						return err
					}
					candidatos = append(candidatos, c)
				}
				rows.Close()
				if err := rows.Err(); err != nil {
					return err
				}
				if len(candidatos) == 0 {
					return problem.Unprocessable("SIN_PARTICIPANTES", "Aún no hay participantes para realizar el sorteo.")
				}
				n, err := rand.Int(rand.Reader, big.NewInt(int64(len(candidatos))))
				if err != nil {
					return err
				}
				elegido := candidatos[n.Int64()]
				res = ResultadoSorteo{ID: newID(), ParticipanteID: elegido.id, ParticipanteNombre: elegido.nombre, Total: len(candidatos), Actor: actor(ctx)}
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
