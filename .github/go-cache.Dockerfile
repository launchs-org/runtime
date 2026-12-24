# CI だけで使う。Go のコンパイル結果(各サービスの Dockerfile の RUN --mount=type=cache)を、CI の実行の間で引き継ぐ。
# なぜ: キャッシュのマウントはビルドの道具の中にあり、CI の機械は毎回まっさらなので、そのままでは毎回全部をコンパイルし直すため。
# 使い方は .github/workflows/ci.yml の images。
FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS base

# 前の実行から受け取ったものを、キャッシュのマウントに入れる(ビルドの基準は、受け取ったディレクトリ)
FROM base AS load
COPY . /saved
RUN --mount=type=cache,target=/root/.cache/go-build cp -a /saved/. /root/.cache/go-build/

# キャッシュのマウントの中身を取り出す
FROM base AS copy
RUN --mount=type=cache,target=/root/.cache/go-build cp -a /root/.cache/go-build /saved
FROM scratch AS save
COPY --from=copy /saved /
