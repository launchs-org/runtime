# ビルド用ステージ
FROM golang:1.27-alpine AS build
WORKDIR /src
# 依存を先にダウンロードしてキャッシュを効かせる
COPY src/go.mod src/go.sum ./
RUN go mod download
# src 配下だけをコピーする
COPY src/ .
# 静的バイナリにする(-trimpath と -ldflags はパスやデバッグ情報を削る)
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /runner .

# 実行用ステージ(最小構成・非 root)
FROM gcr.io/distroless/static-debian12:nonroot
# ビルド用ステージからバイナリだけを持ってくる
COPY --from=build /runner /runner
EXPOSE 8080
ENTRYPOINT ["/runner"]
