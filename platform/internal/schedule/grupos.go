package schedule

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/auth"
	"github.com/jaivial/grweb/platform/pkg/db"
	"github.com/jaivial/grweb/platform/pkg/events"
	"github.com/jaivial/grweb/platform/pkg/problem"
)

// Grupo is a group of a session: the weight classes per sex it takes (Instagram schedule «Grupo 3 · Hombres −105,
// −120»). Its athletes are assigned automatically by AEP level (the session's), sex and weight class.
type Grupo struct {
	ID        uuid.UUID   `json:"id"`
	Numero    int         `json:"numero" doc:"Número del grupo en el evento (orden de sesiones y de grupos)"`
	Orden     int         `json:"orden" doc:"Posición dentro de la sesión"`
	Femenino  []string    `json:"femenino" doc:"Categorías de peso femeninas del grupo («-69»)"`
	Masculino []string    `json:"masculino" doc:"Categorías de peso masculinas del grupo"`
	Nota      string      `json:"nota" doc:"Texto libre tras las categorías («reparto pendiente de confirmar»)"`
	Atletas   []uuid.UUID `json:"atletas" doc:"Atletas asignados al grupo, en orden de lote"`
}

type grupoIn struct {
	Femenino  []string `json:"femenino,omitempty" maxItems:"12" doc:"Categorías femeninas («-52», «+84»)"`
	Masculino []string `json:"masculino,omitempty" maxItems:"12" doc:"Categorías masculinas («-105», «+120»)"`
	Nota      string   `json:"nota,omitempty" maxLength:"120"`
}

// AsignacionGrupos is the result of an automatic assignment.
type AsignacionGrupos struct {
	Movidos  int `json:"movidos" doc:"Atletas colocados o movidos a su grupo"`
	Quitados int `json:"quitados" doc:"Atletas que estaban en un grupo que ya no les corresponde (quedan sin sesión)"`
}

// normCat: «−74 kg», «-74», « -74kg » → «-74» (athletes and groups may write the class differently).
func normCat(c string) string {
	c = strings.ToLower(strings.TrimSpace(c))
	c = strings.NewReplacer("−", "-", "–", "-", "kg", "", " ", "").Replace(c)
	return c
}

func limpiarCats(cs []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, c := range cs {
		n := normCat(c)
		if n == "" {
			continue
		}
		if catKey(n) == 999 {
			return nil, problem.Unprocessable("CATEGORIA_INVALIDA", "«"+c+"» no es una categoría de peso (usa -74, +120…).")
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		switch ka, kb := catKey(a), catKey(b); {
		case ka < kb:
			return -1
		case ka > kb:
			return 1
		}
		return 0
	})
	return out, nil
}

// loadGrupos returns the groups by session (in order) and the group of each placed athlete.
func loadGrupos(ctx context.Context, q querier, cid uuid.UUID) (map[uuid.UUID][]Grupo, map[uuid.UUID]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT id, sesion_id, orden, categorias_f, categorias_m, nota FROM grupos WHERE competition_id = $1 ORDER BY sesion_id, orden, created_at`, cid)
	if err != nil {
		return nil, nil, err
	}
	out := map[uuid.UUID][]Grupo{}
	for rows.Next() {
		var g Grupo
		var sid uuid.UUID
		if err := rows.Scan(&g.ID, &sid, &g.Orden, &g.Femenino, &g.Masculino, &g.Nota); err != nil {
			rows.Close()
			return nil, nil, err
		}
		g.Atletas = []uuid.UUID{}
		out[sid] = append(out[sid], g)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = q.Query(ctx, `SELECT atleta_id, grupo_id FROM sesion_atletas WHERE competition_id = $1 AND grupo_id IS NOT NULL ORDER BY orden`, cid)
	if err != nil {
		return nil, nil, err
	}
	de := map[uuid.UUID]uuid.UUID{}
	for rows.Next() {
		var a, g uuid.UUID
		if err := rows.Scan(&a, &g); err != nil {
			rows.Close()
			return nil, nil, err
		}
		de[a] = g
	}
	return out, de, rows.Err()
}

// conGrupos fills the groups of the draft sessions and numbers sessions and groups in the event order.
func conGrupos(ses []Sesion, gs map[uuid.UUID][]Grupo, de map[uuid.UUID]uuid.UUID) {
	n := 0
	for i := range ses {
		ses[i].Numero = i + 1
		ses[i].Grupos = []Grupo{}
		for _, g := range gs[ses[i].ID] {
			n++
			g.Numero = n
			for _, a := range ses[i].Atletas {
				if de[a.ID] == g.ID {
					g.Atletas = append(g.Atletas, a.ID)
				}
			}
			ses[i].Grupos = append(ses[i].Grupos, g)
		}
	}
}

// asignarGrupos places every confirmed athlete in the group of their AEP level, sex and weight class. Athletes that
// were in a group that no longer fits them are left without session; athletes placed by hand outside groups stay.
func asignarGrupos(ctx context.Context, tx pgx.Tx, cid uuid.UUID, ats []atleta) (AsignacionGrupos, error) {
	var res AsignacionGrupos
	type destino struct{ grupo, sesion uuid.UUID }
	rows, err := tx.Query(ctx, `SELECT g.id, g.sesion_id, s.prueba, g.categorias_f, g.categorias_m FROM grupos g JOIN sesiones s ON s.id = g.sesion_id
		WHERE g.competition_id = $1 ORDER BY s.dia, s.inicio, g.orden`, cid)
	if err != nil {
		return res, err
	}
	// A class may be split over several groups («Grupos 11 y 12 · Hombres -93»): key → its groups in event order.
	donde := map[string][]destino{}
	for rows.Next() {
		var g, sid uuid.UUID
		var prueba string
		var f, m []string
		if err := rows.Scan(&g, &sid, &prueba, &f, &m); err != nil {
			rows.Close()
			return res, err
		}
		for sexo, cs := range map[string][]string{"F": f, "M": m} {
			for _, c := range cs {
				k := prueba + "|" + sexo + "|" + normCat(c)
				if prueba != "" {
					donde[k] = append(donde[k], destino{g, sid})
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return res, err
	}
	rows, err = tx.Query(ctx, `SELECT atleta_id, sesion_id, grupo_id FROM sesion_atletas WHERE competition_id = $1`, cid)
	if err != nil {
		return res, err
	}
	type pos struct {
		sesion uuid.UUID
		grupo  *uuid.UUID
	}
	ahora := map[uuid.UUID]pos{}
	for rows.Next() {
		var a uuid.UUID
		var p pos
		if err := rows.Scan(&a, &p.sesion, &p.grupo); err != nil {
			rows.Close()
			return res, err
		}
		ahora[a] = p
	}
	if err := rows.Err(); err != nil {
		return res, err
	}
	// Athletes of a split class are shared out in equal consecutive blocks by expected total (lowest first), so the
	// result is the same on every run.
	porClave := map[string][]atleta{}
	for _, a := range ats {
		k := a.Prueba + "|" + a.Sexo + "|" + normCat(a.Categoria)
		if len(donde[k]) > 1 {
			porClave[k] = append(porClave[k], a)
		}
	}
	reparto := map[uuid.UUID]destino{}
	for k, as := range porClave {
		slices.SortStableFunc(as, func(x, y atleta) int {
			tx, ty := -1.0, -1.0
			if x.TotalPrevisto != nil {
				tx = *x.TotalPrevisto
			}
			if y.TotalPrevisto != nil {
				ty = *y.TotalPrevisto
			}
			if tx != ty {
				if tx < ty {
					return -1
				}
				return 1
			}
			return strings.Compare(x.ID.String(), y.ID.String())
		})
		ds := donde[k]
		bloque := (len(as) + len(ds) - 1) / len(ds)
		for i, a := range as {
			reparto[a.ID] = ds[min(i/bloque, len(ds)-1)]
		}
	}
	for i, a := range ats {
		ds := donde[a.Prueba+"|"+a.Sexo+"|"+normCat(a.Categoria)]
		ok := len(ds) > 0
		var d destino
		if ok {
			d = ds[0]
			if r, partido := reparto[a.ID]; partido {
				d = r
			}
		}
		p, estaba := ahora[a.ID]
		switch {
		case ok && estaba && p.sesion == d.sesion && p.grupo != nil && *p.grupo == d.grupo:
			continue
		case ok:
			if _, err := tx.Exec(ctx, `DELETE FROM sesion_atletas WHERE competition_id = $1 AND atleta_id = $2`, cid, a.ID); err != nil {
				return res, err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO sesion_atletas (sesion_id, competition_id, atleta_id, orden, grupo_id) VALUES ($1,$2,$3,$4,$5)`,
				d.sesion, cid, a.ID, 100000+i, d.grupo); err != nil {
				return res, err
			}
			res.Movidos++
		case estaba && p.grupo != nil:
			if _, err := tx.Exec(ctx, `DELETE FROM sesion_atletas WHERE competition_id = $1 AND atleta_id = $2`, cid, a.ID); err != nil {
				return res, err
			}
			res.Quitados++
		}
	}
	// Lots: group by group (in group order), then the ones outside groups, keeping the previous order inside each.
	_, err = tx.Exec(ctx, `UPDATE sesion_atletas fa SET orden = x.n FROM (
		SELECT sa.sesion_id, sa.atleta_id, row_number() OVER (PARTITION BY sa.sesion_id ORDER BY g.orden NULLS LAST, sa.orden) AS n
		FROM sesion_atletas sa LEFT JOIN grupos g ON g.id = sa.grupo_id WHERE sa.competition_id = $1) x
		WHERE fa.sesion_id = x.sesion_id AND fa.atleta_id = x.atleta_id AND fa.orden <> x.n`, cid)
	return res, err
}

// validarGrupo checks the group has classes and its session an AEP level. A class may be in several groups of the
// same level: its athletes are then split between them (Grupos 11 y 12 · Hombres -93).
func validarGrupo(ctx context.Context, tx pgx.Tx, cid, sesion uuid.UUID, f, m []string) error {
	if len(f)+len(m) == 0 {
		return problem.Unprocessable("GRUPO_SIN_CATEGORIAS", "Elige al menos una categoría de peso para el grupo.")
	}
	var prueba string
	if err := tx.QueryRow(ctx, `SELECT prueba FROM sesiones WHERE competition_id = $1 AND id = $2`, cid, sesion).Scan(&prueba); err != nil {
		if db.IsNoRows(err) {
			return problem.NotFound("Esa sesión ya no existe.")
		}
		return err
	}
	if prueba == "" {
		return problem.Unprocessable("SESION_SIN_NIVEL", "Pon primero el nivel de la sesión (AEP-2 o AEP-3): los atletas se asignan por nivel, sexo y categoría.")
	}
	return nil
}

// AsignacionAtleta is the result of placing one athlete in the planned schedule: the session and group their AEP
// level, sex and weight class give them. Asignado is false when no group of the draft has their class (they stay
// without a session, as any other athlete whose category is not planned).
type AsignacionAtleta struct {
	Asignado bool   `json:"asignado"`
	Sesion   string `json:"sesion,omitempty" doc:"«Masculino −93 kg» (título de la sesión)"`
	Nivel    string `json:"nivel,omitempty" doc:"«AEP-2»"`
	Grupo    string `json:"grupo,omitempty" doc:"«Sesión 1 · Grupo 2»"`
}

// asignarNuevo places one athlete confirmed after the draft was planned (an alta approved later) in the group of their
// AEP level, sex and weight class, with the same rule as asignarGrupos. With the horarios already published it publishes
// the new version at once (so the web and the profile show the athlete without a manual step) and only the athletes
// whose schedule changed are told; an athlete without a group of their class stays without a session.
func (s *Svc) asignarNuevo(ctx context.Context, cid, atletaID uuid.UUID, publicar bool) (*AsignacionAtleta, error) {
	ats, err := s.confirmados(ctx, cid)
	if err != nil {
		return nil, err
	}
	var nuevo *atleta
	for i := range ats {
		if ats[i].ID == atletaID {
			nuevo = &ats[i]
		}
	}
	if nuevo == nil {
		return &AsignacionAtleta{}, nil // no está confirmado (o ya no existe): nada que asignar
	}
	ok, err := hayGrupoPara(ctx, s.a.DB, cid, *nuevo)
	if err != nil {
		return nil, err
	}
	if !ok {
		return &AsignacionAtleta{}, nil // ningún grupo del borrador tiene su nivel, sexo y categoría: sin sesión, y el borrador no se toca
	}
	if _, err := s.change(ctx, cid, "", "asignó a un atleta nuevo a su grupo", func(tx pgx.Tx) error {
		_, err := asignarGrupos(ctx, tx, cid, []atleta{*nuevo})
		return err
	}); err != nil {
		return nil, err
	}
	// Where it landed, as the planner shows it (session and group numbered in event order).
	b, err := s.borrador(ctx, cid)
	if err != nil {
		return nil, err
	}
	out := &AsignacionAtleta{}
	for _, f := range b.Sesiones {
		for _, a := range f.Atletas {
			if a.ID != atletaID || a.Baja {
				continue
			}
			out.Asignado, out.Sesion, out.Nivel = true, f.Titulo, nombrePrueba(f.Prueba)
			out.Grupo = fmt.Sprintf("Sesión %d", f.Numero)
			for _, g := range f.Grupos {
				if slices.Contains(g.Atletas, atletaID) {
					out.Grupo += fmt.Sprintf(" · Grupo %d", g.Numero)
				}
			}
			if !publicar {
				return out, nil
			}
			// The athlete is already placed: a publication that cannot go out now (conflicts, another publication in
			// progress) is logged and the next publication takes them, it is not a failure of the alta.
			if err := s.publicarAuto(ctx, cid); err != nil {
				s.a.Log.Warn("schedule_publicacion_automatica_fallida", "competition_id", cid, "atleta_id", atletaID, "err", err)
			}
			return out, nil
		}
	}
	return out, nil
}

// hayGrupoPara: some group of the draft takes the AEP level, sex and weight class of the athlete (the rule of
// asignarGrupos). Without one it stays without a session and the draft is left as it is.
func hayGrupoPara(ctx context.Context, q querier, cid uuid.UUID, a atleta) (bool, error) {
	if a.Prueba == "" {
		return false, nil
	}
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM grupos g JOIN sesiones s ON s.id = g.sesion_id
		WHERE g.competition_id = $1 AND s.prueba = $2 AND (CASE WHEN $3 = 'F' THEN $4 = ANY(g.categorias_f) ELSE $4 = ANY(g.categorias_m) END))`,
		cid, a.Prueba, a.Sexo, normCat(a.Categoria)).Scan(&ok)
	return ok, err
}

// publicarAuto publishes the draft after an automatic assignment (an alta approved when the horarios were already
// planned), so the athlete appears on the web without anyone pressing «Publicar». Only with a published version shown
// on the web: before the first publication the times are a draft and the team publishes it. The notices are decided
// per athlete by athletes (only those whose schedule changed since their last notice get one), so publishing again
// does not repeat the notices of everybody else.
func (s *Svc) publicarAuto(ctx context.Context, cid uuid.UUID) error {
	var publicado bool
	if err := s.a.DB.QueryRow(ctx, `SELECT COALESCE((SELECT publicado FROM config WHERE competition_id = $1), false)`, cid).Scan(&publicado); err != nil {
		return err
	}
	if !publicado {
		return nil
	}
	visible, err := webVisible(ctx, s.a.DB, cid)
	if err != nil {
		return err
	}
	if !visible {
		return nil // «Publicar horarios» está apagado: no se publica por detrás
	}
	p, err := s.publicar(ctx, cid, "", "", true, false, true)
	if enCurso(err) { // otra publicación (otra alta) se ha cruzado: esta se reintenta con el borrador nuevo
		p, err = s.publicar(ctx, cid, "", "", true, false, true)
	}
	switch {
	case errors.Is(err, errAutoSinCambios):
		return nil
	case errors.Is(err, errAutoBloqueada):
		s.a.Log.Warn("schedule_publicacion_automatica_pendiente", "competition_id", cid, "motivo", "conflictos bloqueantes en el borrador")
		return nil
	case err != nil:
		return err
	}
	s.a.Log.Info("schedule_publicacion_automatica", "competition_id", cid, "version", p.Version, "avisos", p.Avisos)
	return nil
}

// enCurso: another publication started while this one was being prepared (two altas approved at the same time).
func enCurso(err error) bool {
	var pe *problem.Error
	return errors.As(err, &pe) && pe.Code == "PUBLICACION_EN_CURSO"
}

// cambioGrupos runs a group mutation plus the automatic assignment in one draft change, and streams
// «horarios.grupos» (SSE of the back office) with the result.
func (s *Svc) cambioGrupos(ctx context.Context, cid uuid.UUID, ifm, accion string, fn func(tx pgx.Tx) error) error {
	ats, err := s.confirmados(ctx, cid)
	if err != nil {
		return err
	}
	var res AsignacionGrupos
	_, err = s.change(ctx, cid, ifm, accion, func(tx pgx.Tx) error {
		if fn != nil {
			if err := fn(tx); err != nil {
				return err
			}
		}
		if res, err = asignarGrupos(ctx, tx, cid, ats); err != nil {
			return err
		}
		return events.Enqueue(ctx, tx, events.New(ctx, "horarios.grupos", map[string]any{"accion": accion, "movidos": res.Movidos, "quitados": res.Quitados},
			events.Competition(cid.String()), events.ForPermission("horarios.publicar")))
	}, func() string {
		if res.Movidos+res.Quitados == 0 {
			return accion
		}
		return fmt.Sprintf("%s (%d atletas asignados, %d sin grupo)", accion, res.Movidos, res.Quitados)
	})
	if err == nil {
		s.a.Log.Info("schedule_grupos", "competition_id", cid, "accion", accion, "movidos", res.Movidos, "quitados", res.Quitados)
	}
	return err
}

// mismosGrupos: the sessions present in both versions have the same groups (classes and notes). A change of groups
// alone (e.g. a note) must still be publishable.
func mismosGrupos(a, b Snapshot) bool {
	antes := map[uuid.UUID][]SnapGrupo{}
	for _, d := range a.Dias {
		for _, f := range d.Sesiones {
			antes[f.ID] = f.Grupos
		}
	}
	for _, d := range b.Dias {
		for _, f := range d.Sesiones {
			g, ok := antes[f.ID]
			if !ok {
				continue
			}
			if !slices.EqualFunc(g, f.Grupos, func(x, y SnapGrupo) bool {
				return x.Nota == y.Nota && slices.Equal(x.Femenino, y.Femenino) && slices.Equal(x.Masculino, y.Masculino)
			}) {
				return false
			}
		}
	}
	return true
}

func (s *Svc) registerGrupos() {
	api := s.a.API
	type crearIn struct {
		CID     uuid.UUID `path:"cid"`
		ID      uuid.UUID `path:"id"`
		IfMatch string    `header:"If-Match"`
		Body    grupoIn
	}
	huma.Register(api, huma.Operation{OperationID: "horarios-grupo-crear", Method: http.MethodPost, Path: base + "/sesiones/{id}/grupos", Summary: "Añadir un grupo a una sesión (categorías por sexo) y asignar sus atletas automáticamente", Tags: tagAdmin, Security: bearer},
		func(ctx context.Context, in *crearIn) (*borradorOut, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "horarios.publicar"); err != nil {
				return nil, err
			}
			f, err := limpiarCats(in.Body.Femenino)
			if err != nil {
				return nil, err
			}
			m, err := limpiarCats(in.Body.Masculino)
			if err != nil {
				return nil, err
			}
			err = s.cambioGrupos(ctx, in.CID, in.IfMatch, "creó un grupo", func(tx pgx.Tx) error {
				if err := validarGrupo(ctx, tx, in.CID, in.ID, f, m); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `INSERT INTO grupos (id, competition_id, sesion_id, orden, categorias_f, categorias_m, nota)
					VALUES ($1, $2, $3, (SELECT COALESCE(max(orden), 0) + 1 FROM grupos WHERE sesion_id = $3), $4, $5, $6)`,
					newID(), in.CID, in.ID, f, m, strings.TrimSpace(in.Body.Nota))
				return err
			})
			if err != nil {
				return nil, err
			}
			return s.out(ctx, in.CID)
		})

	type editarIn struct {
		CID     uuid.UUID `path:"cid"`
		GID     uuid.UUID `path:"gid"`
		IfMatch string    `header:"If-Match"`
		Body    grupoIn
	}
	huma.Register(api, huma.Operation{OperationID: "horarios-grupo-editar", Method: http.MethodPut, Path: base + "/grupos/{gid}", Summary: "Cambiar las categorías o la nota de un grupo y reasignar los atletas", Tags: tagAdmin, Security: bearer},
		func(ctx context.Context, in *editarIn) (*borradorOut, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "horarios.publicar"); err != nil {
				return nil, err
			}
			f, err := limpiarCats(in.Body.Femenino)
			if err != nil {
				return nil, err
			}
			m, err := limpiarCats(in.Body.Masculino)
			if err != nil {
				return nil, err
			}
			err = s.cambioGrupos(ctx, in.CID, in.IfMatch, "editó un grupo", func(tx pgx.Tx) error {
				var sid uuid.UUID
				if err := tx.QueryRow(ctx, `SELECT sesion_id FROM grupos WHERE competition_id = $1 AND id = $2`, in.CID, in.GID).Scan(&sid); err != nil {
					if db.IsNoRows(err) {
						return problem.NotFound("Ese grupo ya no existe.")
					}
					return err
				}
				if err := validarGrupo(ctx, tx, in.CID, sid, f, m); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `UPDATE grupos SET categorias_f = $3, categorias_m = $4, nota = $5, updated_at = now() WHERE competition_id = $1 AND id = $2`,
					in.CID, in.GID, f, m, strings.TrimSpace(in.Body.Nota))
				return err
			})
			if err != nil {
				return nil, err
			}
			return s.out(ctx, in.CID)
		})

	type borrarIn struct {
		CID     uuid.UUID `path:"cid"`
		GID     uuid.UUID `path:"gid"`
		IfMatch string    `header:"If-Match"`
	}
	huma.Register(api, huma.Operation{OperationID: "horarios-grupo-borrar", Method: http.MethodDelete, Path: base + "/grupos/{gid}", Summary: "Borrar un grupo (sus atletas quedan sin sesión)", Tags: tagAdmin, Security: bearer},
		func(ctx context.Context, in *borrarIn) (*borradorOut, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "horarios.publicar"); err != nil {
				return nil, err
			}
			err := s.cambioGrupos(ctx, in.CID, in.IfMatch, "borró un grupo", func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `DELETE FROM sesion_atletas WHERE competition_id = $1 AND grupo_id = $2`, in.CID, in.GID); err != nil {
					return err
				}
				tag, err := tx.Exec(ctx, `DELETE FROM grupos WHERE competition_id = $1 AND id = $2`, in.CID, in.GID)
				if err == nil && tag.RowsAffected() == 0 {
					return problem.NotFound("Ese grupo ya no existe.")
				}
				return err
			})
			if err != nil {
				return nil, err
			}
			return s.out(ctx, in.CID)
		})

	type asignarIn struct {
		CID     uuid.UUID `path:"cid"`
		IfMatch string    `header:"If-Match"`
	}
	huma.Register(api, huma.Operation{OperationID: "horarios-grupos-asignar", Method: http.MethodPost, Path: base + "/grupos/asignar", Summary: "Volver a asignar automáticamente todos los atletas confirmados a su grupo (nivel AEP, sexo y categoría)", Tags: tagAdmin, Security: bearer},
		func(ctx context.Context, in *asignarIn) (*borradorOut, error) {
			if _, err := auth.Require(ctx, in.CID.String(), "horarios.publicar"); err != nil {
				return nil, err
			}
			if err := s.cambioGrupos(ctx, in.CID, in.IfMatch, "asignó los atletas a sus grupos", nil); err != nil {
				return nil, err
			}
			return s.out(ctx, in.CID)
		})
}
