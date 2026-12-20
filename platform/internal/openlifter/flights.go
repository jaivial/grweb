package openlifter

// Cómo llama la mesa a los flights de OpenLifter: «Flight» o «Grupo», con letras (A, B…) o números (1, 2…; A = 1).
// Solo cambia lo que se ve: las entradas guardan siempre la letra (OpenLifter solo admite A–P), así que cambiarlo no
// toca ningún intento, marca ni resultado. Se guarda en el «meet» del servidor (grcupEtiquetaFlight,
// grcupNumeracionFlight), la mesa nunca lo pisa al subir su setup y las mesas abiertas lo reciben por …/cambios.

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/db"
	"github.com/jaivial/grweb/platform/pkg/events"
	"github.com/jaivial/grweb/platform/pkg/problem"
)

// FlightsMesa is how the desk names its flights.
type FlightsMesa struct {
	Etiqueta   string `json:"etiqueta" enum:"flight,grupo" doc:"Texto del selector y de las cabeceras: «Flight A» o «Grupo A»"`
	Numeracion string `json:"numeracion" enum:"letras,numeros" doc:"letras: A, B…; numeros: 1, 2… (A = 1)"`
}

// flightsDe reads the naming of a meet (defaults: Flight, letters).
func flightsDe(meet map[string]any) FlightsMesa {
	f := FlightsMesa{Etiqueta: "flight", Numeracion: "letras"}
	if v, _ := meet["grcupEtiquetaFlight"].(string); v == "grupo" {
		f.Etiqueta = v
	}
	if v, _ := meet["grcupNumeracionFlight"].(string); v == "numeros" {
		f.Numeracion = v
	}
	return f
}

func (s *Svc) registerFlights() {
	api := s.a.API
	base := "/api/admin/competiciones/{cid}/openlifter"
	type in struct {
		CID  uuid.UUID `path:"cid"`
		Mesa string    `query:"mesa" required:"true" minLength:"1" maxLength:"120"`
	}
	type out struct{ Body FlightsMesa }
	leer := func(ctx context.Context, q interface {
		QueryRow(context.Context, string, ...any) pgx.Row
	}, cid uuid.UUID, mesa string) (FlightsMesa, error) {
		var meet map[string]any
		err := q.QueryRow(ctx, `SELECT meet FROM meets WHERE competition_id = $1 AND mesa = $2`, cid, mesa).Scan(&meet)
		if errors.Is(err, pgx.ErrNoRows) {
			return FlightsMesa{}, problem.NotFound("Esa competición no está preparada en el servidor.")
		}
		return flightsDe(meet), err
	}
	huma.Register(api, huma.Operation{OperationID: "openlifter-flights", Method: http.MethodGet, Path: base + "/meet/flights",
		Summary: "Meet setup: cómo se llaman los flights en la mesa (Flight o Grupo, letras o números)", Tags: tag, Security: bearer},
		func(ctx context.Context, i *in) (*out, error) {
			if _, err := operar(ctx, i.CID); err != nil {
				return nil, err
			}
			f, err := leer(ctx, s.a.DB, i.CID, i.Mesa)
			if err != nil {
				return nil, err
			}
			return &out{Body: f}, nil
		})

	type putIn struct {
		CID  uuid.UUID `path:"cid"`
		Mesa string    `query:"mesa" required:"true" minLength:"1" maxLength:"120"`
		Body FlightsMesa
	}
	huma.Register(api, huma.Operation{OperationID: "openlifter-flights-guardar", Method: http.MethodPut, Path: base + "/meet/flights",
		Summary: "Meet setup: mostrar «Flight» o «Grupo» y numerar con letras o números (solo cambia lo que se ve; las mesas abiertas lo aplican al momento)", Tags: tag, Security: bearer},
		func(ctx context.Context, i *putIn) (*out, error) {
			por, err := operar(ctx, i.CID)
			if err != nil {
				return nil, err
			}
			var f FlightsMesa
			err = db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, `UPDATE meets SET meet = meet || jsonb_build_object('grcupEtiquetaFlight', $3::text, 'grcupNumeracionFlight', $4::text),
					por = $5, updated_at = now() WHERE competition_id = $1 AND mesa = $2`, i.CID, i.Mesa, i.Body.Etiqueta, i.Body.Numeracion, por)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					return problem.NotFound("Esa competición no está preparada en el servidor.")
				}
				if f, err = leer(ctx, tx, i.CID, i.Mesa); err != nil {
					return err
				}
				// the open desks ask …/cambios, which carries the naming
				return events.Enqueue(ctx, tx, events.New(ctx, "openlifter.mesa", map[string]any{"mesa": i.Mesa, "dispositivo": "servidor"},
					events.Competition(i.CID.String()), events.ForPermission("directo.operar"), events.Subject("openlifter")))
			})
			if err != nil {
				return nil, err
			}
			s.a.Log.Info("openlifter.flights", "mesa", i.Mesa, "etiqueta", f.Etiqueta, "numeracion", f.Numeracion, "por", por)
			return &out{Body: f}, nil
		})
}
