package openlifter

// Sesiones oficiales de la AEP: las entradas de la mesa sin atleta de GR Cup (levantadores que solo están en el padrón
// AEP) se emparejan con su fila de las listas oficiales de pesaje (nombre exacto o, si no, la IA), se vinculan a su
// fila del padrón (vínculo «padron», no se revisan a mano) y el horario las coloca en su sesión oficial: la sesión
// publicada que empieza a la misma hora, con el orden oficial como lote.

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/db"
)

type oficial struct {
	ID        uuid.UUID
	Nivel     string
	Sesion    int
	Grupo     int
	Orden     int
	Nombre    string
	Club      string
	Categoria string
	Inicio    time.Time
}

// nivelesMesa: the AEP levels of a desk (its days, or its key).
func nivelesMesa(niv niveles, mesa string) []string {
	vistos := map[string]bool{}
	var out []string
	for _, n := range niv {
		if !vistos[n] {
			vistos[n] = true
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		if n := nivelMesa(mesa); n != "" {
			out = append(out, n)
		} else {
			out = []string{"aep2", "aep3"} // a desk with every level (one meet for the whole competition)
		}
	}
	return out
}

type consultaOficiales interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func oficialesDe(ctx context.Context, q consultaOficiales, cid uuid.UUID, nivs []string) ([]oficial, error) {
	rows, err := q.Query(ctx, `SELECT id, nivel, sesion, grupo, orden, nombre, club, categoria, inicio FROM sesiones_oficiales
		WHERE competition_id = $1 AND nivel = ANY($2) ORDER BY nivel, orden`, cid, nivs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (oficial, error) {
		var o oficial
		err := r.Scan(&o.ID, &o.Nivel, &o.Sesion, &o.Grupo, &o.Orden, &o.Nombre, &o.Club, &o.Categoria, &o.Inicio)
		return o, err
	})
}

// resolverOficiales finds the official row of every entry without a GR Cup athlete that has none yet, links it to its
// AEP roll row and marks it «padron». Best effort: the desk keeps working if any step fails.
func (s *Svc) resolverOficiales(ctx context.Context, cid uuid.UUID, mesa string, filas []*fila, niv niveles) {
	nivs := nivelesMesa(niv, mesa)
	if len(nivs) == 0 {
		return
	}
	ofs, err := oficialesDe(ctx, s.a.DB, cid, nivs)
	if err != nil || len(ofs) == 0 {
		if err != nil {
			s.a.Log.Warn("sesiones oficiales", "err", err)
		}
		return
	}
	hechas := map[int]bool{}
	rows, err := s.a.DB.Query(ctx, `SELECT entry_id FROM entradas_oficiales WHERE competition_id = $1 AND mesa = $2
		AND (oficial_id IS NOT NULL OR created_at > now() - interval '1 hour')`, cid, mesa)
	if err != nil {
		s.a.Log.Warn("entradas oficiales", "err", err)
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int32])
	if err != nil {
		return
	}
	for _, id := range ids {
		hechas[int(id)] = true
	}
	porClave := map[string][]int{}
	for i, o := range ofs {
		porClave[clave(o.Nombre)] = append(porClave[clave(o.Nombre)], i)
	}
	for _, f := range filas {
		if f.AtletaID != nil || f.Vinculo == "ignorado" || f.Vinculo == "confirmado" || f.Datos.Name == "" || hechas[f.EntryID] {
			continue
		}
		var elegido *oficial
		metodo, conf := "", float32(0)
		if xs := porClave[clave(f.Datos.Name)]; len(xs) == 1 {
			elegido, metodo, conf = &ofs[xs[0]], "nombre", 1
		} else {
			elegido, conf = s.oficialPorIA(ctx, f.Datos, ofs)
			if elegido != nil {
				metodo = "ia"
			}
		}
		var oid *uuid.UUID
		if elegido != nil {
			oid = &elegido.ID
		}
		if _, err := s.a.DB.Exec(ctx, `INSERT INTO entradas_oficiales (competition_id, mesa, entry_id, nombre, oficial_id, metodo, confianza) VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (competition_id, mesa, entry_id) DO UPDATE SET nombre = $4, oficial_id = $5, metodo = $6, confianza = $7, created_at = now()`,
			cid, mesa, f.EntryID, f.Datos.Name, oid, metodo, conf); err != nil {
			s.a.Log.Warn("entrada oficial", "err", err)
			continue
		}
		s.a.Log.Info("openlifter.entrada_oficial", "mesa", mesa, "entry", f.EntryID, "nombre", f.Datos.Name, "metodo", metodo, "encontrada", elegido != nil)
		if elegido != nil {
			s.vincularPadron(ctx, cid, mesa, f, *elegido)
		}
	}
}

// oficialPorIA asks the AI which of the 5 closest official rows (by name) is the entry; nil below 0.8.
func (s *Svc) oficialPorIA(ctx context.Context, e Entrada, ofs []oficial) (*oficial, float32) {
	toks := tokens(e.Name)
	type cand struct {
		i     int
		score float64
	}
	cs := make([]cand, 0, len(ofs))
	for i, o := range ofs {
		sc, _ := simNombre(toks, tokens(o.Nombre))
		cs = append(cs, cand{i, sc})
	}
	sort.SliceStable(cs, func(a, b int) bool { return cs[a].score > cs[b].score })
	if len(cs) > 5 {
		cs = cs[:5]
	}
	type persona struct {
		ID        string `json:"id,omitempty"`
		Nombre    string `json:"nombre"`
		Apellidos string `json:"apellidos"`
		Sexo      string `json:"sexo"`
		Club      string `json:"club,omitempty"`
		Categoria string `json:"categoria,omitempty"`
		Nivel     string `json:"nivel,omitempty"`
	}
	body := struct {
		Solicitud  persona   `json:"solicitud"`
		Candidatos []persona `json:"candidatos"`
	}{Solicitud: persona{Nombre: e.Name, Sexo: sexoAEP(e.Sex), Club: e.Team, Categoria: e.IntendedWeightClassKg}}
	for _, c := range cs {
		o := ofs[c.i]
		// the official lists write «Apellidos Nombre»: the model gets it whole (it handles swapped order)
		body.Candidatos = append(body.Candidatos, persona{ID: o.ID.String(), Nombre: o.Nombre, Club: o.Club, Categoria: o.Categoria, Nivel: o.Nivel})
	}
	var r struct {
		Respuesta struct {
			CandidatoID *string `json:"candidato_id"`
			Confianza   float64 `json:"confianza"`
		} `json:"respuesta"`
	}
	if err := s.ai.Do(ctx, http.MethodPost, "/internal/ia/emparejar-padron", body, &r); err != nil {
		s.a.Log.Warn("ia sesión oficial", "entrada", e.Name, "err", err)
		return nil, 0
	}
	if r.Respuesta.CandidatoID == nil || r.Respuesta.Confianza < 0.8 {
		return nil, float32(r.Respuesta.Confianza)
	}
	for _, c := range cs {
		if ofs[c.i].ID.String() == *r.Respuesta.CandidatoID {
			return &ofs[c.i], float32(r.Respuesta.Confianza)
		}
	}
	return nil, 0
}

func sexoAEP(s string) string {
	if s == "F" || s == "Mx" {
		return "F"
	}
	return "M"
}

// vincularPadron links the entry to the AEP roll row of its official row (if the roll does not already point to it)
// and marks the entry «padron».
func (s *Svc) vincularPadron(ctx context.Context, cid uuid.UUID, mesa string, f *fila, o oficial) {
	pad, err := s.padron(ctx, cid, o.Nivel)
	if err != nil {
		s.a.Log.Warn("padrón para la sesión oficial", "err", err)
		return
	}
	k := clave(o.Nombre)
	var fila *lifterPadron
	for i := range pad {
		if pad[i].LifterID != nil && *pad[i].LifterID == f.EntryID {
			fila = &pad[i]
			break
		}
		if fila == nil && clave(pad[i].nombreCompleto()) == k {
			fila = &pad[i]
		}
	}
	if fila == nil {
		s.a.Log.Warn("sin fila del padrón para la sesión oficial", "entrada", f.Datos.Name, "oficial", o.Nombre)
		return
	}
	if fila.LifterID == nil || *fila.LifterID != f.EntryID {
		type e struct {
			ID      uuid.UUID `json:"id"`
			EntryID int       `json:"entryId"`
		}
		body := struct {
			Enlaces []e `json:"enlaces"`
		}{Enlaces: []e{{fila.ID, f.EntryID}}}
		var out map[string]any
		if err := s.athletes.Do(ctx, http.MethodPut, "/internal/competiciones/"+cid.String()+"/padron-aep/openlifter", body, &out); err != nil {
			s.a.Log.Warn("vincular padrón", "entrada", f.Datos.Name, "err", err)
			return
		}
	}
	motivo := "Padrón AEP · sesión oficial " + strconv.Itoa(o.Sesion) + " · grupo " + strconv.Itoa(o.Grupo)
	// under the desk's lock, so a sync running at the same time does not write its own link over this one
	if err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
		if err := bloquear(ctx, tx, cid, mesa); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE entradas SET vinculo = 'padron', motivo = $4, puntuacion = 1, updated_at = now()
			WHERE competition_id = $1 AND mesa = $2 AND entry_id = $3 AND atleta_id IS NULL AND vinculo IN ('sin_coincidencia', 'sugerido', 'padron')`,
			cid, mesa, f.EntryID, motivo)
		return err
	}); err != nil {
		s.a.Log.Warn("vínculo padrón", "err", err)
		return
	}
	f.Vinculo, f.Motivo = "padron", motivo
}

// conOficiales adds the entries matched to an official row to the published session that starts at the same time
// (a synthetic id per official row, its official order as lot). The schedule is copied, never changed in place.
func (s *Svc) conOficiales(ctx context.Context, cid uuid.UUID, mesa string, links map[int]uuid.UUID, sn *horarioPublicado) (map[int]uuid.UUID, *horarioPublicado) {
	if sn == nil {
		return links, sn
	}
	rows, err := s.a.DB.Query(ctx, `SELECT e.entry_id, o.id, o.inicio, o.orden FROM entradas_oficiales e JOIN sesiones_oficiales o ON o.id = e.oficial_id
		WHERE e.competition_id = $1 AND e.mesa = $2`, cid, mesa)
	if err != nil {
		s.a.Log.Warn("entradas oficiales", "err", err)
		return links, sn
	}
	type x struct {
		entry  int
		id     uuid.UUID
		inicio time.Time
		orden  int
	}
	var xs []x
	for rows.Next() {
		var v x
		if err := rows.Scan(&v.entry, &v.id, &v.inicio, &v.orden); err != nil {
			rows.Close()
			return links, sn
		}
		xs = append(xs, v)
	}
	rows.Close()
	if len(xs) == 0 {
		return links, sn
	}
	l2 := make(map[int]uuid.UUID, len(links)+len(xs))
	for k, v := range links {
		l2[k] = v
	}
	c := *sn
	c.Dias = append(c.Dias[:0:0], sn.Dias...)
	for i := range c.Dias {
		c.Dias[i].Sesiones = append(c.Dias[i].Sesiones[:0:0], sn.Dias[i].Sesiones...)
		for j := range c.Dias[i].Sesiones {
			ses := &c.Dias[i].Sesiones[j]
			ses.Atletas = append(ses.Atletas[:0:0], sn.Dias[i].Sesiones[j].Atletas...)
			for _, v := range xs {
				if _, ya := l2[v.entry]; ya || !ses.Inicio.Equal(v.inicio) {
					continue
				}
				l2[v.entry] = v.id
				ses.Atletas = append(ses.Atletas, struct {
					ID   uuid.UUID `json:"id"`
					Lote int       `json:"lote"`
				}{v.id, v.orden})
			}
		}
	}
	return l2, &c
}

// trabajadorOficiales resolves, every minute, the entries without athlete of every prepared meet.
func (s *Svc) trabajadorOficiales(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		rows, err := s.a.DB.Query(ctx, `SELECT m.competition_id, m.mesa, m.niveles FROM meets m
			WHERE EXISTS (SELECT 1 FROM sesiones_oficiales o WHERE o.competition_id = m.competition_id)`)
		if err == nil {
			type mt struct {
				cid  uuid.UUID
				mesa string
				raw  map[string]string
			}
			var ms []mt
			for rows.Next() {
				var m mt
				if rows.Scan(&m.cid, &m.mesa, &m.raw) == nil {
					ms = append(ms, m)
				}
			}
			rows.Close()
			for _, m := range ms {
				if filas, err := cargar(ctx, s.a.DB, m.cid, m.mesa); err == nil {
					s.resolverOficiales(ctx, m.cid, m.mesa, filas, leerNiveles(m.raw))
				}
			}
		} else if ctx.Err() == nil {
			s.a.Log.Warn("sesiones oficiales", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// grupoOficial: where the official weigh-in list puts an entry. Grupo is the group inside its session (1, 2…),
// Global the group in the whole list (session 1 group 1 = 1, session 1 group 2 = 2…, the «Ord.» hundreds of the AEP
// list) and Orden its official order («Ord.», 910).
type grupoOficial struct {
	Grupo, Global, Orden int
	Categoria            string // weight class of the list («105», «120+»)
}

// gruposOficiales: the official group of each desk entry, by its name among the official rows of the desk's levels
// (an entry matched by hand or by the AI uses its stored official row). Each group is a flight.
func (s *Svc) gruposOficiales(ctx context.Context, cid uuid.UUID, mesa string, niv niveles, nombres map[int]string) map[int]grupoOficial {
	return gruposOficialesCon(ctx, s.a.DB, cid, mesa, niv, nombres)
}

func gruposOficialesCon(ctx context.Context, q consultaOficiales, cid uuid.UUID, mesa string, niv niveles, nombres map[int]string) map[int]grupoOficial {
	out := map[int]grupoOficial{}
	nivs := nivelesMesa(niv, mesa)
	if len(nivs) == 0 {
		return out
	}
	ofs, err := oficialesDe(ctx, q, cid, nivs)
	if err != nil || len(ofs) == 0 {
		return out
	}
	global := globalesOficiales(ofs)
	porClave := map[string][]grupoOficial{}
	porID := map[uuid.UUID]grupoOficial{}
	for _, o := range ofs {
		g := grupoOficial{Grupo: o.Grupo, Global: global[[2]int{o.Sesion, o.Grupo}], Orden: o.Orden, Categoria: o.Categoria}
		porClave[clave(o.Nombre)] = append(porClave[clave(o.Nombre)], g)
		porID[o.ID] = g
	}
	for id, n := range nombres {
		if gs := porClave[clave(n)]; len(gs) == 1 {
			out[id] = gs[0]
		}
	}
	rows, err := q.Query(ctx, `SELECT entry_id, oficial_id FROM entradas_oficiales WHERE competition_id = $1 AND mesa = $2 AND oficial_id IS NOT NULL`, cid, mesa)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var oid uuid.UUID
		if rows.Scan(&id, &oid) != nil {
			continue
		}
		if g, ok := porID[oid]; ok {
			out[id] = g
		}
	}
	return out
}

// globalesOficiales numbers the official groups of the list in order (by start, session and group): 1, 2…
func globalesOficiales(ofs []oficial) map[[2]int]int {
	type g struct {
		inicio        time.Time
		sesion, grupo int
	}
	vistos := map[[2]int]bool{}
	var gs []g
	for _, o := range ofs {
		k := [2]int{o.Sesion, o.Grupo}
		if !vistos[k] {
			vistos[k] = true
			gs = append(gs, g{o.Inicio, o.Sesion, o.Grupo})
		}
	}
	sort.Slice(gs, func(i, j int) bool {
		if !gs[i].inicio.Equal(gs[j].inicio) {
			return gs[i].inicio.Before(gs[j].inicio)
		}
		if gs[i].sesion != gs[j].sesion {
			return gs[i].sesion < gs[j].sesion
		}
		return gs[i].grupo < gs[j].grupo
	})
	out := map[[2]int]int{}
	for i, x := range gs {
		out[[2]int{x.sesion, x.grupo}] = i + 1
	}
	return out
}
