# ビルドの基準はリポジトリ直下(compose.yaml で指定している)。
# ベースイメージは、タグと digest の両方で固定する(同じソースから同じイメージを作るため)。
# 更新するときは、タグと digest を一緒に変える。Go の版は go.mod、Taskfile.yml、CI と同じにする。

# ビルド用ステージ
FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /app
# 依存を先にダウンロードしてキャッシュを効かせる
# (go.mod の replace が migrate/migration も指すので、使わなくても go.mod は入れる)
COPY shared/go.mod shared/go.sum shared/
COPY migrate/migration/go.mod migrate/migration/go.sum migrate/migration/
COPY reconciler/src/go.mod reconciler/src/go.sum reconciler/src/
WORKDIR /app/reconciler/src
RUN --mount=type=cache,target=/go/pkg/mod go mod download
WORKDIR /app
COPY shared/ shared/
COPY migrate/migration/ migrate/migration/
COPY reconciler/src/ reconciler/src/
# ダウンロードした依存とコンパイルの結果は、キャッシュのマウントに置いて、4つのサービスで使い回す
# (どのサービスも client-go などを同じようにコンパイルするので、毎回やり直すと時間がかかる)
# 静的バイナリにする(-trimpath と -ldflags はパスやデバッグ情報を削る)
ENV CGO_ENABLED=0
WORKDIR /app/reconciler/src
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build go build -trimpath -ldflags="-s -w" -o /reconciler .

# テスト用ステージ。通らないイメージを作らせない。DB を使うテスト(dbtest タグ)は DB が要るので、
# ここでは動かさず、task test と CI で動かす。
FROM build AS test
WORKDIR /app/shared
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build go vet ./... && go test ./...
WORKDIR /app/reconciler/src
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build go vet ./... && go test ./...

# 実行用ステージ(最小構成・非 root)
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=test /reconciler /reconciler
HEALTHCHECK --interval=30s --timeout=15s --start-period=15s --retries=3 CMD ["/reconciler", "healthcheck"]
ENTRYPOINT ["/reconciler"]
