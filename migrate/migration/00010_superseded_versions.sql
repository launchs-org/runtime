-- +goose Up

-- 最後に反映が終わった後で、今の版から外れた版(runner が書く)。反映の途中で版を切り替えると、
-- 外れた版の Instance がまだ動いていることがあるので、その版が使う Volume を、使用中とみなすために持つ。
ALTER TABLE workloads ADD COLUMN superseded_versions jsonb NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE workloads DROP COLUMN superseded_versions;
