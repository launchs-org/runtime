-- Workload と Spec(段階 2)。列を書くサービスは dev-docs/database.md の workloads と specs の表のとおり。
-- runner が受け付けた内容を書き、状態の列(status、reasons など)は watcher が書き戻す。
-- spec_mounts は段階 5、workload_api_keys は段階 8 で足す。

-- +goose Up
CREATE TABLE workloads (
    id uuid PRIMARY KEY,
    -- Tenant を消すと、中の Workload も一緒に消える(RESTRICT にすると、消す順番によって断られるため)
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    -- Kubernetes のものの名前にそのまま使うので、DNS の名前の決まり(英小文字で始まり、英小文字、数字、- だけ、63 文字以内、- で終わらない)
    name text NOT NULL CHECK (name ~ '^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$'),
    type text NOT NULL CHECK (type IN ('long_running', 'job')),
    -- job は NULL
    count integer CHECK (count >= 0),
    -- 今動かすべき版。specs への外部キーは、下で遅延する制約として足す
    spec_version integer NOT NULL CHECK (spec_version >= 1),
    -- 再起動を指示した回数。job は NULL
    restart_generation integer CHECK (restart_generation >= 0),
    -- あるべき状態(台数。段階 3 からは版と再起動も)を変えるたびに 1 増やす(runner)。watcher が observed_generation と比べて、変えた後を見たかを知る
    generation bigint NOT NULL DEFAULT 1 CHECK (generation >= 1),
    -- 削除を受け付けた時刻(runner)。NULL でなければ削除中
    delete_requested_at timestamptz,
    -- ここから下は watcher が書く(migrate は作り方の移行に失敗したときだけ status と reasons を書く)。NULL はまだ一度も見ていない
    status text CHECK (status IN ('progressing', 'running', 'degraded', 'stopped', 'succeeded', 'failed')),
    -- 理由が無ければ空の配列。行を作るときに runner が書かなくても、DB の既定値で空の配列になる(他の watcher の列は NULL のまま)
    reasons jsonb NOT NULL DEFAULT '[]',
    observed_spec_version integer,
    -- status を判断したときに見た generation(watcher。status と一緒に書く)
    observed_generation bigint,
    ready_count integer CHECK (ready_count >= 0),
    -- デプロイの後に ready_count < count になった時刻。1 分続いたら degraded にするため
    unready_since timestamptz,
    exit_code integer,
    finished_at timestamptz,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    -- 名前は Tenant の中で一意。削除中の行も残るので、消え終わるまで同じ name は使えない
    CONSTRAINT workloads_tenant_name_unique UNIQUE (tenant_id, name),
    -- long_running は count と restart_generation を持ち、job は両方とも持たない
    CONSTRAINT workloads_type_columns CHECK (
        (type = 'long_running' AND count IS NOT NULL AND restart_generation IS NOT NULL)
        OR (type = 'job' AND count IS NULL AND restart_generation IS NULL)
    )
);

-- 一覧は Tenant の中を作った順に、(created_at, id) の続きから読む
CREATE INDEX workloads_tenant_created_at_id ON workloads (tenant_id, created_at, id);

-- Spec。作ったら変えない(UPDATE しない)
CREATE TABLE specs (
    workload_id uuid NOT NULL REFERENCES workloads (id) ON DELETE CASCADE,
    version integer NOT NULL CHECK (version >= 1),
    -- 送られたままの値(タグのこともある)
    image text NOT NULL CHECK (image <> ''),
    -- digest に固定した値。Kubernetes にはこちらを使う
    image_digest text NOT NULL CHECK (image_digest <> ''),
    command jsonb,
    args jsonb,
    -- 秘密の値は暗号化して入れる([{name, secret: true, ciphertext, key_id}])。平文は入れない
    env jsonb NOT NULL DEFAULT '[]',
    files jsonb NOT NULL DEFAULT '[]',
    ports jsonb NOT NULL DEFAULT '[]',
    cpu_millis integer NOT NULL CHECK (cpu_millis >= 1),
    memory_mib integer NOT NULL CHECK (memory_mib >= 1),
    ephemeral_storage_mib integer NOT NULL CHECK (ephemeral_storage_mib >= 1),
    stop_grace_seconds integer NOT NULL CHECK (stop_grace_seconds BETWEEN 0 AND 300),
    image_pull_auth jsonb,
    health_check jsonb,
    api_permissions jsonb,
    -- long_running だけ
    deploy_timeout_seconds integer CHECK (deploy_timeout_seconds >= 1),
    -- job だけ
    retries integer CHECK (retries >= 0),
    timeout_seconds integer CHECK (timeout_seconds >= 1),
    created_at timestamptz NOT NULL,
    PRIMARY KEY (workload_id, version)
);

-- 存在しない版を指さないようにする。specs の行は workloads の行より後に作るので、コミットのときに確かめる
ALTER TABLE workloads
    ADD CONSTRAINT workloads_spec_version_fkey FOREIGN KEY (id, spec_version)
    REFERENCES specs (workload_id, version) DEFERRABLE INITIALLY DEFERRED;

-- +goose Down
ALTER TABLE workloads DROP CONSTRAINT workloads_spec_version_fkey;
DROP TABLE specs;
DROP TABLE workloads;
