-- +goose Up
-- Cuotas con punto de partida: apuesta virtual por atleta (la semilla, del perfil: marcas, total e IPF GL) que se
-- mezcla con las apuestas reales. Solo da forma a las cuotas; nunca se paga a nadie.
ALTER TABLE mercados ADD COLUMN IF NOT EXISTS semillas jsonb NOT NULL DEFAULT '{}'::jsonb;

-- +goose Down
ALTER TABLE mercados DROP COLUMN IF EXISTS semillas;
