# ビルドの基準はリポジトリ直下(compose.yaml で指定している)
# ビルド用ステージ
FROM golang:1.27-alpine AS build
WORKDIR /app
# 依存を先にダウンロードしてキャッシュを効かせる
# (go.mod の replace が migrate/migration も指すので、使わなくても go.mod は入れる)
COPY shared/go.mod shared/go.sum shared/
COPY migrate/migration/go.mod migrate/migration/go.sum migrate/migration/
COPY runner/src/go.mod runner/src/go.sum runner/src/
RUN cd runner/src && go mod download
# src は shared の model、kube、database を参照する
COPY shared/ shared/
COPY migrate/migration/ migrate/migration/
COPY runner/src/ runner/src/
# 静的バイナリにする(-trimpath と -ldflags はパスやデバッグ情報を削る)
ENV CGO_ENABLED=0
RUN cd runner/src && go build -trimpath -ldflags="-s -w" -o /runner .

# 実行用ステージ(最小構成・非 root)
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /runner /runner
EXPOSE 8080
ENTRYPOINT ["/runner"]
