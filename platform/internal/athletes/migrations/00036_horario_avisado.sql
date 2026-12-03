-- +goose Up
-- El grupo de la sesión publicada del atleta («Sesión 2 · Grupo 3»): un cambio de grupo es un cambio de horario.
ALTER TABLE atletas ADD COLUMN sesion_grupo text NOT NULL DEFAULT '';
-- El horario que ya se le avisó al atleta (su huella: día, horas, lote, sesión, nivel y grupo) y cuándo. Una
-- publicación avisa solo a quien tiene otro horario desde su último aviso, así una publicación automática (la que
-- coloca a un atleta nuevo) no repite los avisos de los demás. Sin huella ('' = nunca se le avisó) el atleta recibe
-- «Tu horario» la primera vez que entra en un aviso.
ALTER TABLE atletas ADD COLUMN horario_avisado text NOT NULL DEFAULT '';
ALTER TABLE atletas ADD COLUMN horario_avisado_at timestamptz;

-- +goose Down
ALTER TABLE atletas DROP COLUMN horario_avisado_at;
ALTER TABLE atletas DROP COLUMN horario_avisado;
ALTER TABLE atletas DROP COLUMN sesion_grupo;
