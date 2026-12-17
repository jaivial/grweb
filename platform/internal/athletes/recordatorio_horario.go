package athletes

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/db"
)

// recordatoriosHorario emails every confirmed athlete with an email its schedule 24 h and 12 h before its start
// (template «horario-recordatorio»). Runs every minute. Each reminder goes once per athlete and start time; a late
// one still goes while it is in its window (24 h: 12–24 h before; 12 h: 15 min–12 h before), and the 12 h one is
// skipped when the 24 h one went less than 6 h ago.
func (s *Svc) recordatoriosHorario(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if err := s.enviarRecordatorios(ctx); err != nil && ctx.Err() == nil {
			s.a.Log.Warn("recordatorios de horario", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Svc) enviarRecordatorios(ctx context.Context) error {
	rows, err := s.a.DB.Query(ctx, `SELECT a.id, a.competition_id, a.nombre, a.nombre || ' ' || a.apellidos, a.email::text, a.hora_inicio, COALESCE(a.pesaje_inicio, a.hora_inicio), COALESCE(a.pesaje_fin, a.hora_inicio),
		COALESCE(a.lote, 0), a.sesion, a.sesion_nivel, a.sesion_grupo, w.horas
		FROM atletas a
		CROSS JOIN (VALUES (24, interval '12 hours', interval '24 hours'), (12, interval '15 minutes', interval '12 hours')) AS w(horas, desde, hasta)
		WHERE a.estado = 'confirmado' AND a.email IS NOT NULL AND a.email::text <> '' AND a.hora_inicio IS NOT NULL
		AND a.hora_inicio > now() + w.desde AND a.hora_inicio <= now() + w.hasta
		AND NOT EXISTS (SELECT 1 FROM avisos_recordatorio x WHERE x.atleta_id = a.id AND x.hora_inicio = a.hora_inicio AND x.horas = w.horas)
		AND NOT (w.horas = 12 AND EXISTS (SELECT 1 FROM avisos_recordatorio x WHERE x.atleta_id = a.id AND x.hora_inicio = a.hora_inicio AND x.horas = 24 AND x.created_at > now() - interval '6 hours'))
		LIMIT 500`)
	if err != nil {
		return err
	}
	type rec struct {
		id, cid                uuid.UUID
		nombre, completo, mail string
		inicio, pesIni, pesFin time.Time
		lote, horas            int
		sesion, nivel, grupo   string
	}
	var list []rec
	for rows.Next() {
		var x rec
		if err := rows.Scan(&x.id, &x.cid, &x.nombre, &x.completo, &x.mail, &x.inicio, &x.pesIni, &x.pesFin, &x.lote, &x.sesion, &x.nivel, &x.grupo, &x.horas); err != nil {
			rows.Close()
			return err
		}
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	locs := map[uuid.UUID]*time.Location{}
	for _, x := range list {
		loc, ok := locs[x.cid]
		if !ok {
			loc = madrid
			if c, err := s.comps.ByID(ctx, x.cid); err == nil && c.ZonaHoraria != "" {
				if l, err := time.LoadLocation(c.ZonaHoraria); err == nil {
					loc = l
				}
			}
			locs[x.cid] = loc
		}
		hm := func(t time.Time) string { return t.In(loc).Format("15:04") }
		ini := x.inicio.In(loc)
		vars := map[string]string{"nombre": x.nombre, "atleta": x.completo, "dia": strings.ToLower(diasSemana[ini.Weekday()]) + " " + ini.Format("2/1"),
			"hora": hm(x.inicio), "lote": fmt.Sprint(x.lote), "pesaje": hm(x.pesIni) + "–" + hm(x.pesFin), "sesion": x.sesion, "nivel": x.nivel, "grupo": x.grupo,
			"cuando": cuandoRelativo(time.Now().In(loc), ini), "enlace": s.webURL + "/area-atleta", "horarios": s.webURL + "/horarios"}
		err := db.Tx(ctx, s.a.DB, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `INSERT INTO avisos_recordatorio (atleta_id, hora_inicio, horas) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, x.id, x.inicio, x.horas)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			return email(ctx, tx, x.cid, x.mail, "horario-recordatorio", vars)
		})
		if err != nil {
			return err
		}
		s.a.Log.Info("athletes_recordatorio_horario_encolado", "competition_id", x.cid, "atleta_id", x.id, "horas", x.horas, "inicio", x.inicio)
	}
	return nil
}

// cuandoRelativo: «hoy», «mañana» or «el sábado» (start day seen from now, both in the competition's zone).
func cuandoRelativo(ahora, ini time.Time) string {
	d := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
	switch int(d(ini).Sub(d(ahora)).Hours() / 24) {
	case 0:
		return "hoy"
	case 1:
		return "mañana"
	}
	return "el " + strings.ToLower(diasSemana[ini.Weekday()])
}
