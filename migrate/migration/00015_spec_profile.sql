-- +goose Up

-- Pod の権限の組(rootless_build)。指定が無ければ NULL。
ALTER TABLE specs ADD COLUMN profile text;

-- +goose Down
ALTER TABLE specs DROP COLUMN profile;
