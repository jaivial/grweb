package openlifter

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/problem"
)

// CRUD of the entries of a desk (athletes registered in OpenLifter) and of their attempts, with the desk account.
// Every change goes through sincronizar, like a change made at the desk: it is stored, relinked, published to the
// live and applied by the open browsers of the desk («openlifter.mesa»). Entries created here take ids from
// primerIDServidor, far from the ids OpenLifter gives in a browser, so they never collide with an entry a desk created
// and has not sent yet.

const primerIDServidor = 9000

// EntradaMesa is an entry of a desk with its link to a GR Cup athlete.
type EntradaMesa struct {
	Datos    Entrada    `json:"datos"`
	AtletaID *uuid.UUID `json:"atletaId,omitempty"`
	Vinculo  string     `json:"vinculo"`
}

// IntentoIn is one attempt: weight and decision.
type IntentoIn struct {
	Kg        float64 `json:"kg" minimum:"0" maximum:"700" doc:"Peso del intento; 0 deja el intento sin peso"`
	Resultado string  `json:"resultado" enum:"pendiente,valido,nulo" doc:"pendiente (sin decidir), valido (good lift, verde) o nulo (no lift, rojo)"`
}

var estadoDe = map[string]int{"pendiente": 0, "valido": 1, "nulo": -1}

// movimientoDe accepts S/B/D and the GR Cup names (sq, bp, dl).
func movimientoDe(m string) (string, bool) {
	switch strings.ToUpper(m) {
	case "S", "SQ":
		return "S", true
	case "B", "BP":
		return "B", true
	case "D", "DL":
		return "D", true
	}
	return "", false
}

// convertir turns the JSON fields sent to the API into an OpenLifter entry (422 on a field of the wrong type).
func convertir(campos map[string]any, e *Entrada) error {
	b, err := json.Marshal(campos)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, e); err != nil {
		return problem.Unprocessable("ENTRADA_NO_VALIDA", "Algún campo no tiene el tipo de OpenLifter: "+err.Error())
	}
	if len([]rune(e.Name)) > 200 || len(e.Flight) > 2 || len(e.SquatKg) > 5 || len(e.BenchKg) > 5 || len(e.DeadliftKg) > 5 ||
		len(e.SquatStatus) > 5 || len(e.BenchStatus) > 5 || len(e.DeadliftStatus) > 5 {
		return problem.Unprocessable("ENTRADA_NO_VALIDA", "Nombre de 200 caracteres como mucho, flight de 2 y 5 intentos por movimiento.")
	}
	return nil
}

func cinco[T int | float64](a []T) []T {
	out := make([]T, 5)
	copy(out, a)
	return out
}

// normalizar leaves the five attempts of every lift (OpenLifter's shape), so an index is always valid.
func normalizar(e *Entrada) {
	e.SquatKg, e.BenchKg, e.DeadliftKg = cinco(e.SquatKg), cinco(e.BenchKg), cinco(e.DeadliftKg)
	e.SquatStatus, e.BenchStatus, e.DeadliftStatus = cinco(e.SquatStatus), cinco(e.BenchStatus), cinco(e.DeadliftStatus)
	if e.Platform == 0 {
		e.Platform = 1
	}
	if e.Day == 0 {
		e.Day = 1
	}
}

func intentos(e *Entrada, mov string) (*[]float64, *[]int) {
	switch mov {
	case "S":
		return &e.SquatKg, &e.SquatStatus
	case "B":
		return &e.BenchKg, &e.BenchStatus
	}
	return &e.DeadliftKg, &e.DeadliftStatus
}

func leerEntrada(ctx context.Context, tx pgx.Tx, cid uuid.UUID, mesa string, id int) (*Entrada, error) {
	var e Entrada
	err := tx.QueryRow(ctx, `SELECT datos FROM entradas WHERE competition_id = $1 AND mesa = $2 AND entry_id = $3`, cid, mesa, id).Scan(&e)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, problem.NotFound("Esa entrada no está en la mesa.")
	}
	if err != nil {
		return nil, err
	}
	normalizar(&e)
	return &e, nil
}

func (s *Svc) entradaMesa(ctx context.Context, cid uuid.UUID, mesa string, id int) (*EntradaMesa, error) {
	var m EntradaMesa
	err := s.a.DB.QueryRow(ctx, `SELECT datos, atleta_id, vinculo FROM entradas WHERE competition_id = $1 AND mesa = $2 AND entry_id = $3`, cid, mesa, id).Scan(&m.Datos, &m.AtletaID, &m.Vinculo)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, problem.NotFound("Esa entrada no está en la mesa.")
	}
	if err != nil {
		return nil, err
	}
	normalizar(&m.Datos)
	return &m, nil
}

// cambiarEntrada applies f to entry id under the desk lock and syncs it like a desk would.
func (s *Svc) cambiarEntrada(ctx context.Context, cid uuid.UUID, mesa string, id int, f func(*Entrada) error) (*EntradaMesa, error) {
	por, err := operar(ctx, cid)
	if err != nil {
		return nil, err
	}
	_, err = s.sincronizar(ctx, cid, por+" (API)", CuerpoSync{Mesa: mesa}, func(tx pgx.Tx, b *CuerpoSync) error {
		e, err := leerEntrada(ctx, tx, cid, mesa, id)
		if err != nil {
			return err
		}
		if err := f(e); err != nil {
			return err
		}
		e.ID = id
		b.Entradas = []Entrada{*e}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.entradaMesa(ctx, cid, mesa, id)
}

func (s *Svc) registerCRUD() {
	api := s.a.API
	base := "/api/admin/competiciones/{cid}/openlifter/entradas"

	type listaIn struct {
		CID  uuid.UUID `path:"cid"`
		Mesa string    `query:"mesa" required:"true" maxLength:"120"`
	}
	type listaOut struct {
		Body struct {
			Mesa     string        `json:"mesa"`
			Entradas []EntradaMesa `json:"entradas"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "openlifter-entradas", Method: http.MethodGet, Path: base, Summary: "Atletas inscritos en una mesa de OpenLifter (entradas con sus intentos y su vínculo)", Tags: tag, Security: bearer},
		func(ctx context.Context, in *listaIn) (*listaOut, error) {
			if _, err := operar(ctx, in.CID); err != nil {
				return nil, err
			}
			rows, err := s.a.DB.Query(ctx, `SELECT datos, atleta_id, vinculo FROM entradas WHERE competition_id = $1 AND mesa = $2 AND datos ? 'id' ORDER BY entry_id`, in.CID, in.Mesa)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			o := &listaOut{}
			o.Body.Mesa, o.Body.Entradas = in.Mesa, []EntradaMesa{}
			for rows.Next() {
				var m EntradaMesa
				if err := rows.Scan(&m.Datos, &m.AtletaID, &m.Vinculo); err != nil {
					return nil, err
				}
				normalizar(&m.Datos)
				o.Body.Entradas = append(o.Body.Entradas, m)
			}
			return o, rows.Err()
		})

	type unaIn struct {
		CID     uuid.UUID `path:"cid"`
		EntryID int       `path:"entryId" minimum:"0"`
		Mesa    string    `query:"mesa" required:"true" maxLength:"120"`
	}
	type unaOut struct{ Body *EntradaMesa }
	huma.Register(api, huma.Operation{OperationID: "openlifter-entrada", Method: http.MethodGet, Path: base + "/{entryId}", Summary: "Un atleta inscrito en la mesa", Tags: tag, Security: bearer},
		func(ctx context.Context, in *unaIn) (*unaOut, error) {
			if _, err := operar(ctx, in.CID); err != nil {
				return nil, err
			}
			m, err := s.entradaMesa(ctx, in.CID, in.Mesa, in.EntryID)
			return &unaOut{m}, err
		})

	type crearIn struct {
		CID  uuid.UUID      `path:"cid"`
		Mesa string         `query:"mesa" required:"true" maxLength:"120"`
		Body map[string]any `doc:"Campos de la entrada de OpenLifter (solo «name» es obligatorio; el resto toma los valores por defecto)"`
	}
	huma.Register(api, huma.Operation{OperationID: "openlifter-entrada-crear", Method: http.MethodPost, Path: base, DefaultStatus: http.StatusCreated, Summary: "Inscribir un atleta en la mesa (sin «id»: el siguiente libre desde 9000)", Tags: tag, Security: bearer},
		func(ctx context.Context, in *crearIn) (*unaOut, error) {
			por, err := operar(ctx, in.CID)
			if err != nil {
				return nil, err
			}
			var e Entrada
			if err := convertir(in.Body, &e); err != nil {
				return nil, err
			}
			if strings.TrimSpace(e.Name) == "" {
				return nil, problem.Unprocessable("NOMBRE_VACIO", "Falta el nombre del atleta («name»).")
			}
			normalizar(&e)
			_, err = s.sincronizar(ctx, in.CID, por+" (API)", CuerpoSync{Mesa: in.Mesa}, func(tx pgx.Tx, b *CuerpoSync) error {
				if e.ID == 0 {
					if err := tx.QueryRow(ctx, `SELECT GREATEST($3, COALESCE(MAX(entry_id) + 1, 0)) FROM entradas WHERE competition_id = $1 AND mesa = $2`, in.CID, in.Mesa, primerIDServidor).Scan(&e.ID); err != nil {
						return err
					}
				} else {
					var existe bool
					if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM entradas WHERE competition_id = $1 AND mesa = $2 AND entry_id = $3)`, in.CID, in.Mesa, e.ID).Scan(&existe); err != nil {
						return err
					}
					if existe {
						return problem.New(http.StatusConflict, "ENTRADA_EXISTE", "Ya hay una entrada con ese «id» en la mesa.")
					}
				}
				b.Entradas = []Entrada{e}
				return nil
			})
			if err != nil {
				return nil, err
			}
			m, err := s.entradaMesa(ctx, in.CID, in.Mesa, e.ID)
			return &unaOut{m}, err
		})

	type editarIn struct {
		CID     uuid.UUID      `path:"cid"`
		EntryID int            `path:"entryId" minimum:"0"`
		Mesa    string         `query:"mesa" required:"true" maxLength:"120"`
		Body    map[string]any `doc:"Campos de la entrada de OpenLifter que cambian (los demás se quedan igual; «id» no cambia)"`
	}
	huma.Register(api, huma.Operation{OperationID: "openlifter-entrada-editar", Method: http.MethodPatch, Path: base + "/{entryId}", Summary: "Editar un atleta inscrito (solo los campos enviados, intentos incluidos)", Tags: tag, Security: bearer},
		func(ctx context.Context, in *editarIn) (*unaOut, error) {
			m, err := s.cambiarEntrada(ctx, in.CID, in.Mesa, in.EntryID, func(e *Entrada) error {
				actual, err := json.Marshal(e)
				if err != nil {
					return err
				}
				var campos map[string]any
				if err := json.Unmarshal(actual, &campos); err != nil {
					return err
				}
				for k, v := range in.Body {
					campos[k] = v
				}
				var out Entrada
				if err := convertir(campos, &out); err != nil {
					return err
				}
				normalizar(&out)
				*e = out
				return nil
			})
			return &unaOut{m}, err
		})

	type borrarOut struct{}
	huma.Register(api, huma.Operation{OperationID: "openlifter-entrada-borrar", Method: http.MethodDelete, Path: base + "/{entryId}", DefaultStatus: http.StatusNoContent, Summary: "Quitar un atleta de la mesa (sus intentos dejan de publicarse)", Tags: tag, Security: bearer},
		func(ctx context.Context, in *unaIn) (*borrarOut, error) {
			por, err := operar(ctx, in.CID)
			if err != nil {
				return nil, err
			}
			_, err = s.sincronizar(ctx, in.CID, por+" (API)", CuerpoSync{Mesa: in.Mesa}, func(tx pgx.Tx, b *CuerpoSync) error {
				if _, err := leerEntrada(ctx, tx, in.CID, in.Mesa, in.EntryID); err != nil {
					return err
				}
				b.Borradas = []int{in.EntryID}
				return nil
			})
			return &borrarOut{}, err
		})

	type intentoPath struct {
		CID        uuid.UUID `path:"cid"`
		EntryID    int       `path:"entryId" minimum:"0"`
		Movimiento string    `path:"movimiento" doc:"S, B o D (también sq, bp, dl)"`
		Numero     int       `path:"numero" minimum:"1" maximum:"5" doc:"Intento (1-3; 4 y 5 para récords)"`
		Mesa       string    `query:"mesa" required:"true" maxLength:"120"`
	}
	type intentoIn struct {
		CID        uuid.UUID `path:"cid"`
		EntryID    int       `path:"entryId" minimum:"0"`
		Movimiento string    `path:"movimiento" doc:"S, B o D (también sq, bp, dl)"`
		Numero     int       `path:"numero" minimum:"1" maximum:"5" doc:"Intento (1-3; 4 y 5 para récords)"`
		Mesa       string    `query:"mesa" required:"true" maxLength:"120"`
		Body       IntentoIn
	}
	huma.Register(api, huma.Operation{OperationID: "openlifter-intento-guardar", Method: http.MethodPut, Path: base + "/{entryId}/intentos/{movimiento}/{numero}", Summary: "Crear o cambiar un intento: peso y decisión (pendiente, válido o nulo)", Tags: tag, Security: bearer},
		func(ctx context.Context, in *intentoIn) (*unaOut, error) {
			mov, ok := movimientoDe(in.Movimiento)
			if !ok {
				return nil, problem.Unprocessable("MOVIMIENTO_NO_VALIDO", "El movimiento es S, B o D.")
			}
			if in.Body.Kg == 0 && in.Body.Resultado != "pendiente" {
				return nil, problem.Unprocessable("INTENTO_SIN_PESO", "Un intento decidido necesita peso.")
			}
			if in.Body.Resultado == "pendiente" {
				// The live keeps a decision while OpenLifter still has the attempt pending (the judges' lights decide
				// first). To undo a decision the attempt is cleared first, which removes it from the live too, and then
				// declared again without a decision.
				actual, err := s.entradaMesa(ctx, in.CID, in.Mesa, in.EntryID)
				if err != nil {
					return nil, err
				}
				if _, st := intentos(&actual.Datos, mov); (*st)[in.Numero-1] != 0 {
					if _, err := s.cambiarEntrada(ctx, in.CID, in.Mesa, in.EntryID, func(e *Entrada) error {
						kg, st := intentos(e, mov)
						(*kg)[in.Numero-1], (*st)[in.Numero-1] = 0, 0
						return nil
					}); err != nil {
						return nil, err
					}
				}
			}
			m, err := s.cambiarEntrada(ctx, in.CID, in.Mesa, in.EntryID, func(e *Entrada) error {
				kg, st := intentos(e, mov)
				(*kg)[in.Numero-1], (*st)[in.Numero-1] = in.Body.Kg, estadoDe[in.Body.Resultado]
				return nil
			})
			return &unaOut{m}, err
		})
	huma.Register(api, huma.Operation{OperationID: "openlifter-intento-borrar", Method: http.MethodDelete, Path: base + "/{entryId}/intentos/{movimiento}/{numero}", Summary: "Borrar un intento (sin peso y sin decisión, como la × de la mesa)", Tags: tag, Security: bearer},
		func(ctx context.Context, in *intentoPath) (*unaOut, error) {
			mov, ok := movimientoDe(in.Movimiento)
			if !ok {
				return nil, problem.Unprocessable("MOVIMIENTO_NO_VALIDO", "El movimiento es S, B o D.")
			}
			m, err := s.cambiarEntrada(ctx, in.CID, in.Mesa, in.EntryID, func(e *Entrada) error {
				kg, st := intentos(e, mov)
				(*kg)[in.Numero-1], (*st)[in.Numero-1] = 0, 0
				return nil
			})
			return &unaOut{m}, err
		})
}
