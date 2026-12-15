-- +goose Up
-- Default role «Sorteo» for every existing competition: manages participants/raffle and runs the draw.
INSERT INTO roles (id, competition_id, slug, nombre, sistema, bloqueado, permisos)
SELECT gen_random_uuid(), c.competition_id, 'sorteo', 'Sorteo', true, false, ARRAY['sorteo.gestionar', 'sorteo.sortear']
FROM (SELECT DISTINCT competition_id FROM roles) c
ON CONFLICT (competition_id, slug) DO NOTHING;

-- +goose Down
DELETE FROM roles WHERE slug = 'sorteo' AND sistema = true;
