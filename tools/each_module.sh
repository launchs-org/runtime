#!/usr/bin/env bash
# 同じコマンドを、いくつものモジュールで並べて動かす(task lint、test、vuln)。
# 1つずつ順番に動かすと、コアが余っていても待つため。出力は、混ざらないようにモジュールごとにまとめて出す。
# 1つでも失敗したら、全部が終わってから失敗にする。
#
# 使い方: tools/each_module.sh "<モジュールを空白で区切ったもの>" '<コマンド>'
# 同時に動かす数は環境変数 CHECK_PARALLEL(既定 4。lint はメモリを多く使うので、コアの数までは増やさない)
set -euo pipefail

export EACH_COMMAND="$2"
# shellcheck disable=SC2016 # 中の変数は、並べて動かす先の bash が読む
tr -s ' ' '\n' <<<"$1" | sed '/^$/d' | xargs -P "${CHECK_PARALLEL:-4}" -I{} bash -c '
  set -o pipefail
  started=$SECONDS status=0
  output=$(cd "$1" && bash -o pipefail -c "$EACH_COMMAND" 2>&1) || status=$?
  printf "== %s(%s 秒、終了コード %s)\n%s\n" "$1" "$((SECONDS - started))" "$status" "$output"
  [ "$status" -eq 0 ]
' each {}
