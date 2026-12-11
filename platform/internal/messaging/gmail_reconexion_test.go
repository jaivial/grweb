package messaging

import (
	"context"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jaivial/grweb/platform/pkg/app"
)

func TestEsFalloConexionGmail(t *testing.T) {
	si := []string{
		"Google OAuth: invalid_grant (vuelve a conectar Gmail en Sistema e integraciones)",
		"Gmail API 401 Unauthorized: Invalid Credentials",
		"Gmail no conectado (vuelve a conectar Gmail en Sistema e integraciones)",
	}
	for _, d := range si {
		if !esFalloConexionGmail(d) {
			t.Errorf("debería ser fallo de conexión Gmail: %q", d)
		}
	}
	no := []string{
		"Gmail API 400 Bad Request: Invalid To header",  // destinatario/mensaje malo: permanente
		"Gmail API 403 Forbidden: Daily Limit Exceeded", // cuota: reconectar no lo arregla
		"Gmail API 429 Too Many Requests: Rate Limit",   // ritmo, no conexión
		"Google OAuth: invalid_client",                  // configuración de la plataforma
		"535 5.7.8 Error: authentication failed",        // SMTP, no Gmail
		"550 5.1.1 User unknown",                        // rebote
		"Plantilla desconocida",                         // ni siquiera salió
		"",
	}
	for _, d := range no {
		if esFalloConexionGmail(d) {
			t.Errorf("no debería ser fallo de conexión Gmail: %q", d)
		}
	}
}

// TestReencolarFallidosGmail runs against a real PostgreSQL when TEST_DATABASE_URL is set (like the juegos
// concurrency tests): reconnecting Gmail requeues only the emails that failed for the broken connection,
// leaves other failures and sent mail alone, and reconnecting again does not requeue anything twice.
func TestReencolarFallidosGmail(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL no definida: el reencolado necesita un PostgreSQL real")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "gmail_reconexion_test"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `DROP SCHEMA IF EXISTS gmail_reconexion_test CASCADE; CREATE SCHEMA gmail_reconexion_test`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = pool.Exec(ctx, `DROP SCHEMA gmail_reconexion_test CASCADE`) }()
	_, err = pool.Exec(ctx, `
		CREATE TABLE mensajes (
			id uuid PRIMARY KEY, competition_id uuid NOT NULL, canal text NOT NULL DEFAULT 'email',
			plantilla text NOT NULL, destino text NOT NULL, estado text NOT NULL, intentos integer NOT NULL DEFAULT 0,
			proximo_at timestamptz NOT NULL DEFAULT now(), detalle text NOT NULL DEFAULT '',
			enviado_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
		CREATE TABLE mensaje_intentos (
			id bigserial PRIMARY KEY, mensaje_id uuid NOT NULL, at timestamptz NOT NULL DEFAULT now(),
			intento integer NOT NULL, estado text NOT NULL, detalle text NOT NULL DEFAULT '', tecnico text NOT NULL DEFAULT '');
		CREATE TABLE ajustes (competition_id uuid PRIMARY KEY, ritmo_minuto integer NOT NULL DEFAULT 120);
		CREATE TABLE smtp_estado (competition_id uuid PRIMARY KEY, ok boolean NOT NULL,
			cambiado_at timestamptz NOT NULL DEFAULT now());
		CREATE TABLE outbox (id uuid PRIMARY KEY, type text NOT NULL, payload jsonb NOT NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	cid, otra := uuid.New(), uuid.New()
	casos := []struct {
		cid     uuid.UUID
		canal   string
		estado  string
		detalle string
		enviado bool
	}{
		{cid, "email", "fallido", "Google OAuth: invalid_grant (vuelve a conectar Gmail en Sistema e integraciones)", false}, // reencola
		{cid, "email", "fallido", "Gmail API 401 Unauthorized: Invalid Credentials", false},                                  // reencola
		{cid, "email", "fallido", "Gmail API 403 Forbidden: Daily Limit Exceeded", false},                                    // cuota: no
		{cid, "email", "rebotado", "Gmail API 400 Bad Request: Invalid To header", false},                                    // rebote: no
		{cid, "email", "fallido", "535 5.7.8 Error: authentication failed", false},                                           // SMTP: no
		{cid, "email", "enviado", "Google OAuth: invalid_grant", true},                                                       // ya enviado: no
		{cid, "whatsapp", "fallido", "Google OAuth: invalid_grant", false},                                                   // otro canal: no
		{otra, "email", "fallido", "Google OAuth: invalid_grant", false},                                                     // otra competición: no
		{cid, "email", "reintentando", pausaEmail + "Gmail desconectado (invalid_grant), esperando reconexión", false},       // pausado: se reprograma
	}
	ids := make([]uuid.UUID, len(casos))
	for i, c := range casos {
		ids[i] = uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO mensajes (id, competition_id, canal, plantilla, destino, estado, intentos, proximo_at, detalle, enviado_at)
			VALUES ($1,$2,$3,'aviso','a@b.c',$4,5,now()+interval '6 hours',$5,`+
			map[bool]string{true: "now()", false: "NULL"}[c.enviado]+`)`,
			ids[i], c.cid, c.canal, c.estado, c.detalle); err != nil {
			t.Fatal(err)
		}
	}
	s := &Svc{a: &app.App{DB: pool, Log: slog.Default()}, smtp: map[uuid.UUID]smtpEntry{}}
	if err := s.gmailReconectado(ctx, cid); err != nil {
		t.Fatal(err)
	}
	estado := func(i int) (string, int) {
		var e string
		var intentos int
		if err := pool.QueryRow(ctx, `SELECT estado, intentos FROM mensajes WHERE id = $1`, ids[i]).Scan(&e, &intentos); err != nil {
			t.Fatal(err)
		}
		return e, intentos
	}
	for _, i := range []int{0, 1} {
		if e, intentos := estado(i); e != "en_cola" || intentos != 0 {
			t.Errorf("caso %d: estado=%s intentos=%d, esperaba en_cola/0", i, e, intentos)
		}
	}
	esperados := map[int]string{2: "fallido", 3: "rebotado", 4: "fallido", 5: "enviado", 6: "fallido", 7: "fallido", 8: "reintentando"}
	for i, esperado := range esperados {
		if e, _ := estado(i); e != esperado {
			t.Errorf("caso %d: estado=%s, esperaba %s", i, e, esperado)
		}
	}
	// The paused one no longer waits out its six hours.
	var espera float64
	if err := pool.QueryRow(ctx, `SELECT extract(epoch FROM proximo_at - now()) FROM mensajes WHERE id = $1`, ids[8]).Scan(&espera); err != nil {
		t.Fatal(err)
	}
	if espera > 60 {
		t.Errorf("el pausado sigue esperando %.0f s tras reconectar", espera)
	}
	// Reconnecting again requeues nothing twice.
	n, err := s.reencolarFallidosGmail(ctx, cid)
	if err != nil || n != 0 {
		t.Errorf("segunda reconexión: reencolados=%d err=%v, esperaba 0", n, err)
	}
	var anotados int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM mensaje_intentos WHERE estado = 'reencolado'`).Scan(&anotados); err != nil {
		t.Fatal(err)
	}
	if anotados != 2 {
		t.Errorf("intentos anotados como reencolado: %d, esperaba 2", anotados)
	}
}
