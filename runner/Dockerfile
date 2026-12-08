# ビルドの基準はリポジトリ直下(compose.yaml で指定している)
# ビルド用ステージ
FROM golang:1.27-alpine AS build
WORKDIR /app
# 依存を先にダウンロードしてキャッシュを効かせる
COPY shared/go.mod shared/go.sum shared/
COPY runner/src/go.mod runner/src/go.sum runner/src/
COPY runner/migration/go.mod runner/migration/go.sum runner/migration/
RUN (cd runner/src && go mod download) && (cd runner/migration && go mod download)
# src と migration は shared の model を参照する
COPY shared/ shared/
COPY runner/src/ runner/src/
COPY runner/migration/ runner/migration/
# 静的バイナリにする(-trimpath と -ldflags はパスやデバッグ情報を削る)
ENV CGO_ENABLED=0
RUN (cd runner/src && go build -trimpath -ldflags="-s -w" -o /runner .) && \
    (cd runner/migration && go build -trimpath -ldflags="-s -w" -o /migrate .)

# 実行用ステージ(最小構成・非 root)
FROM gcr.io/distroless/static-debian12:nonroot
# ビルド用ステージからバイナリだけを持ってくる
COPY --from=build /runner /runner
COPY --from=build /migrate /migrate
EXPOSE 8080
ENTRYPOINT ["/runner"]
