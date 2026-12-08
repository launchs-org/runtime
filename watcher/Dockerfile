# ビルドの基準はリポジトリ直下(compose.yaml で指定している)
# ビルド用ステージ
FROM golang:1.27-alpine AS build
WORKDIR /app
# 依存を先にダウンロードしてキャッシュを効かせる
COPY shared/go.mod shared/go.sum shared/
COPY watcher/src/go.mod watcher/src/go.sum watcher/src/
RUN cd watcher/src && go mod download
# watcher は shared の model を参照する
COPY shared/ shared/
COPY watcher/src/ watcher/src/
# 静的バイナリにする(-trimpath と -ldflags はパスやデバッグ情報を削る)
RUN cd watcher/src && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /watcher .

# 実行用ステージ(最小構成・非 root)
FROM gcr.io/distroless/static-debian12:nonroot
# ビルド用ステージからバイナリだけを持ってくる
COPY --from=build /watcher /watcher
ENTRYPOINT ["/watcher"]
