-- +goose Up
ALTER TABLE campanas ADD COLUMN todos boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE campanas DROP COLUMN todos;
