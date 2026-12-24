# CI だけで使う。Go のコンパイル結果(各サービスの Dockerfile の RUN --mount=type=cache)を、CI の実行の間で引き継ぐ。
# なぜ: キャッシュのマウントはビルドの道具の中にあり、CI の機械は毎回まっさらなので、そのままでは毎回全部をコンパイルし直すため。
# 使い方は .github/workflows/ci.yml の images。
FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS base

# 前の実行から受け取ったものを、キャッシュのマウントに入れる(ビルドの基準は、受け取った tar のあるディレクトリ。初回は空)
FROM base AS load
COPY . /saved
RUN --mount=type=cache,target=/root/.cache/go-build if [ -f /saved/go-build.tar ]; then tar -xf /saved/go-build.tar -C /root/.cache/go-build; fi

# キャッシュのマウントの中身を取り出す。
# 1つの tar にまとめるのは、数万個の小さなファイルを1つずつ外に書き出すと遅く、main の E2E が始まるのを何分も待たせたため
FROM base AS copy
RUN --mount=type=cache,target=/root/.cache/go-build tar -cf /go-build.tar -C /root/.cache/go-build .
FROM scratch AS save
COPY --from=copy /go-build.tar /
