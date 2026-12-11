package messaging

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jaivial/grweb/platform/pkg/events"
)

// When the organiser reconnects Gmail (Google OAuth in «Sistema e integraciones»), competition emits
// «competition.integracion_actualizada» with accion=conectado and messaging requeues, on its own, the emails
// that had already burned their attempts because the Gmail connection itself was broken. Nobody has to hunt
// the «Reintento manual» button after fixing the account.
//
// Only connection failures qualify: the refresh token revoked or expired (invalid_grant), the Gmail API
// answering 401, or Gmail not connected at all. Those errors happen before anything is sent, so requeueing
// cannot duplicate a delivery. A bounce, a bad recipient, a quota or a 403 stays failed: reconnecting the
// account does not fix it and a person should look at it.
//
// The cause is read from mensajes.detalle, which worker.go fills with the provider error of the last try
// (the same text kept in mensaje_intentos.tecnico). The prefixes below are the messages gmail.go and
// smtp.go produce for exactly those three cases, so the failed rows already in production match as they are.

// gmailConexionPrefijos are the detalle prefixes of a broken Gmail connection (never of a bad message).
var gmailConexionPrefijos = []string{
	"Google OAuth: invalid_grant", // refresh token revoked or expired (gmailAcceso)
	"Gmail API 401",               // the API rejects the access token (enviarGmail)
	"Gmail no conectado",          // production without a connected Gmail (enviarSMTP, SoloGmail)
}

// esFalloConexionGmail reports whether a failure detail is the Gmail connection itself being broken.
func esFalloConexionGmail(detalle string) bool {
	for _, p := range gmailConexionPrefijos {
		if strings.HasPrefix(detalle, p) {
			return true
		}
	}
	return false
}

// gmailConexionPatrones is the same classification as LIKE patterns for the requeue query. The prefixes are
// fixed in code and hold no LIKE wildcards, so the pattern is the prefix plus %.
func gmailConexionPatrones() []string {
	out := make([]string, len(gmailConexionPrefijos))
	for i, p := range gmailConexionPrefijos {
		out[i] = p + "%"
	}
	return out
}

const detalleReencoladoGmail = "Reencolado automáticamente al reconectar Gmail"

// handleIntegracion consumes «competition.integracion_actualizada»: only a Gmail connection that just
// completed (accion=conectado, from the OAuth callback) requeues; disconnecting or editing any other
// integration does nothing here.
func (s *Svc) handleIntegracion(ctx context.Context, e events.Event) error {
	var d struct {
		Tipo   string `json:"tipo"`
		Accion string `json:"accion"`
	}
	if err := json.Unmarshal(e.Data, &d); err != nil || d.Tipo != "gmail" || d.Accion != "conectado" {
		return nil
	}
	cid, err := uuid.Parse(e.CompetitionID)
	if err != nil || cid == uuid.Nil {
		return nil
	}
	return s.gmailReconectado(ctx, cid)
}

// gmailReconectado releases the email queue of a competition whose Gmail was just reconnected: the cached
// provider config is dropped (it may hold the revoked token for up to a minute), the circuit breaker stops
// holding messages back, the ones waiting out the pause are spread again and the ones that had already
// failed for the broken connection go back to the queue.
func (s *Svc) gmailReconectado(ctx context.Context, cid uuid.UUID) error {
	s.smtpMu.Lock()
	delete(s.smtp, cid)
	s.smtpMu.Unlock()
	// Let the next message try at once instead of waiting out the breaker's minute; the first success
	// still flips smtp_estado to ok through estadoSMTP.
	_, _ = s.a.DB.Exec(ctx, `UPDATE smtp_estado SET cambiado_at = least(cambiado_at, now() - interval '2 minutes')
		WHERE competition_id = $1 AND NOT ok`, cid)
	reencolados, err := s.reencolarFallidosGmail(ctx, cid)
	if err != nil {
		return err
	}
	ritmo := 120
	_ = s.a.DB.QueryRow(ctx, `SELECT ritmo_minuto FROM ajustes WHERE competition_id = $1`, cid).Scan(&ritmo)
	pausados := s.reprogramarPausados(ctx, cid, "email", time.Minute/time.Duration(max(ritmo, 1)), pausaEmail+"%")
	if reencolados > 0 || pausados > 0 {
		s.a.Log.Info("Gmail reconectado: cola de email reanudada", "competicion", cid.String(),
			"fallidosReencolados", reencolados, "pausadosReprogramados", pausados)
	}
	return nil
}

// reencolarFallidosGmail puts back in the queue the failed emails of a competition whose last error was the
// Gmail connection, with their attempts reset and their turns spread at the account's pace so they do not
// all wake in the same second. Conditional on estado='fallido' and never sent, inside one transaction:
// reconnecting twice (or the event arriving twice) requeues each message at most once. Returns how many.
func (s *Svc) reencolarFallidosGmail(ctx context.Context, cid uuid.UUID) (int, error) {
	ritmo := 120
	_ = s.a.DB.QueryRow(ctx, `SELECT ritmo_minuto FROM ajustes WHERE competition_id = $1`, cid).Scan(&ritmo)
	paso := time.Minute / time.Duration(max(ritmo, 1))
	reencolados := 0
	err := s.tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			WITH fallidos AS (
				SELECT id, row_number() OVER (ORDER BY updated_at, created_at) - 1 AS pos
				FROM mensajes
				WHERE competition_id = $1 AND canal = 'email' AND estado = 'fallido' AND enviado_at IS NULL
				  AND detalle LIKE ANY($2)
			)
			UPDATE mensajes m
			SET estado = 'en_cola', intentos = 0,
				proximo_at = now() + (fallidos.pos * $3) * interval '1 millisecond',
				detalle = $4, updated_at = now()
			FROM fallidos WHERE m.id = fallidos.id AND m.estado = 'fallido'
			RETURNING m.id, m.plantilla`, cid, gmailConexionPatrones(), paso.Milliseconds(), detalleReencoladoGmail)
		if err != nil {
			return err
		}
		type reencolado struct {
			id        uuid.UUID
			plantilla string
		}
		var lista []reencolado
		for rows.Next() {
			var r reencolado
			if err := rows.Scan(&r.id, &r.plantilla); err != nil {
				rows.Close()
				return err
			}
			lista = append(lista, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, r := range lista {
			if _, err := tx.Exec(ctx, `INSERT INTO mensaje_intentos (mensaje_id, intento, estado, detalle, tecnico)
				VALUES ($1, 0, 'reencolado', $2, '')`, r.id, detalleReencoladoGmail); err != nil {
				return err
			}
			if err := eventoCola(ctx, tx, cid, r.id, "en_cola", r.plantilla); err != nil {
				return err
			}
		}
		reencolados = len(lista)
		return nil
	})
	return reencolados, err
}
