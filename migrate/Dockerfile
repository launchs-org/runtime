# ビルドの基準はリポジトリ直下(compose.yaml で指定している)
# ビルド用ステージ
FROM golang:1.27-alpine AS build
WORKDIR /app
# 依存を先にダウンロードしてキャッシュを効かせる
COPY shared/go.mod shared/go.sum shared/
COPY migrate/migration/go.mod migrate/migration/go.sum migrate/migration/
COPY migrate/src/go.mod migrate/src/go.sum migrate/src/
RUN cd migrate/src && go mod download
# src は shared と migration(埋め込んだ SQL)を参照する
COPY shared/ shared/
COPY migrate/migration/ migrate/migration/
COPY migrate/src/ migrate/src/
# 静的バイナリにする(-trimpath と -ldflags はパスやデバッグ情報を削る)
ENV CGO_ENABLED=0
RUN cd migrate/src && go build -trimpath -ldflags="-s -w" -o /migrate .

# 実行用ステージ(最小構成・非 root)
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /migrate /migrate
ENTRYPOINT ["/migrate"]
