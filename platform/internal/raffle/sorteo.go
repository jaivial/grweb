package raffle

// Sorteo presencial: participants added by hand at the venue and the draw itself. The winner is always chosen on the
// server with crypto/rand (uniform among the participants), inside a transaction with its history row and outbox event.

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jaivial/grweb/platform/pkg/auth"
	"github.com/jaivial/grweb/platform/pkg/db"
	"github.com/jaivial/grweb/platform/pkg/entexto"
	"github.com/jaivial/grweb/platform/pkg/events"
	"github.com/jaivial/grweb/platform/pkg/problem"
)

var tagSorteo = []string{"Sorteo"}

// Sorteo is one draw of the competition: its own participants and its own winners.
type Sorteo struct {
	ID                 uuid.UUID    `json:"id"`
	Nombre             string       `json:"nombre"`
	Orden              int          `json:"orden"`
	CreatedAt          time.Time    `json:"createdAt"`
	TotalParticipantes int          `json:"totalParticipantes"`
	TotalGanadores     int          `json:"totalGanadores"`
	Items              []ItemLigado `json:"items,omitempty"`
}

// ItemLigado is an item linked to a sorteo: its winner is assigned automatically when the sorteo is drawn.
type ItemLigado struct {
	ID     uuid.UUID `json:"id"`
	Nombre string    `json:"nombre"`
}

// ParticipanteSorteo is one person with a cash ticket in the draw.
type ParticipanteSorteo struct {
	ID        uuid.UUID `json:"id"`
	Nombre    string    `json:"nombre"`
	CreatedAt time.Time `json:"createdAt"`
}

// ResultadoSorteo is one draw: the winner name is frozen and survives participant deletions.
type ResultadoSorteo struct {
	ID                 uuid.UUID        `json:"id"`
	SorteoID           uuid.UUID        `json:"sorteoId"`
	SorteoNombre       string           `json:"sorteoNombre,omitempty"`
	ItemID             uuid.UUID        `json:"itemId,omitempty"`
	ItemNombre         string           `json:"itemNombre,omitempty"`
	Premios            []PremioAsignado `json:"premios,omitempty"`
	ParticipanteID     uuid.UUID        `json:"participanteId"`
	ParticipanteNombre string           `json:"participanteNombre"`
	Total              int              `json:"total"`
	Actor              string           `json:"actor"`
	CreatedAt          time.Time        `json:"createdAt"`
}

type listaParticipantes struct {
	Items []ParticipanteSorteo `json:"items"`
	Total int                  `json:"total"`
}

type listaSorteos struct {
	Items []Sorteo `json:"items"`
	Total int      `json:"total"`
}

// previoInyeccion is what injecting [inicio, fin] would do: which ticket numbers already exist in the sorteo.
type previoInyeccion struct {
	Inicio     int   `json:"inicio"`
	Fin        int   `json:"fin"`
	Total      int   `json:"total"`
	Existentes []int `json:"existentes"`
	Nuevos     []int `json:"nuevos"`
}

// resultadoInyeccion is the list after injecting, plus how many ticket numbers were added and how many were skipped.
type resultadoInyeccion struct {
	listaParticipantes
	Insertados int `json:"insertados"`
	Omitidos   int `json:"omitidos"`
}

type participantesOut struct{ Body *listaParticipantes }
type sorteosOut struct{ Body *listaSorteos }
type sorteoOut struct{ Body Sorteo }
type previoOut struct{ Body previoInyeccion }
type inyeccionOut struct{ Body *resultadoInyeccion }
type resultadoOut struct{ Body ResultadoSorteo }
type historialOut struct {
	Body *struct {
		Items []ResultadoSorteo `json:"items"`
	}
}

type queryQ interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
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

func (s *Svc) participantesLista(ctx context.Context, q queryQ, sid uuid.UUID, limite int) (*listaParticipantes, error) {
	rows, err := q.Query(ctx, `SELECT id, nombre, created_at,
		CASE WHEN $2 > 0 THEN (SELECT COUNT(*) FROM sorteo_participantes WHERE sorteo_id = $1) ELSE 0 END
		FROM sorteo_participantes WHERE sorteo_id = $1
		ORDER BY created_at DESC, id DESC LIMIT NULLIF($2, 0)`, sid, limite)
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

// itemsLigados returns the items linked to each sorteo of the competition (order of the item list).
func (s *Svc) itemsLigados(ctx context.Context, q queryQ, cid uuid.UUID) (map[uuid.UUID][]ItemLigado, error) {
	rows, err := q.Query(ctx, `SELECT si.sorteo_id, it.id, it.nombre FROM sorteo_items si
		JOIN rifa_items it ON it.id = si.item_id WHERE si.competition_id = $1 ORDER BY it.orden, si.created_at`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]ItemLigado{}
	for rows.Next() {
		var sid uuid.UUID
		var x ItemLigado
		if err := rows.Scan(&sid, &x.ID, &x.Nombre); err != nil {
			return nil, err
		}
		out[sid] = append(out[sid], x)
	}
	return out, rows.Err()
}

// sorteoDe returns the requested sorteo (it has to belong to the competition) or, without id, the first one of the
// competition — created as «Sorteo 1» when there is none, so the previous backoffice (which sends no sorteoId) keeps
// working during the blue/green overlap.
func (s *Svc) sorteoDe(ctx context.Context, q queryQ, cid, sid uuid.UUID) (uuid.UUID, error) {
	if sid != uuid.Nil {
		var existe bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sorteos WHERE id = $1 AND competition_id = $2)`, sid, cid).Scan(&existe); err != nil {
			return uuid.Nil, err
		}
		if !existe {
			return uuid.Nil, problem.NotFound("Sorteo no encontrado.")
		}
		return sid, nil
	}
	var id uuid.UUID
	err := q.QueryRow(ctx, `SELECT id FROM sorteos WHERE competition_id = $1 ORDER BY orden LIMIT 1`, cid).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, err
	}
	nuevo := newID()
	if err := q.QueryRow(ctx, `INSERT INTO sorteos (id, competition_id, nombre, orden) VALUES ($1, $2, 'Sorteo 1', 1)
		ON CONFLICT (competition_id, orden) DO NOTHING RETURNING id`, nuevo, cid).Scan(&id); err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, err
		}
		// otra petición lo acaba de crear
		if err := q.QueryRow(ctx, `SELECT id FROM sorteos WHERE competition_id = $1 ORDER BY orden LIMIT 1`, cid).Scan(&id); err != nil {
			return uuid.Nil, err
		}
	}
	return id, nil
}

// boleto is the name of an injected participant: its ticket number with four digits («0007»).
func boleto(n int) string { return fmt.Sprintf("%04d", n) }

// existentesEnRango returns the numbers of [inicio, fin] that already have a ticket in the sorteo.
func (s *Svc) existentesEnRango(ctx context.Context, q queryQ, sid uuid.UUID, inicio, fin int) ([]int, error) {
	nombres := make([]string, 0, fin-inicio+1)
	for n := inicio; n <= fin; n++ {
		nombres = append(nombres, boleto(n))
	}
	rows, err := q.Query(ctx, `SELECT nombre FROM sorteo_participantes WHERE sorteo_id = $1 AND nombre = ANY($2::text[])`, sid, nombres)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	yaEstan := map[string]bool{}
	for rows.Next() {
		var nombre string
		if err := rows.Scan(&nombre); err != nil {
			return nil, err
		}
		yaEstan[nombre] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []int{}
	for n := inicio; n <= fin; n++ {
		if yaEstan[boleto(n)] {
			out = append(out, n)
		}
	}
	return out, nil
}

// rangoInvalido: the first number can never be greater than or equal to the last one.
func rangoInvalido(inicio, fin int) error {
	if inicio >= fin {
		return problem.Unprocessable("RANGO_INVALIDO", "El número inicial tiene que ser menor que el final.")
	}
	return nil
}

// insertarBoletos adds one participant per ticket number, in batches (a range can be up to 10.000 numbers) and
// returns how many rows were inserted. The caller holds the sorteo's injection lock (advisory lock).
func insertarBoletos(ctx context.Context, tx pgx.Tx, cid, sid uuid.UUID, numeros []int) (int, error) {
	const lote = 500
	insertados := 0
	for i := 0; i < len(numeros); i += lote {
		hasta := min(i+lote, len(numeros))
		args := make([]any, 0, (hasta-i)*4)
		var sb strings.Builder
		sb.WriteString(`INSERT INTO sorteo_participantes (id, competition_id, sorteo_id, nombre) VALUES `)
		for j, n := range numeros[i:hasta] {
			if j > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(fmt.Sprintf("($%d,$%d,$%d,$%d)", j*4+1, j*4+2, j*4+3, j*4+4))
			args = append(args, newID(), cid, sid, boleto(n))
		}
		tag, err := tx.Exec(ctx, sb.String(), args...)
		if err != nil {
			return 0, err
		}
		insertados += int(tag.RowsAffected())
	}
	return insertados, nil
}

func eventoParticipantes(ctx context.Context, tx pgx.Tx, cid, sid, participanteID uuid.UUID, accion string, total int) error {
	return events.Enqueue(ctx, tx, events.New(ctx, "sorteo.participantes_actualizados", map[string]any{
		"accion": accion, "sorteoId": sid, "participanteId": participanteID, "total": total,
	}, events.Competition(cid.String()), events.ForPermission("sorteo.gestionar"), events.Subject("sorteo")))
}

func eventoInyeccion(ctx context.Context, tx pgx.Tx, cid, sid uuid.UUID, insertados, omitidos, total int) error {
	return events.Enqueue(ctx, tx, events.New(ctx, "sorteo.participantes_actualizados", map[string]any{
		"accion": "inyeccion", "sorteoId": sid, "insertados": insertados, "omitidos": omitidos, "total": total,
	}, events.Competition(cid.String()), events.ForPermission("sorteo.gestionar"), events.Subject("sorteo")))
}

func eventoSorteos(ctx context.Context, tx pgx.Tx, cid, sid uuid.UUID, accion, nombre string) error {
	return events.Enqueue(ctx, tx, events.New(ctx, "sorteo.sorteos_actualizados", map[string]any{
		"accion": accion, "sorteoId": sid, "nombre": nombre,
	}, events.Competition(cid.String()), events.ForPermission("sorteo.gestionar"), events.Subject("sorteo")))
}

func (s *Svc) registerSorteo() {
	api := s.a.API
	base := "/api/admin/competiciones/{cid}/sorteo"
	adminMw := huma.Middlewares{autenticado}
	type listaSorteosIn struct {
		CID uuid.UUID `path:"cid"`
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-sorteos-listar", Method: http.MethodGet, Path: base + "/sorteos", Summary: "Sorteos de la competición (con sus participantes y ganadores)", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *listaSorteosIn) (*sorteosOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar", "sorteo.sortear"); err != nil {
				return nil, err
			}
			// La primera vez que se abre la competición ya hay un «Sorteo 1» que seleccionar.
			if _, err := s.sorteoDe(ctx, s.a.DB, in.CID, uuid.Nil); err != nil {
				return nil, err
			}
			rows, err := s.a.DB.Query(ctx, `SELECT s.id, s.nombre, s.orden, s.created_at,
				(SELECT COUNT(*) FROM sorteo_participantes p WHERE p.sorteo_id = s.id),
				(SELECT COUNT(*) FROM sorteo_resultados r WHERE r.sorteo_id = s.id)
				FROM sorteos s WHERE s.competition_id = $1 ORDER BY s.orden`, in.CID)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			out := &listaSorteos{Items: []Sorteo{}}
			for rows.Next() {
				var x Sorteo
				if err := rows.Scan(&x.ID, &x.Nombre, &x.Orden, &x.CreatedAt, &x.TotalParticipantes, &x.TotalGanadores); err != nil {
					return nil, err
				}
				out.Items = append(out.Items, x)
			}
			if err := rows.Err(); err != nil {
				return nil, err
			}
			lig, err := s.itemsLigados(ctx, s.a.DB, in.CID)
			if err != nil {
				return nil, err
			}
			for i := range out.Items {
				out.Items[i].Items = lig[out.Items[i].ID]
			}
			out.Total = len(out.Items)
			return &sorteosOut{Body: out}, nil
		})

	type crearSorteoIn struct {
		CID  uuid.UUID `path:"cid"`
		Body struct {
			Nombre string      `json:"nombre" doc:"Nombre del sorteo (1 a 60 caracteres tras recortar)"`
			Items  []uuid.UUID `json:"items,omitempty" doc:"Items de la rifa ligados al sorteo: se asignan automaticamente a su ganador al sortear"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-sorteo-crear", Method: http.MethodPost, Path: base + "/sorteos", Summary: "Crear un sorteo (workspace) vacío", Tags: tagSorteo, Security: bearer, DefaultStatus: http.StatusCreated, Middlewares: adminMw},
		func(ctx context.Context, in *crearSorteoIn) (*sorteoOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar"); err != nil {
				return nil, err
			}
			nombre := strings.TrimSpace(in.Body.Nombre)
			if nombre == "" {
				return nil, problem.Unprocessable("FALTA_NOMBRE", "Indica el nombre del sorteo.")
			}
			if utf8.RuneCountInString(nombre) > 60 {
				return nil, problem.Unprocessable("NOMBRE_LARGO", "El nombre del sorteo admite como máximo 60 caracteres.")
			}
			var creado Sorteo
			if err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				creado = Sorteo{ID: newID(), Nombre: nombre}
				if err := tx.QueryRow(ctx, `INSERT INTO sorteos (id, competition_id, nombre, orden)
					VALUES ($1, $2, $3, (SELECT COALESCE(MAX(orden), 0) + 1 FROM sorteos WHERE competition_id = $2))
					RETURNING orden, created_at`, creado.ID, in.CID, nombre).Scan(&creado.Orden, &creado.CreatedAt); err != nil {
					return err
				}
				return eventoSorteos(ctx, tx, in.CID, creado.ID, "alta", nombre)
			}); err != nil {
				return nil, err
			}
			return &sorteoOut{Body: creado}, nil
		})

	type itemsSorteoIn struct {
		CID      uuid.UUID `path:"cid"`
		SorteoID uuid.UUID `path:"id"`
		Body     struct {
			Items []uuid.UUID `json:"items" doc:"Lista completa de items ligados al sorteo (sustituye la anterior)"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-items-put", Method: http.MethodPut, Path: base + "/sorteos/{id}/items", Summary: "Ligar (o reemplazar) los items de la rifa de un sorteo", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *itemsSorteoIn) (*sorteosOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar"); err != nil {
				return nil, err
			}
			if err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				if _, err := s.sorteoDe(ctx, tx, in.CID, in.SorteoID); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `DELETE FROM sorteo_items WHERE sorteo_id = $1`, in.SorteoID); err != nil {
					return err
				}
				if len(in.Body.Items) > 0 {
					if _, err := tx.Exec(ctx, `INSERT INTO sorteo_items (id, competition_id, sorteo_id, item_id)
						SELECT gen_random_uuid(), $1, $2, x FROM unnest($3::uuid[]) AS x
						JOIN rifa_items it ON it.id = x AND it.competition_id = $1
						ON CONFLICT (sorteo_id, item_id) DO NOTHING`, in.CID, in.SorteoID, in.Body.Items); err != nil {
						return err
					}
				}
				return eventoSorteos(ctx, tx, in.CID, in.SorteoID, "items", "")
			}); err != nil {
				return nil, err
			}
			rows, err := s.a.DB.Query(ctx, `SELECT s.id, s.nombre, s.orden, s.created_at,
				(SELECT COUNT(*) FROM sorteo_participantes p WHERE p.sorteo_id = s.id),
				(SELECT COUNT(*) FROM sorteo_resultados r WHERE r.sorteo_id = s.id)
				FROM sorteos s WHERE s.competition_id = $1 ORDER BY s.orden`, in.CID)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			out := &listaSorteos{Items: []Sorteo{}}
			for rows.Next() {
				var x Sorteo
				if err := rows.Scan(&x.ID, &x.Nombre, &x.Orden, &x.CreatedAt, &x.TotalParticipantes, &x.TotalGanadores); err != nil {
					return nil, err
				}
				out.Items = append(out.Items, x)
			}
			lig, err := s.itemsLigados(ctx, s.a.DB, in.CID)
			if err != nil {
				return nil, err
			}
			for i := range out.Items {
				out.Items[i].Items = lig[out.Items[i].ID]
			}
			out.Total = len(out.Items)
			return &sorteosOut{Body: out}, nil
		})

	type listaIn struct {
		CID      uuid.UUID `path:"cid"`
		SorteoID uuid.UUID `query:"sorteoId" doc:"Sorteo del que se listan los participantes (vacío: el primero de la competición)"`
		Limite   int       `query:"limite" minimum:"0" maximum:"16" doc:"Máximo de filas para la ruleta (0 devuelve la lista completa); total cuenta todos los boletos"`
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-participantes-listar", Method: http.MethodGet, Path: base + "/participantes", Summary: "Participantes de un sorteo presencial (más recientes primero)", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *listaIn) (*participantesOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar", "sorteo.sortear"); err != nil {
				return nil, err
			}
			sid, err := s.sorteoDe(ctx, s.a.DB, in.CID, in.SorteoID)
			if err != nil {
				return nil, err
			}
			lista, err := s.participantesLista(ctx, s.a.DB, sid, in.Limite)
			if err != nil {
				return nil, err
			}
			return &participantesOut{Body: lista}, nil
		})

	type crearParticipanteIn struct {
		CID      uuid.UUID `path:"cid"`
		SorteoID uuid.UUID `query:"sorteoId" doc:"Sorteo en el que se añade (vacío: el primero de la competición)"`
		Body     struct {
			Nombre string `json:"nombre" doc:"Nombre del participante (1 a 100 caracteres tras recortar)"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-participante-crear", Method: http.MethodPost, Path: base + "/participantes", Summary: "Añadir un participante a un sorteo", Tags: tagSorteo, Security: bearer, DefaultStatus: http.StatusCreated, Middlewares: adminMw},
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
				sid, err := s.sorteoDe(ctx, tx, in.CID, in.SorteoID)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO sorteo_participantes (id, competition_id, sorteo_id, nombre) VALUES ($1, $2, $3, $4)`, id, in.CID, sid, nombre); err != nil {
					return err
				}
				lista, err := s.participantesLista(ctx, tx, sid, 0)
				if err != nil {
					return err
				}
				out = lista
				return eventoParticipantes(ctx, tx, in.CID, sid, id, "alta", lista.Total)
			}); err != nil {
				return nil, err
			}
			return &participantesOut{Body: out}, nil
		})

	type borrarParticipanteIn struct {
		CID      uuid.UUID `path:"cid"`
		ID       uuid.UUID `path:"id"`
		SorteoID uuid.UUID `query:"sorteoId" doc:"Sorteo del que se borra (vacío: el primero de la competición)"`
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-participante-borrar", Method: http.MethodDelete, Path: base + "/participantes/{id}", Summary: "Borrar un participante de un sorteo", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *borrarParticipanteIn) (*participantesOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar"); err != nil {
				return nil, err
			}
			var out *listaParticipantes
			if err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				sid, err := s.sorteoDe(ctx, tx, in.CID, in.SorteoID)
				if err != nil {
					return err
				}
				tag, err := tx.Exec(ctx, `DELETE FROM sorteo_participantes WHERE sorteo_id = $1 AND id = $2`, sid, in.ID)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					return problem.NotFound("Participante no encontrado.")
				}
				lista, err := s.participantesLista(ctx, tx, sid, 0)
				if err != nil {
					return err
				}
				out = lista
				return eventoParticipantes(ctx, tx, in.CID, sid, in.ID, "baja", lista.Total)
			}); err != nil {
				return nil, err
			}
			return &participantesOut{Body: out}, nil
		})

	type rangoIn struct {
		CID      uuid.UUID `path:"cid"`
		SorteoID uuid.UUID `query:"sorteoId" doc:"Sorteo en el que se inyecta (vacío: el primero de la competición)"`
		Body     struct {
			Inicio int `json:"inicio" minimum:"0" maximum:"9999" doc:"Primer número de boleto del rango (inclusive)"`
			Fin    int `json:"fin" minimum:"0" maximum:"9999" doc:"Último número de boleto del rango (inclusive)"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-participantes-inyectar-previa", Method: http.MethodPost, Path: base + "/participantes/inyectar/previa", Summary: "Qué números del rango ya existen en el sorteo", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *rangoIn) (*previoOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar"); err != nil {
				return nil, err
			}
			if err := rangoInvalido(in.Body.Inicio, in.Body.Fin); err != nil {
				return nil, err
			}
			sid, err := s.sorteoDe(ctx, s.a.DB, in.CID, in.SorteoID)
			if err != nil {
				return nil, err
			}
			existentes, err := s.existentesEnRango(ctx, s.a.DB, sid, in.Body.Inicio, in.Body.Fin)
			if err != nil {
				return nil, err
			}
			esta := make(map[int]bool, len(existentes))
			for _, n := range existentes {
				esta[n] = true
			}
			nuevos := []int{}
			for n := in.Body.Inicio; n <= in.Body.Fin; n++ {
				if !esta[n] {
					nuevos = append(nuevos, n)
				}
			}
			return &previoOut{Body: previoInyeccion{Inicio: in.Body.Inicio, Fin: in.Body.Fin, Total: in.Body.Fin - in.Body.Inicio + 1, Existentes: existentes, Nuevos: nuevos}}, nil
		})

	huma.Register(api, huma.Operation{OperationID: "sorteo-participantes-inyectar", Method: http.MethodPost, Path: base + "/participantes/inyectar", Summary: "Inyectar como participantes los números de boleto del rango que aún no existen", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *rangoIn) (*inyeccionOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar"); err != nil {
				return nil, err
			}
			if err := rangoInvalido(in.Body.Inicio, in.Body.Fin); err != nil {
				return nil, err
			}
			var out *resultadoInyeccion
			if err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				sid, err := s.sorteoDe(ctx, tx, in.CID, in.SorteoID)
				if err != nil {
					return err
				}
				// Two injections of the same sorteo at once (two devices) run one after the other: the second one sees the
				// numbers the first inserted and skips them, so a range never duplicates tickets.
				if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('sorteo-inyeccion:' || $1::text, 0))`, sid); err != nil {
					return err
				}
				existentes, err := s.existentesEnRango(ctx, tx, sid, in.Body.Inicio, in.Body.Fin)
				if err != nil {
					return err
				}
				esta := make(map[int]bool, len(existentes))
				for _, n := range existentes {
					esta[n] = true
				}
				// De mayor a menor: la lista se ordena por created_at DESC, id DESC y así los números salen 0001, 0002…
				nuevos := []int{}
				for n := in.Body.Fin; n >= in.Body.Inicio; n-- {
					if !esta[n] {
						nuevos = append(nuevos, n)
					}
				}
				insertados, err := insertarBoletos(ctx, tx, in.CID, sid, nuevos)
				if err != nil {
					return err
				}
				lista, err := s.participantesLista(ctx, tx, sid, 0)
				if err != nil {
					return err
				}
				omitidos := len(existentes)
				out = &resultadoInyeccion{listaParticipantes: *lista, Insertados: insertados, Omitidos: omitidos}
				return eventoInyeccion(ctx, tx, in.CID, sid, insertados, omitidos, lista.Total)
			}); err != nil {
				return nil, err
			}
			return &inyeccionOut{Body: out}, nil
		})

	type realizarIn struct {
		CID      uuid.UUID `path:"cid"`
		SorteoID uuid.UUID `query:"sorteoId" doc:"Sorteo que se realiza (vacío: el primero de la competición)"`
		ItemID   uuid.UUID `query:"itemId" doc:"Premio de la rifa que se vincula al sorteo y se asigna al ganador"`
	}
	type borrarIn struct {
		CID      uuid.UUID `path:"cid"`
		SorteoID uuid.UUID `path:"id"`
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-borrar", Method: http.MethodDelete, Path: base + "/sorteos/{id}", Summary: "Eliminar un sorteo (workspace): participantes, resultados y la vinculación de sus items (los items no se borran)", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *borrarIn) (*struct{}, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar"); err != nil {
				return nil, err
			}
			if err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				if _, err := s.sorteoDe(ctx, tx, in.CID, in.SorteoID); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `DELETE FROM sorteo_items WHERE sorteo_id = $1`, in.SorteoID); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `DELETE FROM sorteo_resultados WHERE sorteo_id = $1`, in.SorteoID); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `DELETE FROM sorteo_participantes WHERE sorteo_id = $1`, in.SorteoID); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `DELETE FROM sorteos WHERE id = $1 AND competition_id = $2`, in.SorteoID, in.CID); err != nil {
					return err
				}
				return eventoSorteos(ctx, tx, in.CID, in.SorteoID, "baja", "")
			}); err != nil {
				return nil, err
			}
			return &struct{}{}, nil
		})

	huma.Register(api, huma.Operation{OperationID: "sorteo-realizar", Method: http.MethodPost, Path: base + "/realizar", Summary: "Elegir un ganador al azar (criptográficamente uniforme) entre los participantes de un sorteo", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *realizarIn) (*resultadoOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.sortear"); err != nil {
				return nil, err
			}
			var res ResultadoSorteo
			// Count and select from the same snapshot, even if tickets are added or removed during the draw.
			if err := pgx.BeginTxFunc(ctx, s.a.DB, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
				sid, err := s.sorteoDe(ctx, tx, in.CID, in.SorteoID)
				if err != nil {
					return err
				}
				// Serialize draws in the same workspace; simultaneous repeatable-read writers fail safely.
				if _, err := tx.Exec(ctx, `UPDATE sorteos SET orden = orden WHERE id = $1`, sid); err != nil {
					return err
				}
				var total int64
				// A ticket can win once per draw workspace.
				if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM sorteo_participantes p WHERE p.sorteo_id = $1 AND NOT EXISTS (
					SELECT 1 FROM sorteo_resultados r WHERE r.sorteo_id = p.sorteo_id AND r.participante_nombre = p.nombre)`, sid).Scan(&total); err != nil {
					return err
				}
				if total == 0 {
					return problem.Unprocessable("SIN_PARTICIPANTES", "Aún no hay participantes para realizar el sorteo.")
				}
				n, err := rand.Int(rand.Reader, big.NewInt(total))
				if err != nil {
					return err
				}
				res = ResultadoSorteo{ID: newID(), SorteoID: sid, Total: int(total), Actor: actor(ctx)}
				if err := tx.QueryRow(ctx, `SELECT id, nombre FROM sorteo_participantes WHERE id = (
					SELECT p.id FROM sorteo_participantes p WHERE p.sorteo_id = $1 AND NOT EXISTS (
						SELECT 1 FROM sorteo_resultados r WHERE r.sorteo_id = p.sorteo_id AND r.participante_nombre = p.nombre)
					ORDER BY p.created_at DESC, p.id DESC LIMIT 1 OFFSET $2
				)`, sid, n.Int64()).Scan(&res.ParticipanteID, &res.ParticipanteNombre); err != nil {
					return err
				}
				if err := tx.QueryRow(ctx, `INSERT INTO sorteo_resultados (id, competition_id, sorteo_id, participante_id, participante_nombre, total, actor)
					VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING created_at`,
					res.ID, in.CID, sid, res.ParticipanteID, res.ParticipanteNombre, res.Total, res.Actor).Scan(&res.CreatedAt); err != nil {
					return err
				}
				// The web (home + /sorteo) follows the winners in real time over the public stream.
				if in.ItemID != uuid.Nil {
					res.ItemID = in.ItemID
					if err := tx.QueryRow(ctx, `SELECT nombre FROM rifa_items WHERE competition_id = $1 AND id = $2`,
						in.CID, in.ItemID).Scan(&res.ItemNombre); err != nil {
						if errors.Is(err, pgx.ErrNoRows) {
							return problem.Unprocessable("PREMIO_NO_VALIDO", "Ese premio no pertenece a la competición.")
						}
						return err
					}
					if _, err := tx.Exec(ctx, `INSERT INTO sorteo_items (id, competition_id, sorteo_id, item_id)
						VALUES ($1, $2, $3, $4) ON CONFLICT (sorteo_id, item_id) DO NOTHING`,
						newID(), in.CID, sid, in.ItemID); err != nil {
						return err
					}
				} else if err := tx.QueryRow(ctx, `SELECT i.id, i.nombre FROM sorteo_items si JOIN rifa_items i ON i.id = si.item_id
					WHERE si.sorteo_id = $1 AND NOT EXISTS (SELECT 1 FROM sorteo_resultado_premios rp
						JOIN sorteo_resultados r ON r.id = rp.resultado_id WHERE r.sorteo_id = $1 AND rp.item_id = i.id)
					ORDER BY i.orden, i.id LIMIT 1`, sid).Scan(&res.ItemID, &res.ItemNombre); err != nil && !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				if res.ItemID != uuid.Nil {
					if _, err := tx.Exec(ctx, `INSERT INTO sorteo_resultado_premios (resultado_id, item_id) VALUES ($1, $2)`, res.ID, res.ItemID); err != nil {
						return err
					}
				}
				if err := events.Enqueue(ctx, tx, events.New(ctx, "sorteo.ganadores", map[string]any{"sorteoId": sid.String(), "ganador": res.ParticipanteNombre},
					events.Competition(in.CID.String()), events.Audience(events.Public), events.Subject("sorteo"))); err != nil {
					return err
				}
				return events.Enqueue(ctx, tx, events.New(ctx, "sorteo.realizado", res,
					events.Competition(in.CID.String()), events.ForPermission("sorteo.sortear"), events.Subject("sorteo")))
			}); err != nil {
				return nil, err
			}
			return &resultadoOut{Body: res}, nil
		})

	type historialIn struct {
		CID      uuid.UUID `path:"cid"`
		SorteoID uuid.UUID `query:"sorteoId" doc:"Sorteo del que se muestra el historial (vacío: todos los sorteos)"`
		Completo bool      `query:"completo" doc:"Incluye todos los resultados en la vista de ganadores"`
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-historial", Method: http.MethodGet, Path: base + "/historial", Summary: "Sorteos realizados (últimos 100 por defecto; sin sorteoId: todos los sorteos)", Tags: tagSorteo, Security: bearer, Middlewares: adminMw},
		func(ctx context.Context, in *historialIn) (*historialOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar", "sorteo.sortear"); err != nil {
				return nil, err
			}
			if _, err := s.sorteoDe(ctx, s.a.DB, in.CID, in.SorteoID); err != nil {
				return nil, err
			}
			rows, err := s.a.DB.Query(ctx, `SELECT r.id, r.participante_id, r.participante_nombre, r.total, r.actor, r.created_at, r.sorteo_id, COALESCE(so.nombre, ''),
					COALESCE((SELECT jsonb_agg(jsonb_build_object('id', i.id, 'nombre', i.nombre, 'nota', rp.nota) ORDER BY i.orden, i.id)
					FROM sorteo_resultado_premios rp JOIN rifa_items i ON i.id = rp.item_id WHERE rp.resultado_id = r.id), '[]'::jsonb)
				FROM sorteo_resultados r LEFT JOIN sorteos so ON so.id = r.sorteo_id
				WHERE r.competition_id = $1 AND ($2 = '00000000-0000-0000-0000-000000000000'::uuid OR r.sorteo_id = $2)
				ORDER BY r.created_at DESC, r.id DESC LIMIT (CASE WHEN $3::boolean THEN NULL ELSE 100 END)`, in.CID, in.SorteoID, in.Completo)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			items := []ResultadoSorteo{}
			for rows.Next() {
				var r ResultadoSorteo
				if err := rows.Scan(&r.ID, &r.ParticipanteID, &r.ParticipanteNombre, &r.Total, &r.Actor, &r.CreatedAt, &r.SorteoID, &r.SorteoNombre, &r.Premios); err != nil {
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

// registerGanadores publishes the winners of the on-site draws for the web (home + /sorteo) and the switch that
// shows or hides them. Both changes travel as the public event `sorteo.ganadores`: the pages refetch on it, so a
// draw or a flip of the switch is on screen in real time.
func (s *Svc) registerGanadores() {
	s.registerPremiosSorteo()
	api := s.a.API
	base := "/api/admin/competiciones/{cid}/sorteo"

	type GanadorPublico struct {
		Nombre string         `json:"nombre"`
		Premio *PremioPublico `json:"premio,omitempty"`
		En     time.Time      `json:"en"`
	}
	type GanadoresSorteoPublico struct {
		ID        string           `json:"id"`
		Nombre    string           `json:"nombre"`
		Ganadores []GanadorPublico `json:"ganadores"`
	}
	type GanadoresPublico struct {
		Visible bool                     `json:"visible" doc:"El backoffice muestra los ganadores en la web"`
		Sorteos []GanadoresSorteoPublico `json:"sorteos"`
	}
	type ganadoresPub struct {
		CacheControl string            `header:"Cache-Control"`
		Body         *GanadoresPublico `json:"body"`
	}

	huma.Register(api, huma.Operation{OperationID: "sorteo-ganadores-publico", Method: http.MethodGet, Path: "/api/competiciones/{slug}/sorteo/ganadores", Summary: "Ganadores de los sorteos presenciales, por sorteo (si son visibles)", Tags: tagSorteo},
		func(ctx context.Context, in *struct {
			Slug string `path:"slug" pattern:"^[a-z0-9-]{2,41}$"`
			entexto.Lang
		}) (*ganadoresPub, error) {
			c, err := s.comps.Public(ctx, in.Slug)
			if err != nil {
				return nil, err
			}
			out := &GanadoresPublico{Sorteos: []GanadoresSorteoPublico{}}
			var visible bool
			if err := s.a.DB.QueryRow(ctx, `SELECT COALESCE(sorteo_ganadores_visibles, false) FROM rifa_config WHERE competition_id = $1`, c.ID).Scan(&visible); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
			out.Visible = visible
			if visible {
				rows, err := s.a.DB.Query(ctx, `SELECT s.id, s.nombre, r.participante_nombre, r.created_at, it.nombre, it.descripcion, it.imagen_url, it.en
					FROM sorteos s JOIN sorteo_resultados r ON r.sorteo_id = s.id AND r.competition_id = s.competition_id
					LEFT JOIN LATERAL (SELECT i.nombre, i.descripcion, i.imagen_url, i.en FROM rifa_items i
						JOIN sorteo_resultado_premios rp ON rp.item_id = i.id WHERE rp.resultado_id = r.id ORDER BY i.orden, i.id LIMIT 1) it ON true
					WHERE s.competition_id = $1 ORDER BY s.orden, r.created_at DESC, r.id DESC`, c.ID)
				if err != nil {
					return nil, err
				}
				defer rows.Close()
				porID := map[uuid.UUID]*GanadoresSorteoPublico{}
				ordenID := []uuid.UUID{}
				for rows.Next() {
					var id uuid.UUID
					var nombre, ganador string
					var en time.Time
					var pNombre, pDesc, pImg *string
					var pEn map[string]string
					if err := rows.Scan(&id, &nombre, &ganador, &en, &pNombre, &pDesc, &pImg, &pEn); err != nil {
						return nil, err
					}
					g := porID[id]
					if g == nil {
						g = &GanadoresSorteoPublico{ID: id.String(), Nombre: nombre, Ganadores: []GanadorPublico{}}
						porID[id] = g
						ordenID = append(ordenID, id)
					}
					if len(g.Ganadores) < 10 { // latest 10: the draw history stays in the backoffice
						g.Ganadores = append(g.Ganadores, GanadorPublico{Nombre: nombrePublico(ganador), Premio: premio(pNombre, pDesc, pImg, pEn, in.En()), En: en})
					}
				}
				if err := rows.Err(); err != nil {
					return nil, err
				}
				for _, id := range ordenID {
					out.Sorteos = append(out.Sorteos, *porID[id])
				}
			}
			return &ganadoresPub{CacheControl: "no-cache", Body: out}, nil
		})

	type visibleIn struct {
		CID  uuid.UUID `path:"cid"`
		Body struct {
			Visible bool `json:"visible"`
		}
	}
	type visibleOut struct {
		Body struct {
			Visible bool `json:"visible"`
		}
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-ganadores-visible", Method: http.MethodPut, Path: base + "/ganadores/visible", Summary: "Mostrar u ocultar los ganadores de los sorteos en la web", Tags: tagSorteo, Security: bearer, Middlewares: huma.Middlewares{autenticado}},
		func(ctx context.Context, in *visibleIn) (*visibleOut, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar"); err != nil {
				return nil, err
			}
			err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `INSERT INTO rifa_config (competition_id) VALUES ($1) ON CONFLICT DO NOTHING`, in.CID); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE rifa_config SET sorteo_ganadores_visibles = $2, version = version + 1, updated_por = $3, updated_at = now() WHERE competition_id = $1`,
					in.CID, in.Body.Visible, actor(ctx)); err != nil {
					return err
				}
				return events.Enqueue(ctx, tx, events.New(ctx, "sorteo.ganadores", map[string]any{"visible": in.Body.Visible},
					events.Competition(in.CID.String()), events.Audience(events.Public), events.Subject("sorteo")))
			})
			if err != nil {
				return nil, err
			}
			out := &visibleOut{}
			out.Body.Visible = in.Body.Visible
			return out, nil
		})

	type ganadorBorrarIn struct {
		CID uuid.UUID `path:"cid"`
		ID  uuid.UUID `path:"id"`
	}
	huma.Register(api, huma.Operation{OperationID: "sorteo-ganador-borrar", Method: http.MethodDelete, Path: base + "/ganadores/{id}", Summary: "Quitar un ganador del historial del sorteo", Tags: tagSorteo, Security: bearer, Middlewares: huma.Middlewares{autenticado}},
		func(ctx context.Context, in *ganadorBorrarIn) (*struct{}, error) {
			if err := permitirSorteo(ctx, in.CID, "sorteo.gestionar"); err != nil {
				return nil, err
			}
			err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
				var nombre string
				if err := tx.QueryRow(ctx, `DELETE FROM sorteo_resultados WHERE id = $1 AND competition_id = $2 RETURNING participante_nombre`, in.ID, in.CID).Scan(&nombre); err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						return problem.New(http.StatusNotFound, "GANADOR_NO_ENCONTRADO", "El ganador ya no está en el historial del sorteo.")
					}
					return err
				}
				return events.Enqueue(ctx, tx, events.New(ctx, "sorteo.ganadores", map[string]any{"borrado": nombre},
					events.Competition(in.CID.String()), events.Audience(events.Public), events.Subject("sorteo")))
			})
			if err != nil {
				return nil, err
			}
			return &struct{}{}, nil
		})
}

// PremioPublico is the raffle item a winner took: what the web shows under the winner.
type PremioPublico struct {
	Nombre      string  `json:"nombre"`
	Descripcion string  `json:"descripcion,omitempty"`
	ImagenURL   *string `json:"imagenUrl,omitempty"`
}

// premio builds the public prize of a winner (nil when the boleto has no item), with the English texts on /en.
func premio(nombre, desc, img *string, en map[string]string, ingles bool) *PremioPublico {
	if nombre == nil {
		return nil
	}
	p := &PremioPublico{Nombre: *nombre, ImagenURL: img}
	if desc != nil {
		p.Descripcion = *desc
	}
	if ingles {
		d := entexto.Dict(en)
		p.Nombre, p.Descripcion = d.Or("nombre", p.Nombre), d.Or("descripcion", p.Descripcion)
	}
	return p
}
