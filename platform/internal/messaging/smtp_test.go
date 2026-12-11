package messaging

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestSoloGmailEnProduccion(t *testing.T) {
	t.Setenv("SERVICE_ENV", "prod")
	if !soloGmail() {
		t.Fatal("en prod el email debe ir solo por Gmail")
	}
	s := &Svc{smtp: map[uuid.UUID]smtpEntry{}}
	cfg := s.smtpDe(context.Background(), uuid.Nil)
	if !cfg.SoloGmail || cfg.Host != "" {
		t.Fatalf("sin competición en prod no debe haber SMTP: %+v", cfg)
	}
	_, err := enviarSMTP(context.Background(), cfg, "a@b.c", Render{}, nil)
	var ee *errEnvio
	if !errors.As(err, &ee) || !ee.pausa {
		t.Fatalf("sin Gmail conectado el envío debe pausar la cola, no intentar SMTP: %v", err)
	}
}

func TestSMTPEnQA(t *testing.T) {
	t.Setenv("SERVICE_ENV", "qa")
	if soloGmail() {
		t.Fatal("en QA se sigue usando Mailpit por SMTP")
	}
}
