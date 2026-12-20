package raffle

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/db"
	"github.com/jaivial/grweb/platform/pkg/events"
	"github.com/jaivial/grweb/platform/pkg/problem"
)

type PremioAsignado struct {
	ID     uuid.UUID `json:"id"`
	Nombre string    `json:"nombre"`
	Nota   *string   `json:"nota,omitempty"`
}

func (s *Svc) registerPremiosSorteo() {
	type entrada struct {
		CID       uuid.UUID `path:"cid"`
		SorteoID  uuid.UUID `path:"sid"`
		Resultado uuid.UUID `path:"id"`
		Body      struct {
			Items []uuid.UUID `json:"items" maxItems:"500"`
			Nota  *string     `json:"nota,omitempty" maxLength:"160"`
		}
	}
	huma.Register(s.a.API, huma.Operation{OperationID: "sorteo-ganador-premios", Method: http.MethodPut,
		Path:    "/api/admin/competiciones/{cid}/sorteo/sorteos/{sid}/ganadores/{id}/premios",
		Summary: "Guardar los premios de un ganador de este sorteo", Tags: tagSorteo, Security: bearer,
		Middlewares: huma.Middlewares{autenticado}},
		func(ctx context.Context, in *entrada) (*struct{}, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar"); err != nil {
				return nil, err
			}
			err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				var id uuid.UUID
				err := tx.QueryRow(ctx, `SELECT id FROM sorteo_resultados WHERE id = $1 AND competition_id = $2 AND sorteo_id = $3 FOR UPDATE`,
					in.Resultado, in.CID, in.SorteoID).Scan(&id)
				if errors.Is(err, pgx.ErrNoRows) {
					return problem.NotFound("El ganador no pertenece a este sorteo.")
				}
				if err != nil {
					return err
				}
				items := in.Body.Items
				if items == nil {
					items = []uuid.UUID{}
				}
				var validos, solicitados int
				if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM rifa_items WHERE competition_id=$1 AND id=ANY($2)),
					(SELECT count(DISTINCT x) FROM unnest($2::uuid[]) x)`, in.CID, items).Scan(&validos, &solicitados); err != nil {
					return err
				}
				if validos != solicitados {
					return problem.Unprocessable("PREMIO_NO_VALIDO", "Hay premios que no pertenecen a la competición.")
				}
				if _, err := tx.Exec(ctx, `DELETE FROM sorteo_resultado_premios WHERE resultado_id=$1 AND NOT (item_id=ANY($2))`, id, items); err != nil {
					return err
				}
				if in.Body.Nota != nil {
					nota := strings.TrimSpace(*in.Body.Nota)
					if _, err := tx.Exec(ctx, `UPDATE sorteo_resultado_premios SET nota=NULLIF($2,'') WHERE resultado_id=$1`, id, nota); err != nil {
						return err
					}
				}
				if _, err := tx.Exec(ctx, `INSERT INTO sorteo_resultado_premios (resultado_id,item_id,nota)
					SELECT $1,id,NULLIF($4,'') FROM rifa_items WHERE competition_id=$2 AND id=ANY($3)
					ON CONFLICT DO NOTHING`, id, in.CID, items, in.Body.Nota); err != nil {
					return err
				}
				return events.Enqueue(ctx, tx, events.New(ctx, "sorteo.ganadores", map[string]any{"sorteoId": in.SorteoID},
					events.Competition(in.CID.String()), events.Audience(events.Public), events.Subject("sorteo")))
			})
			return &struct{}{}, err
		})
}
