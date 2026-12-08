# launchs

Kubernetes 上でコンテナを簡単に実行するシステム。

作業を始める前に、次のドキュメントに従うこと。

@dev-docs/rules.md
@dev-docs/architecture.md
@dev-docs/memory.md

## よく使うコマンド

```sh
task up            # runner を Docker で起動
task down          # 停止
task runner:run    # runner をホストで直接実行
task runner:test   # go vet と go test
task k3s:up        # 検証用クラスタで起動(動作確認はこれを使う)
task k3s:down      # 検証用クラスタを削除
```
