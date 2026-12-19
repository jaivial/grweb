-- +goose Up
-- Backoffice › Sorteo › Resultados: show the winners of the on-site draws on the web (home + /sorteo), with
-- real-time updates over the public stream. Off by default: the venue decides when the names go public.
ALTER TABLE rifa_config ADD COLUMN IF NOT EXISTS sorteo_ganadores_visibles boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE rifa_config DROP COLUMN IF EXISTS sorteo_ganadores_visibles;
