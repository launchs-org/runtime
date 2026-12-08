# ビルド用ステージ
FROM golang:1.27-alpine AS build
WORKDIR /app
# 依存を先にダウンロードしてキャッシュを効かせる
COPY src/go.mod src/go.sum src/
COPY migration/go.mod migration/go.sum migration/
RUN (cd src && go mod download) && (cd migration && go mod download)
# migration は src の model を参照するので、両方コピーする
COPY src/ src/
COPY migration/ migration/
# 静的バイナリにする(-trimpath と -ldflags はパスやデバッグ情報を削る)
ENV CGO_ENABLED=0
RUN (cd src && go build -trimpath -ldflags="-s -w" -o /runner .) && \
    (cd migration && go build -trimpath -ldflags="-s -w" -o /migrate .)

# 実行用ステージ(最小構成・非 root)
FROM gcr.io/distroless/static-debian12:nonroot
# ビルド用ステージからバイナリだけを持ってくる
COPY --from=build /runner /runner
COPY --from=build /migrate /migrate
EXPOSE 8080
ENTRYPOINT ["/runner"]
