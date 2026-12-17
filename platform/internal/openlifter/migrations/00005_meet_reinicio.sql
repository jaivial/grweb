-- +goose Up
-- Reinicio de una mesa desde el servidor: los navegadores que abrieron una versión anterior la sustituyen por la del
-- servidor al entrar (solo cambia cuando se reinicia a propósito, nunca con la sincronización normal).
ALTER TABLE meets ADD COLUMN reinicio timestamptz NOT NULL DEFAULT now();

-- +goose Down
ALTER TABLE meets DROP COLUMN reinicio;
