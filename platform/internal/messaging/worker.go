package messaging

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/crypto"
	"github.com/jaivial/grweb/platform/pkg/events"
)

const (
	maxIntentos  = 5
	pausaCanalWA = "WhatsApp en pausa: "
	pausaEmail   = "Email en pausa: "
)

type pendiente struct {
	id       uuid.UUID
	cid      uuid.UUID
	canal    string
	clave    string
	destino  string
	vars     map[string]string
	prueba   bool
	intentos int
	tecnico  string // technical detail of the last failure (mensaje_intentos), never a phone number
}

// worker sends due messages every 2 s and recovers messages left «enviando» by a pod that died.
func (s *Svc) worker(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	n := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if n++; n%30 == 0 {
			_, _ = s.a.DB.Exec(ctx, `UPDATE mensajes SET estado = 'reintentando', updated_at = now() WHERE estado = 'enviando' AND updated_at < now() - interval '2 minutes'`)
			_, _ = s.a.DB.Exec(ctx, `DELETE FROM envio_registro WHERE at < now() - interval '2 days'`)
		}
		if err := s.tick(ctx); err != nil && ctx.Err() == nil {
			s.a.Log.Warn("envío de emails", "err", err)
		}
	}
}

// tick claims ONE message at a time (a pod that dies leaves at most one «enviando», back in the queue after 2
// minutes) and sends up to 20 per tick. A message being sent finishes even if the pod is stopping.
func (s *Svc) tick(ctx context.Context) error {
	for range 20 {
		if ctx.Err() != nil {
			return nil
		}
		// Messages to the organisers' group go after the ones to people (the pace is shared); FIFO inside.
		var p pendiente
		err := s.a.DB.QueryRow(ctx, `UPDATE mensajes SET estado = 'enviando', intentos = intentos + 1, updated_at = now() WHERE id = (
			SELECT id FROM mensajes WHERE estado IN ('en_cola', 'reintentando') AND proximo_at <= now() ORDER BY (destino::text LIKE '%@g.us'), proximo_at, created_at LIMIT 1 FOR UPDATE SKIP LOCKED)
			RETURNING id, competition_id, canal, plantilla, destino::text, vars, prueba, intentos`).Scan(&p.id, &p.cid, &p.canal, &p.clave, &p.destino, &p.vars, &p.prueba, &p.intentos)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		s.procesar(context.WithoutCancel(ctx), p)
	}
	return nil
}

// fin updates a message, logs the try and tells the backoffice (no personal data in the admin event).
func (s *Svc) fin(ctx context.Context, p pendiente, estado, detalle string, extra func(tx pgx.Tx) error, sets string, args ...any) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		q := `UPDATE mensajes SET estado = $2, detalle = $3, updated_at = now()` + sets + ` WHERE id = $1`
		if _, err := tx.Exec(ctx, q, append([]any{p.id, estado, detalle}, args...)...); err != nil {
			return err
		}
		if err := s.anotarIntento(ctx, tx, p, estado, detalle); err != nil {
			return err
		}
		if extra != nil {
			if err := extra(tx); err != nil {
				return err
			}
		}
		return eventoCola(ctx, tx, p.cid, p.id, estado, p.clave)
	})
	if err != nil {
		s.a.Log.Error("actualizar mensaje", "id", p.id, "err", err)
	}
}

// anotarIntento keeps one try of a message in its log (Sistema › Cola de envío).
func (s *Svc) anotarIntento(ctx context.Context, tx pgx.Tx, p pendiente, estado, detalle string) error {
	_, err := tx.Exec(ctx, `INSERT INTO mensaje_intentos (mensaje_id, intento, estado, detalle, tecnico) VALUES ($1,$2,$3,$4,$5)`, p.id, p.intentos, estado, detalle, p.tecnico)
	return err
}

// eventoCola tells the backoffice that a message of the queue changed (state or turn): the outbox and «Cola de
// envío» reload it. No personal data.
func eventoCola(ctx context.Context, tx pgx.Tx, cid, id uuid.UUID, estado, plantilla string) error {
	if cid == uuid.Nil {
		return nil
	}
	return events.Enqueue(ctx, tx, events.New(ctx, "mensaje.estado", map[string]any{"id": id, "estado": estado, "plantilla": plantilla},
		events.Competition(cid.String()), events.ForPermission("campanas.enviar")))
}

// devolver puts a message back in the queue without spending an attempt. A pause after a real try (the number
// unlinked) is also logged.
func (s *Svc) devolver(ctx context.Context, p pendiente, en time.Duration, detalle string) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE mensajes SET estado = 'reintentando', intentos = intentos - 1, proximo_at = now() + $2::interval, detalle = $3, updated_at = now() WHERE id = $1`,
			p.id, fmt.Sprintf("%d seconds", int(en.Seconds())), detalle); err != nil {
			return err
		}
		if p.tecnico != "" {
			if err := s.anotarIntento(ctx, tx, p, "pausa", detalle); err != nil {
				return err
			}
		}
		return eventoCola(ctx, tx, p.cid, p.id, "reintentando", p.clave)
	})
	if err != nil {
		s.a.Log.Error("devolver mensaje a la cola", "id", p.id, "err", err)
	}
}

// reprogramarPausados reparte los mensajes que esperaban una pausa de canal, para que no despierten todos en el
// mismo segundo cuando el canal vuelve. El turno real (ritmo.go) sigue mandando: esto solo evita el herd y deja la
// cola legible. Los patrones son LIKE fijos del código, nunca datos de entrada. Devuelve cuántas filas movió.
func (s *Svc) reprogramarPausados(ctx context.Context, cid uuid.UUID, canal string, paso time.Duration, patrones ...string) int64 {
	if cid == uuid.Nil || len(patrones) == 0 {
		return 0
	}
	args := []any{cid, canal, paso.Milliseconds()}
	cond := make([]string, 0, len(patrones))
	for _, p := range patrones {
		args = append(args, p)
		cond = append(cond, fmt.Sprintf("detalle LIKE $%d", len(args)))
	}
	q := fmt.Sprintf(`
		WITH pend AS (
			SELECT id, row_number() OVER (ORDER BY proximo_at, created_at) - 1 AS pos
			FROM mensajes
			WHERE competition_id = $1 AND canal = $2 AND estado IN ('en_cola', 'reintentando')
			  AND (%s)
		)
		UPDATE mensajes m
		SET proximo_at = now() + (pend.pos * $3) * interval '1 millisecond',
			detalle = 'En cola: turno asignado al reanudar el canal',
			updated_at = now()
		FROM pend WHERE m.id = pend.id`, strings.Join(cond, " OR "))
	tag, err := s.a.DB.Exec(ctx, q, args...)
	if err != nil {
		s.a.Log.Warn("reprogramar la cola pausada", "competicion", cid.String(), "canal", canal, "err", err)
		return 0
	}
	movidos := tag.RowsAffected()
	if movidos > 0 {
		_ = s.tx(ctx, func(tx pgx.Tx) error {
			return events.Enqueue(ctx, tx, events.New(ctx, "mensaje.cola", map[string]any{"canal": canal, "motivo": "reanudada"},
				events.Competition(cid.String()), events.ForPermission("campanas.enviar")))
		})
	}
	return movidos
}

func (s *Svc) procesar(ctx context.Context, p pendiente) {
	t, err := s.plantilla(ctx, p.cid, p.clave)
	if err != nil {
		s.fin(ctx, p, "fallido", "Plantilla desconocida", nil, "")
		return
	}
	if !p.prueba {
		if t.Estado == "pausada" {
			s.fin(ctx, p, "omitido", "Plantilla pausada", nil, "")
			return
		}
		if t.Estado == "error" {
			s.devolver(ctx, p, 5*time.Minute, "Plantilla con error: espera a que se corrija")
			return
		}
		if p.cid != uuid.Nil {
			var activa bool
			err := s.a.DB.QueryRow(ctx, `SELECT activa FROM automatizaciones WHERE competition_id = $1 AND clave = $2`, p.cid, t.Auto).Scan(&activa)
			if err == nil && !activa {
				s.fin(ctx, p, "omitido", "Automatización desactivada", nil, "")
				return
			}
			if !t.Esencial {
				var pausar bool
				if err := s.a.DB.QueryRow(ctx, `SELECT pausar_en_evento FROM ajustes WHERE competition_id = $1`, p.cid).Scan(&pausar); err != nil {
					pausar = true
				}
				if pausar {
					if ev, despues := s.enEvento(ctx, p.cid); ev {
						s.devolver(ctx, p, time.Until(despues), "Pausado durante el evento: sale al terminar")
						return
					}
				}
			}
		}
		var invalido string
		if p.canal != "whatsapp" {
			if err := s.a.DB.QueryRow(ctx, `SELECT tipo FROM destinos_invalidos WHERE destino = $1`, p.destino).Scan(&invalido); err == nil {
				s.fin(ctx, p, "omitido", "La dirección rebotó antes", nil, "")
				return
			}
		}
	}
	if p.canal == "whatsapp" {
		s.procesarWA(ctx, p, t)
		return
	}
	// Secret variables (an initial password) travel sealed: opened only here, for the body that is sent.
	r, err := renderizarDe(t.Plantilla, t.Contenido, crypto.AbrirVars(s.a.Cfg.InternalToken, p.clave, p.vars), s.marca(ctx, p.cid))
	if err != nil {
		// A template edited with a variable the producer does not send: pause it, keep its messages queued.
		_, _ = s.a.DB.Exec(ctx, `INSERT INTO plantilla_estado (competition_id, clave, estado, error) VALUES ($1,$2,'error',$3)
			ON CONFLICT (competition_id, clave) DO UPDATE SET estado = 'error', error = EXCLUDED.error, updated_at = now()`, p.cid, p.clave, err.Error())
		s.devolver(ctx, p, 5*time.Minute, "Plantilla con error: "+err.Error())
		return
	}
	if p.prueba {
		r.Asunto = "[Prueba] " + r.Asunto
	}
	cfg := s.smtpDe(ctx, p.cid)
	// Circuit breaker: while the server is down, messages wait instead of burning attempts.
	var ok bool
	var cambiado time.Time
	if err := s.a.DB.QueryRow(ctx, `SELECT ok, cambiado_at FROM smtp_estado WHERE competition_id = $1`, p.cid).Scan(&ok, &cambiado); err == nil && !ok && time.Since(cambiado) < time.Minute {
		s.devolver(ctx, p, time.Minute-time.Since(cambiado)+time.Second, pausaEmail+"proveedor de email caído: reintento automático")
		return
	}
	// Pace per sending account (the competition's emails per minute, 2000 a day), shared with the campaigns.
	ritmo := 120
	_ = s.a.DB.QueryRow(ctx, `SELECT ritmo_minuto FROM ajustes WHERE competition_id = $1`, p.cid).Scan(&ritmo)
	if espera, err := s.turno(ctx, remitenteEmail(cfg), p.destino, false, time.Minute/time.Duration(max(ritmo, 1))); err != nil {
		s.devolver(ctx, p, time.Minute, "En cola: reintento automático")
		return
	} else if espera > 0 {
		s.devolver(ctx, p, espera, enCola("Ritmo de envío de la cuenta", espera))
		return
	}
	cab := map[string]string{"Auto-Submitted": "auto-generated"}
	// One-click unsubscribe (RFC 8058) when the producer gives the POST endpoint; the body link stays the web page.
	if b := p.vars["bajaPost"]; strings.HasPrefix(b, "https://") {
		cab["List-Unsubscribe"] = "<" + b + ">"
		cab["List-Unsubscribe-Post"] = "List-Unsubscribe=One-Click"
	} else if b := p.vars["baja"]; strings.HasPrefix(b, "https://") {
		cab["List-Unsubscribe"] = "<" + b + ">"
	}
	r.Adjunto = s.adjuntoDe(ctx, p.cid, p.vars)
	id, err := enviarSMTP(ctx, cfg, p.destino, r, cab)
	if err == nil {
		s.anotar(ctx, remitenteEmail(cfg), p.destino, false)
		s.estadoSMTP(ctx, p.cid, cfg, true, "")
		s.fin(ctx, p, "enviado", "250 OK", func(tx pgx.Tx) error {
			if p.cid == uuid.Nil || p.prueba {
				return nil
			}
			return events.Enqueue(ctx, tx, events.New(ctx, "messaging.enviado", map[string]any{"para": p.destino, "plantilla": p.clave, "asunto": r.Asunto},
				events.Competition(p.cid.String()), events.Audience(events.Internal)))
		}, ", asunto = $4, proveedor_id = $5, enviado_at = now(), contenido = $6", r.Asunto, id, t.Contenido)
		return
	}
	var ee *errEnvio
	if !errors.As(err, &ee) {
		ee = &errEnvio{servidor: true, msg: err.Error()}
	}
	p.tecnico = ee.msg
	if ee.servidor {
		s.estadoSMTP(ctx, p.cid, cfg, false, ee.msg)
	}
	if ee.pausa {
		// Gmail disconnected/revoked: the message waits without burning attempts until it is reconnected.
		s.devolver(ctx, p, 15*time.Minute, pausaEmail+ee.msg)
		return
	}
	if ee.permanente {
		s.fin(ctx, p, "rebotado", ee.msg, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `INSERT INTO destinos_invalidos (destino, tipo, motivo) VALUES ($1,'rebote',$2) ON CONFLICT DO NOTHING`, p.destino, ee.msg); err != nil {
				return err
			}
			if p.cid == uuid.Nil {
				return nil
			}
			return events.Enqueue(ctx, tx, events.New(ctx, "messaging.rebote", map[string]any{"para": p.destino, "tipo": "rebote", "motivo": ee.msg},
				events.Competition(p.cid.String()), events.Audience(events.Internal)))
		}, ", asunto = $4", r.Asunto)
		return
	}
	if p.intentos >= maxIntentos {
		s.fin(ctx, p, "fallido", ee.msg, nil, ", asunto = $4", r.Asunto)
		return
	}
	espera := time.Duration(1<<(p.intentos-1)) * time.Minute // 1, 2, 4, 8 min
	s.fin(ctx, p, "reintentando", ee.msg, nil, ", asunto = $4, proximo_at = now() + $5::interval", r.Asunto, fmt.Sprintf("%d seconds", int(espera.Seconds())))
}

// procesarWA sends a transactional message by WhatsApp: the text derived from the template, the photo of the
// request as an image (sendMedia) and the same retries as the email. While evo-weai is down the messages wait
// without spending an attempt; in QA without a linked number they are recorded as delivered (simulated).
func (s *Svc) procesarWA(ctx context.Context, p pendiente, t plantillaEfectiva) {
	if t.WA == nil || strings.TrimSpace(t.WA.Texto) == "" {
		s.fin(ctx, p, "omitido", "La plantilla no tiene versión de WhatsApp", nil, "")
		return
	}
	texto, err := renderizarWA(t.WA.Texto, crypto.AbrirVars(s.a.Cfg.InternalToken, p.clave, p.vars), t.Variables)
	if err != nil {
		_, _ = s.a.DB.Exec(ctx, `INSERT INTO plantilla_estado (competition_id, clave, estado, error) VALUES ($1,$2,'error',$3)
			ON CONFLICT (competition_id, clave) DO UPDATE SET estado = 'error', error = EXCLUDED.error, updated_at = now()`, p.cid, p.clave, err.Error())
		s.devolver(ctx, p, 5*time.Minute, "Plantilla con error: "+err.Error())
		return
	}
	c := s.waDe(ctx, p.cid)
	// Quiet hours: nothing leaves the number from 22:00 to 09:00 (a test from the backoffice does, the person is
	// waiting for it).
	if d := s.silencio(ctx, p.cid); d > 0 && !p.prueba {
		s.devolver(ctx, p, d, enCola("Horario de descanso de WhatsApp", d))
		return
	}
	// Circuit breaker: while the server is down or the number unlinked, the messages wait instead of burning attempts
	// (until the pause of the channel ends: 1 minute, or 1 hour after 10 tries in a row).
	caido := s.a.Keys.Of("messaging", "canal-caido", p.cid.String(), "whatsapp")
	if causa, err := s.a.Redis.Get(ctx, caido).Result(); err == nil {
		espera := time.Minute
		if d, err := s.a.Redis.TTL(ctx, caido).Result(); err == nil && d > espera {
			espera = d
		}
		s.devolver(ctx, p, espera, pausaCanalWA+causa)
		return
	}
	// The turn of the number (one every 30–60 s and the caps of ritmo.go), shared with the campaigns.
	if espera, err := s.turno(ctx, remitenteWA(c, p.cid), p.destino, true, intervaloWA()); err != nil {
		s.devolver(ctx, p, time.Minute, "En cola: reintento automático")
		return
	} else if espera > 0 {
		s.devolver(ctx, p, espera, enCola("Ritmo de WhatsApp", espera))
		return
	}
	id, err := s.enviarWA(ctx, c, p.destino, waDe(t.WA, texto, p.vars))
	seguidas := s.a.Keys.Of("messaging", "canal-pausas", p.cid.String(), "whatsapp")
	if err == nil {
		s.a.Redis.Del(ctx, seguidas, caido)
		s.anotar(ctx, remitenteWA(c, p.cid), p.destino, true)
		detalle := "Enviado"
		if c.Modo == "simulado" {
			detalle = "Simulado (WhatsApp sin número conectado)"
		}
		// The stored copy never keeps a secret variable in clear.
		guardado := texto
		if g, err := renderizarWA(t.WA.Texto, crypto.OcultarVars(p.vars), t.Variables); err == nil {
			guardado = g
		}
		s.fin(ctx, p, "enviado", detalle, func(tx pgx.Tx) error {
			if p.cid == uuid.Nil || p.prueba {
				return nil
			}
			return events.Enqueue(ctx, tx, events.New(ctx, "messaging.enviado", map[string]any{"para": p.destino, "canal": "whatsapp", "plantilla": p.clave, "asunto": t.Nombre},
				events.Competition(p.cid.String()), events.Audience(events.Internal)))
		}, ", asunto = $4, proveedor_id = $5, enviado_at = now(), contenido = $6", t.Nombre, id, Contenido{Cuerpo: guardado})
		return
	}
	var ew *errWA
	if !errors.As(err, &ew) {
		ew = &errWA{msg: err.Error()}
	}
	p.tecnico = waSinDatos(waTecnico(err))
	if ew.pausa() {
		s.waLog(ctx, p.cid, "enviar el mensaje de WhatsApp", err)
		causa := "WhatsApp (evo-weai) no disponible: reintento automático"
		if ew.desconectado {
			causa = s.waMensaje(ctx, p.cid, err) + " Los mensajes esperan en la cola y salen solos al volver."
		}
		// Tries in a row of the channel (any message) and of this message: after 10, the next one in an hour (a
		// number blocked by WhatsApp stays blocked for a day; trying every minute is pointless).
		espera := time.Minute
		n, _ := s.a.Redis.Incr(ctx, seguidas).Result()
		s.a.Redis.Expire(ctx, seguidas, 48*time.Hour)
		var propias int64
		_ = s.a.DB.QueryRow(ctx, `SELECT count(*) FROM mensaje_intentos WHERE mensaje_id = $1 AND estado = 'pausa'`, p.id).Scan(&propias)
		if k := max(n, propias+1); k >= pausasSeguidas {
			espera = pausaLarga
			causa += fmt.Sprintf(" %d intentos sin conexión: el siguiente, hacia las %s.", k, time.Now().Add(espera).In(horaMadrid()).Format("15:04"))
		}
		_ = s.a.Redis.Set(ctx, caido, causa, espera).Err()
		s.devolver(ctx, p, espera, pausaCanalWA+causa)
		return
	}
	if ew.codigo != 0 {
		s.a.Redis.Del(ctx, seguidas)                          // the number answered: the pause streak ends
		s.anotar(ctx, remitenteWA(c, p.cid), p.destino, true) // WhatsApp saw it (a number that is not on WhatsApp counts too)
	}
	// The provider answers in English and with the technical name of the instance: the person reads a sentence in
	// Spanish and the log keeps the detail.
	s.waLog(ctx, p.cid, "enviar el mensaje de WhatsApp", err)
	detalle := s.waMensaje(ctx, p.cid, err)
	if ew.permanente {
		s.fin(ctx, p, "rebotado", detalle, func(tx pgx.Tx) error {
			if p.cid == uuid.Nil {
				return nil
			}
			return events.Enqueue(ctx, tx, events.New(ctx, "messaging.rebote", map[string]any{"para": p.destino, "canal": "whatsapp", "tipo": "whatsapp_invalido", "motivo": detalle},
				events.Competition(p.cid.String()), events.Audience(events.Internal)))
		}, ", asunto = $4", t.Nombre)
		return
	}
	if p.intentos >= maxIntentos {
		s.fin(ctx, p, "fallido", detalle, nil, ", asunto = $4", t.Nombre)
		return
	}
	espera := time.Duration(1<<(p.intentos-1)) * time.Minute // 1, 2, 4, 8 min
	s.fin(ctx, p, "reintentando", detalle, nil, ", asunto = $4, proximo_at = now() + $5::interval", t.Nombre, fmt.Sprintf("%d seconds", int(espera.Seconds())))
}

// estadoSMTP records a change of the server state (only transitions emit the backoffice event).
func (s *Svc) estadoSMTP(ctx context.Context, cid uuid.UUID, cfg smtpCfg, ok bool, msg string) {
	var antes bool
	err := s.a.DB.QueryRow(ctx, `SELECT ok FROM smtp_estado WHERE competition_id = $1`, cid).Scan(&antes)
	nuevo := errors.Is(err, pgx.ErrNoRows)
	if ok {
		_, _ = s.a.DB.Exec(ctx, `INSERT INTO smtp_estado (competition_id, ok, servidor, error, ultimo_envio) VALUES ($1, true, $2, '', now())
			ON CONFLICT (competition_id) DO UPDATE SET ok = true, servidor = EXCLUDED.servidor, error = '', ultimo_envio = now(),
			cambiado_at = CASE WHEN smtp_estado.ok THEN smtp_estado.cambiado_at ELSE now() END`, cid, cfg.servidor())
	} else {
		_, _ = s.a.DB.Exec(ctx, `INSERT INTO smtp_estado (competition_id, ok, servidor, error) VALUES ($1, false, $2, $3)
			ON CONFLICT (competition_id) DO UPDATE SET ok = false, servidor = EXCLUDED.servidor, error = EXCLUDED.error, cambiado_at = now()`, cid, cfg.servidor(), msg)
	}
	// The server came back: spread the emails that were waiting for it instead of letting them all wake at once.
	if cid != uuid.Nil && ok && (nuevo || !antes) {
		ritmo := 120
		_ = s.a.DB.QueryRow(ctx, `SELECT ritmo_minuto FROM ajustes WHERE competition_id = $1`, cid).Scan(&ritmo)
		s.reprogramarPausados(ctx, cid, "email", time.Minute/time.Duration(max(ritmo, 1)), pausaEmail+"%", "SMTP caído:%")
	}
	if cid == uuid.Nil || (!nuevo && antes == ok) || (nuevo && ok) {
		return
	}
	_ = s.tx(ctx, func(tx pgx.Tx) error {
		return events.Enqueue(ctx, tx, events.New(ctx, "smtp.estado", map[string]any{"ok": ok, "servidor": cfg.servidor(), "error": msg},
			events.Competition(cid.String()), events.ForPermission("campanas.enviar")))
	})
}

// waDe builds the evo-weai message of a transactional template: the rendered text, the interactive URL buttons
// (variables replaced; a button without an http URL is dropped) and the image (the producer's photo first, then the
// template's fixed or variable image).
func waDe(w *ContenidoWA, texto string, vars map[string]string) WhatsApp {
	m := WhatsApp{Texto: texto, Imagen: vars["__imagen"]}
	if m.Imagen == "" && w.ImagenURL != "" {
		if u, _ := sustituir(w.ImagenURL, vars, false); strings.HasPrefix(u, "http") {
			m.Imagen = u
		}
	}
	for _, b := range w.Botones {
		u, _ := sustituir(b.URL, vars, false)
		t, _ := sustituir(b.Texto, vars, false)
		if strings.HasPrefix(u, "http") && t != "" {
			m.Enlaces = append(m.Enlaces, Enlace{Texto: t, URL: u})
		}
	}
	return m
}
