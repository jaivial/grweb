-- +goose Up
-- Backoffice › Directo › Retransmisión: show or hide the «En la tarima» tab/section on /en-directo (on by default).
ALTER TABLE estado ADD COLUMN IF NOT EXISTS tarima_visible boolean NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE estado DROP COLUMN IF EXISTS tarima_visible;
