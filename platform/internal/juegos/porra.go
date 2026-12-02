// porra.go: the parimutuel betting pool (contract §6.2). Markets are generated from the live scoreboard, per sex and
// competition (prueba), bets only with porra coins (min and max configurable), automatic close once a 2nd attempt is
// judged and a pot split without a house: winners share floor(pot × own bet / total bet on the winners); ties share
// among the tied; if nobody hit, everything comes back.
package juegos

import (
	"bytes"
	"context"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/db"
	"github.com/jaivial/grweb/platform/pkg/events"
	"github.com/jaivial/grweb/platform/pkg/problem"
)

// opcionVista is one athlete of a market with its live stake and odds (contract §6.2: bote / apostado_a_ese_atleta).
// Slug and FotoURL come from the scoreboard (public profile only); Categoria from the fantasy roster.
type opcionVista struct {
	AtletaID  uuid.UUID `json:"atletaId"`
	Nombre    string    `json:"nombre"`
	Slug      string    `json:"slug,omitempty"`
	FotoURL   string    `json:"fotoUrl,omitempty"`
	Categoria string    `json:"categoria,omitempty"`
	Apostado  int64     `json:"apostado"`
	Cuota     float64   `json:"cuota,omitempty"`
	// Semilla: virtual stake of the starting odds (profile ranking); the odds are (bote+semillas)/(apostado+semilla).
	Semilla int64 `json:"semilla"`
}

// mercadoVista is one market with its pot and odds.
type mercadoVista struct {
	ID         uuid.UUID     `json:"id"`
	Tipo       string        `json:"tipo" enum:"categoria,gl,movimiento"`
	Sexo       string        `json:"sexo" enum:"F,M"`
	Prueba     string        `json:"prueba" doc:"aep2, aep3 o vacío (atleta sin competición)"`
	Categoria  string        `json:"categoria,omitempty"`
	Movimiento string        `json:"movimiento,omitempty" enum:"sq,bp,dl"`
	Titulo     string        `json:"titulo"`
	Estado     string        `json:"estado" enum:"abierto,cerrado,liquidado"`
	Opciones   []opcionVista `json:"opciones"`
	Bote       int64         `json:"bote"`
	Semillas   int64         `json:"semillas" doc:"Suma de las semillas (apuesta virtual del punto de partida)"`
	Apuestas   int           `json:"apuestas"`
	Ganador    []uuid.UUID   `json:"ganador,omitempty"`
	// Devuelto está a true cuando el mercado se liquidó sin ganador (o lo anuló el staff): el bote volvió a las
	// apuestas y cada una recupera su importe (contract §6.2, caso «sin ganador» y «Anular y devolver»).
	Devuelto bool `json:"devuelto,omitempty"`
}

// mercadosVista lists the markets of a jornada with names, live pot and odds (botes grouped from apuestas).
func (s *Svc) mercadosVista(ctx context.Context, cid uuid.UUID, j *jornada) ([]mercadoVista, error) {
	semillas := map[uuid.UUID]map[string]int64{}
	rows, err := s.a.DB.Query(ctx, `SELECT id, tipo, sexo, prueba, categoria, movimiento, titulo, estado, opciones, ganador, semillas
		FROM mercados WHERE jornada_id = $1 ORDER BY created_at`, j.ID)
	if err != nil {
		return nil, err
	}
	var ms []mercadoRow
	titulos := map[uuid.UUID]string{}
	ganadores := map[uuid.UUID][]uuid.UUID{}
	for rows.Next() {
		var m mercadoRow
		var t string
		var g []uuid.UUID
		var sem map[string]int64
		if err := rows.Scan(&m.ID, &m.Tipo, &m.Sexo, &m.Prueba, &m.Categoria, &m.Movimiento, &t, &m.Estado, &m.Opciones, &g, &sem); err != nil {

			rows.Close()
			return nil, err
		}
		ms = append(ms, m)
		titulos[m.ID] = t
		ganadores[m.ID] = g
		semillas[m.ID] = sem
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return []mercadoVista{}, nil
	}
	nombres := map[uuid.UUID]string{}
	categorias := map[uuid.UUID]string{}
	var ids []uuid.UUID
	for _, m := range ms {
		ids = append(ids, m.Opciones...)
	}
	// Name of the jornada first; a closed/historical jornada may have no fantasy roster: fall back to the latest
	// name of that athlete in the competition.
	rows, err = s.a.DB.Query(ctx, `SELECT DISTINCT ON (atleta_id) atleta_id, nombre_publico, categoria FROM fantasy_atletas
		WHERE competition_id = $1 AND atleta_id = ANY($2) ORDER BY atleta_id, (jornada_id = $3) DESC, updated_at DESC`, cid, ids, j.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var aid uuid.UUID
		var n, cat string
		if err := rows.Scan(&aid, &n, &cat); err != nil {
			rows.Close()
			return nil, err
		}
		nombres[aid] = n
		categorias[aid] = cat
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Slug and photo are not in fantasy_atletas: they come from the scoreboard of the day (cached 1 s by marcador).
	// Without a scoreboard the options just come without them.
	fichas := map[uuid.UUID]*MarcadorAtleta{}
	if m, _, _ := s.marcador(ctx, cid, j.Dia); m != nil {
		for i := range m.Atletas {
			fichas[m.Atletas[i].AtletaID] = &m.Atletas[i]
		}
	}
	type botesKey struct {
		mercado, atleta uuid.UUID
	}
	apostado := map[botesKey]int64{}
	nApuestas := map[botesKey]int{}
	rows, err = s.a.DB.Query(ctx, `SELECT mercado_id, atleta_id, apostado, n FROM botes WHERE jornada_id = $1`, j.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var mercadoID, atletaID uuid.UUID
		var importe int64
		var n int
		if err := rows.Scan(&mercadoID, &atletaID, &importe, &n); err != nil {
			rows.Close()
			return nil, err
		}
		k := botesKey{mercadoID, atletaID}
		apostado[k] = importe
		nApuestas[k] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]mercadoVista, 0, len(ms))
	for _, m := range ms {
		v := mercadoVista{ID: m.ID, Tipo: m.Tipo, Sexo: m.Sexo, Prueba: m.Prueba, Categoria: m.Categoria, Movimiento: m.Movimiento,
			Titulo: titulos[m.ID], Estado: m.Estado, Ganador: ganadores[m.ID], Opciones: []opcionVista{}}
		bote := int64(0)
		for _, a := range m.Opciones {
			bote += apostado[botesKey{m.ID, a}]
		}
		sem := semillas[m.ID]
		semTotal := sumaSemillas(m.Opciones, sem)
		for _, a := range m.Opciones {
			k := botesKey{m.ID, a}
			if nombres[a] == "" && apostado[k] == 0 {
				continue // an athlete deleted after the market was generated, without bets: nothing to show
			}
			op := opcionVista{AtletaID: a, Nombre: nombres[a], Categoria: categorias[a], Apostado: apostado[k], Semilla: sem[a.String()]}
			if f := fichas[a]; f != nil {
				op.Slug, op.FotoURL = f.Slug, f.FotoURL
			}
			op.Cuota = cuotaDe(bote, semTotal, op.Apostado, op.Semilla)
			v.Apuestas += nApuestas[k]
			v.Opciones = append(v.Opciones, op)
		}
		v.Bote = bote
		v.Semillas = semTotal
		// Nadie acertó al ganador (o el staff anuló el mercado): el bote volvió a las apuestas (contract §6.2).
		if m.Estado == "liquidado" && v.Apuestas > 0 {
			var aGanadores int64
			for _, g := range ganadores[m.ID] {
				aGanadores += apostado[botesKey{m.ID, g}]
			}
			v.Devuelto = aGanadores == 0
		}
		out = append(out, v)
	}
	return out, nil
}

// guion formats a weight class the way the public views do (−83 with a typographic minus).
func guion(cat string) string {
	s := ""
	for i, c := range cat {
		if i == 0 && c == '-' {
			s += "−"
			continue
		}
		s += string(c)
	}
	return s
}

func buscarMercado(mercados []mercadoRow, k claveMercado) *mercadoRow {
	for i := range mercados {
		m := &mercados[i]
		if claveDe(*m) == k {
			return m
		}
	}
	return nil
}

// cerrarMercadosTx closes open markets once a 2nd attempt is judged (contract §6.2): `categoria` when any of its
// athletes has one; `gl` and `movimiento` when any athlete of that sex and prueba has one.
func cerrarMercadosTx(ctx context.Context, tx pgx.Tx, cid uuid.UUID, j jornada, m *Marcador, mercados []mercadoRow) error {
	for _, mc := range mercados {
		if mc.Estado != "abierto" || !cerrarMercado(m, mc) {
			continue
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM mercados WHERE id = $1 FOR UPDATE`, mc.ID); err != nil { // ST2-R1-8
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mercados SET estado = 'cerrado', cerrado_en = clock_timestamp(), version = version + 1, updated_at = now() WHERE id = $1 AND estado = 'abierto'`, mc.ID); err != nil {
			return err
		}
		if err := events.Enqueue(ctx, tx, events.New(ctx, "porra.mercado",
			map[string]any{"mercadoId": mc.ID.String(), "estado": "cerrado"},
			events.Competition(cid.String()), events.Audience(events.Public))); err != nil {
			return err
		}
	}
	return nil
}

// cerrarMercadosJornadaTx closes every open market of a jornada being closed (ST2-R1-5: no open market in a
// closed jornada). The caller holds the jornada FOR UPDATE, so no bet is in flight.
func cerrarMercadosJornadaTx(ctx context.Context, tx pgx.Tx, cid, jid uuid.UUID) error {
	rows, err := tx.Query(ctx, `UPDATE mercados SET estado = 'cerrado', cerrado_en = clock_timestamp(), version = version + 1, updated_at = now()
		WHERE jornada_id = $1 AND estado = 'abierto' RETURNING id`, jid)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := events.Enqueue(ctx, tx, events.New(ctx, "porra.mercado", map[string]any{"mercadoId": id.String(), "estado": "cerrado"},
			events.Competition(cid.String()), events.Audience(events.Public))); err != nil {
			return err
		}
	}
	return nil
}

// cerrarMercadoATx closes a market by hand (staff), whatever the scoreboard says: no more bets. Only an open market
// can be closed (409 otherwise).
func cerrarMercadoATx(ctx context.Context, tx pgx.Tx, cid uuid.UUID, mc mercadoRow) error {
	// ST2-R1-8: wait for the bets holding the market FOR SHARE before taking the clock: cerrado_en > their created_at
	if _, err := tx.Exec(ctx, `SELECT 1 FROM mercados WHERE id = $1 FOR UPDATE`, mc.ID); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE mercados SET estado = 'cerrado', cerrado_en = clock_timestamp(), version = version + 1, updated_at = now() WHERE id = $1 AND estado = 'abierto'`, mc.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return problem.Conflict("MERCADO_NO_ABIERTO", "El mercado ya está cerrado o liquidado.")
	}
	// audit: who closed it (the public event below carries no actor)
	if err := events.Enqueue(ctx, tx, events.New(ctx, "juegos.porra.cierre_manual",
		map[string]any{"mercadoId": mc.ID.String(), "por": actor(ctx)},
		events.Competition(cid.String()), events.ForPermission("directo.operar"))); err != nil {
		return err
	}
	return events.Enqueue(ctx, tx, events.New(ctx, "porra.mercado",
		map[string]any{"mercadoId": mc.ID.String(), "estado": "cerrado"},
		events.Competition(cid.String()), events.Audience(events.Public)))
}

func cerrarMercado(m *Marcador, mc mercadoRow) bool {
	enOpciones := func(aid uuid.UUID) bool {
		for _, x := range mc.Opciones {
			if x == aid {
				return true
			}
		}
		return false
	}
	// the market stays open through the first attempts and closes once a 2nd attempt is judged (Jaime 26-nov:
	// the 3rd attempt is lived with the porra already closed)
	juzgado := func(ma *MarcadorAtleta, mov string) bool {
		for _, mi := range ma.Intentos[mov] {
			if mi.N >= 2 && mi.Resultado != "pendiente" {
				return true
			}
		}
		return false
	}
	for i := range m.Atletas {
		ma := &m.Atletas[i]
		switch mc.Tipo {
		case "categoria":
			if enOpciones(ma.AtletaID) {
				for _, mv := range movimientos {
					if juzgado(ma, mv) {
						return true
					}
				}
			}
		case "gl":
			if ma.Sexo == mc.Sexo && ma.Prueba == mc.Prueba {
				for _, mv := range movimientos {
					if juzgado(ma, mv) {
						return true
					}
				}
			}
		case "movimiento":
			if ma.Sexo == mc.Sexo && ma.Prueba == mc.Prueba && juzgado(ma, mc.Movimiento) {
				return true
			}
		}
	}
	return false
}

// apostarTx places one bet (fan session): open market, configurable min and max, athlete of the market, porra
// coins with the atomic spend. Everything in one transaction; ref apuesta:<id> keeps the ledger exact.
// The market row is read FOR SHARE: the bet and the close/liquidation of the market are serialized (a bet can
// never slip into a market that is being closed or settled, contract §6.2).
func (s *Svc) apostarTx(ctx context.Context, tx pgx.Tx, cid uuid.UUID, j jornada, cfg *Config, fanID uuid.UUID, alias string, mercadoID, atletaID uuid.UUID, importe int64, nombre string) (uuid.UUID, error) {
	if err := cfg.abiertos(); err != nil {
		return uuid.Nil, err
	}
	// ST2-R1-5: the jornada is re-read FOR SHARE inside the transaction (it was read before it): its close
	// (PATCH, FOR UPDATE) waits for the bets in flight and no bet gets in after it.
	j, err := scanJornada(tx.QueryRow(ctx, selJornada+` FROM jornadas WHERE id = $1 FOR SHARE`, j.ID))
	if err != nil {
		return uuid.Nil, err
	}
	var m mercadoRow
	err = tx.QueryRow(ctx, `SELECT id, tipo, sexo, categoria, movimiento, estado, opciones FROM mercados WHERE id = $1 AND jornada_id = $2 FOR SHARE`, mercadoID, j.ID).
		Scan(&m.ID, &m.Tipo, &m.Sexo, &m.Categoria, &m.Movimiento, &m.Estado, &m.Opciones)
	if db.IsNoRows(err) {
		return uuid.Nil, problem.NotFound("Ese mercado no existe.")
	}
	if err != nil {
		return uuid.Nil, err
	}
	if m.Estado != "abierto" {
		return uuid.Nil, problem.Conflict("MERCADO_CERRADO", "El mercado está cerrado: no se aceptan más apuestas.")
	}
	if !j.jugable() {
		return uuid.Nil, problem.Conflict("JORNADA_NO_JUGABLE", "La jornada no está abierta para jugar.")
	}
	if j.apuestasCerradas() {
		return uuid.Nil, problem.Conflict("APUESTAS_CERRADAS", "Las apuestas de esta jornada ya están cerradas.")
	}
	if importe < int64(cfg.PorraMin) || importe > int64(cfg.PorraMax) {
		return uuid.Nil, problem.Unprocessable("IMPORTE_NO_VALIDO", "Cada apuesta va de "+itoa(cfg.PorraMin)+" a "+itoa(cfg.PorraMax)+" monedas.")
	}
	valido := false
	for _, x := range m.Opciones {
		if x == atletaID {
			valido = true
			break
		}
	}
	if !valido {
		return uuid.Nil, problem.Unprocessable("ATLETA_NO_EN_MERCADO", "Ese atleta no participa en este mercado.")
	}
	// ST2-R1-4: double tap. The fan's bets are serialized and the same bet repeated within 3 s is the same bet:
	// it answers the first one (idempotent 200), with no second charge.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "apuesta-fan:"+j.ID.String()+":"+fanID.String()); err != nil {
		return uuid.Nil, err
	}
	var previa uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM apuestas WHERE jornada_id = $1 AND fan_id = $2 AND created_at > clock_timestamp() - interval '3 seconds'
		AND mercado_id = $3 AND atleta_id = $4 AND importe = $5 ORDER BY created_at DESC LIMIT 1`, j.ID, fanID, mercadoID, atletaID, importe).Scan(&previa)
	if err == nil {
		return previa, nil
	}
	if !db.IsNoRows(err) {
		return uuid.Nil, err
	}
	aid := newID()
	if err := gastarTx(ctx, tx, j, fanID, Porra, importe, "apuesta", "apuesta:"+aid.String(), alias); err != nil {
		return uuid.Nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO apuestas (id, competition_id, jornada_id, mercado_id, fan_id, atleta_id, importe, created_at, atleta_nombre)
		VALUES ($1,$2,$3,$4,$5,$6,$7, clock_timestamp(), COALESCE(NULLIF($8, ''), (SELECT x.nombre_publico FROM fantasy_atletas x
			WHERE x.competition_id = $2 AND x.atleta_id = $6 ORDER BY (x.jornada_id = $3) DESC, x.updated_at DESC LIMIT 1), ''))`,
		aid, cid, j.ID, mercadoID, fanID, atletaID, importe, nombre); err != nil {
		return uuid.Nil, err
	}
	// Live odds for everybody (contract §6.2): new pot and per-athlete stake/odds of this market.
	return aid, encolarCuotasTx(ctx, tx, cid, m)
}

// encolarCuotasTx enqueues porra.mercado with the current pot and odds of an open market.
func encolarCuotasTx(ctx context.Context, tx pgx.Tx, cid uuid.UUID, m mercadoRow) error {
	rows, err := tx.Query(ctx, `SELECT atleta_id, apostado FROM botes WHERE mercado_id = $1`, m.ID)
	if err != nil {
		return err
	}
	apostado := map[uuid.UUID]int64{}
	for rows.Next() {
		var a uuid.UUID
		var n int64
		if err := rows.Scan(&a, &n); err != nil {
			rows.Close()
			return err
		}
		apostado[a] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	bote := int64(0)
	for _, a := range m.Opciones {
		bote += apostado[a]
	}
	sem := semillasMercado(ctx, tx, m.ID)
	semTotal := sumaSemillas(m.Opciones, sem)
	ops := make([]map[string]any, 0, len(m.Opciones))
	for _, a := range m.Opciones {
		s := sem[a.String()]
		ops = append(ops, map[string]any{"atletaId": a.String(), "apostado": apostado[a], "semilla": s, "cuota": cuotaDe(bote, semTotal, apostado[a], s)})
	}
	return events.Enqueue(ctx, tx, events.New(ctx, "porra.mercado",
		map[string]any{"mercadoId": m.ID.String(), "estado": m.Estado, "bote": bote, "semillas": semTotal, "opciones": ops},
		events.Competition(cid.String()), events.Audience(events.Public)))
}

// resultadoMercado is what the scoreboard says about a market (contract §6.2). The three cases are different and
// must not be mixed:
//   - definitivo=false: the result is NOT definitive yet (the category is not published, or some category of the
//     sex of a GL/movement market is not published): the market stays closed and its pot is not touched
//     (409 RESULTADO_PENDIENTE in the API).
//   - definitivo=true with winners: the result is definitive and there is a winner (or a tie): the pot is split
//     parimutuel.
//   - definitivo=true without winners: the result is definitive and NOBODY won (nobody finished or nobody has a
//     valid lift): the whole pot comes back to everybody and the market is settled.
//
// `devolver` is the explicit action of the staff (backoffice «Anular y devolver»): the whole pot comes back and
// the market is settled even if the result is not definitive yet. It is audited with an admin event.
type resultadoMercado struct {
	definitivo bool
	ganadores  []uuid.UUID
	devolver   bool
}

// liquidarMercadoTx settles a market with the parimutuel split (contract §6.2). The market row is locked
// FOR UPDATE: a bet that arrives while the market is being settled cannot slip in (contract §6.2). The payouts go
// in fan_id order (like every other operation of the wallet, contract §6.3): two settlements of different
// markets cannot interleave and deadlock. Idempotent by estado and premio refs.
func liquidarMercadoTx(ctx context.Context, tx pgx.Tx, cid uuid.UUID, j jornada, cfg *Config, mc *mercadoRow, res resultadoMercado) error {
	if mc == nil {
		return nil // market not generated: nothing to settle
	}
	if mc.Estado == "liquidado" {
		return nil
	}
	var estadoActual string
	if err := tx.QueryRow(ctx, `SELECT estado FROM mercados WHERE id = $1 FOR UPDATE`, mc.ID).Scan(&estadoActual); err != nil {
		if db.IsNoRows(err) {
			return nil // the market is gone: nothing to settle
		}
		return err
	}
	if estadoActual == "liquidado" {
		return nil
	}
	if !res.definitivo && !res.devolver {
		// The result is not definitive yet: the market stays closed and the pot is not touched.
		return problem.Conflict("RESULTADO_PENDIENTE", "El resultado del mercado todavía no es definitivo: no se puede liquidar.")
	}
	ganadores := res.ganadores
	if res.devolver {
		ganadores = nil // nobody won: the whole pot comes back
	}
	if ganadores == nil {
		ganadores = []uuid.UUID{}
	}
	// The bets already refunded by the options sync (`devuelta_at` set) are not in the pot any more: their coins
	// went back to the fan and must not pay out a second time nor dilute the winners (BIZ-200 R2-1).
	rows, err := tx.Query(ctx, `SELECT id, atleta_id, fan_id, importe FROM apuestas WHERE mercado_id = $1 AND devuelta_at IS NULL ORDER BY fan_id, id`, mc.ID)
	if err != nil {
		return err
	}
	var apuestas []apuestaLote
	for rows.Next() {
		var a apuestaLote
		if err := rows.Scan(&a.ID, &a.AtletaID, &a.FanID, &a.Importe); err != nil {
			rows.Close()
			return err
		}
		apuestas = append(apuestas, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	premios := repartoBote(apuestas, ganadores, semillasMercado(ctx, tx, mc.ID))
	// Nobody backed a winner (or there is no winner): repartoBote gives every stake back, and that is a refund, not
	// a prize, even when the market has a winner (wallet history and «Mis apuestas»).
	acierto := false
	for _, a := range apuestas {
		for _, g := range ganadores {
			if a.AtletaID == g {
				acierto = true
			}
		}
	}
	// The credits of a transaction always take the wallets in fan_id order (contract §6.3): two liquidations that
	// run at the same time (the worker and the backoffice) cannot deadlock each other.
	sort.Slice(premios, func(i, k int) bool {
		a, b := premios[i].FanID, premios[k].FanID
		if a != b {
			return bytes.Compare(a[:], b[:]) < 0 // the same order as `ORDER BY fan_id` of PostgreSQL
		}
		ap, bp := premios[i].ApuestaID, premios[k].ApuestaID
		return bytes.Compare(ap[:], bp[:]) < 0
	})
	for _, p := range premios {
		motivo := "premio_porra"
		if !acierto {
			motivo = "devolucion"
		}
		if p.Importe <= 0 {
			continue
		}
		if _, err := acreditarTx(ctx, tx, j, p.FanID, Porra, p.Importe, motivo, "premio:"+p.ApuestaID.String(), ""); err != nil {
			return err
		}
	}
	estado := "liquidado"
	if _, err := tx.Exec(ctx, `UPDATE mercados SET estado = $2, ganador = $3, liquidado_at = now(), version = version + 1, updated_at = now()
		WHERE id = $1 AND estado <> 'liquidado'`, mc.ID, estado, ganadores); err != nil {
		return err
	}
	if res.devolver {
		// The staff annulled the market: the audit event says who did it (the actor comes from the request).
		if err := events.Enqueue(ctx, tx, events.New(ctx, "juegos.porra.devolucion",
			map[string]any{"mercadoId": mc.ID.String(), "jornadaId": j.ID.String(), "por": actor(ctx)},
			events.Competition(cid.String()), events.ForPermission("directo.operar"))); err != nil {
			return err
		}
	}
	return events.Enqueue(ctx, tx, events.New(ctx, "porra.mercado",
		map[string]any{"mercadoId": mc.ID.String(), "estado": "liquidado"},
		events.Competition(cid.String()), events.Audience(events.Public)))
}
