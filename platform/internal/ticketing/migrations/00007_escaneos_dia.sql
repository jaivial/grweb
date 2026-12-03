-- +goose Up
-- Cada escaneo guarda el día (sesión) por el que se ha entrado: una entrada puede cubrir varios días y estar usada
-- en uno y libre en otro, así que el aviso «ya usada» tiene que poder decir de qué día habla. Nullable: los escaneos
-- anteriores a esta columna no lo tienen (el código los trata como «sin día»).
ALTER TABLE escaneos ADD COLUMN sesion_id uuid REFERENCES sesiones (id);
CREATE INDEX escaneos_entrada_dia ON escaneos (entrada_id, sesion_id, escaneado_at) WHERE entrada_id IS NOT NULL;

-- +goose Down
DROP INDEX escaneos_entrada_dia;
ALTER TABLE escaneos DROP COLUMN sesion_id;
