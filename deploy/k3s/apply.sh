#!/bin/sh
# 検証用の k3s のコンテナの中で、実行基盤を順に適用する(task k3s:apply)。
# 使い方: apply.sh <Docker のネットワークの先頭2つ(172.28 か 172.30)>。アドレスを、スロットのネットワークのものにする
set -eu
exec sh /platform/deploy/apply.sh /platform/deploy/k3s "s/172\.28\./$1./g"
