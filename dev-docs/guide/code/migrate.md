<!-- task docs:code がコードのコメントから作る。手で直さず、コードのコメントを直して作り直す。 -->

# migrate のコード

最終更新: 2026-12-22 18:43 JST

[← コードの索引](README.md)

- [migrate/migration](#migratemigration)
- [migrate/migration/testdb](#migratemigrationtestdb)
- [migrate/src](#migratesrc)
- [migrate/src/cluster](#migratesrccluster)
- [migrate/src/config](#migratesrcconfig)
- [migrate/src/model](#migratesrcmodel)
- [migrate/src/repository](#migratesrcrepository)
- [migrate/src/service](#migratesrcservice)

## migrate/migration

実行基盤の DB のマイグレーション(番号付きの SQL)を持ち、順に適用する

### [migration.go](../../../migrate/migration/migration.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Files` | 関数 | 埋め込んだ SQL を返す(testdb がひな形のデータベースの名前を決めるのに使う) |
| `Up` | 関数 | まだ適用していない SQL を、番号の順にすべて適用する |

## migrate/migration/testdb

DB を使うテストのために、使い捨てのデータベースを作る

### [testdb.go](../../../migrate/migration/testdb/testdb.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Create` | 関数 | 使い捨てのデータベースを作り、その接続文字列を返す |
| `prepareTemplate` | 関数 | マイグレーションを適用したひな形のデータベースを用意し、その名前を返す |
| `migrateDatabase` | 関数 | 指定したデータベースにマイグレーションを適用する |
| `migrationDigest` | 関数 | 埋め込んだ SQL の名前と中身から、短いハッシュを作る |
| `withDatabase` | 関数 | 接続文字列のデータベース名を差し替える |
| `replaceDatabase` | 関数 | 接続文字列(URL の形)のデータベース名を差し替える |
| `randomSuffix` | 関数 | データベース名に付ける、ぶつからない英数字を作る |
| `listOldTemplates` | 関数 | 今のひな形(current)以外の、古いひな形の名前を返す |

## migrate/src

migrate のエントリーポイント

### [main.go](../../../migrate/src/main.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `main` | 関数 | プログラムの開始地点 |
| `run` | 関数 | 起動処理の本体 |

### [wire.go](../../../migrate/src/wire.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `application` | 構造体 | 組み立てた部品一式 |
| `wire` | 関数 | 設定から部品を下の層から順に組み立てる |
| `wireWithTelemetry` | 関数 | 監視ができた後の部品を組み立てる |
| `wireWithDatabase` | 関数 | DB に接続した後の部品を組み立てる |
| `application.close` | メソッド | 組み立てた部品が持つ接続を閉じる |

## migrate/src/cluster

migrate が使う Kubernetes の操作を持つ

### [client.go](../../../migrate/src/cluster/client.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client` | 構造体 | migrate の Kubernetes クライアント |
| `NewClient` | 関数 | Client を作る(この時点ではまだクラスタと通信しない) |

### [version.go](../../../migrate/src/cluster/version.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Client.KubernetesVersion` | メソッド | API サーバーの /version を読んで、gitVersion(v1.34.1+k3s1 など)を返す |

## migrate/src/config

環境変数から migrate の設定を読み込む

### [config.go](../../../migrate/src/config/config.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Config` | 構造体 | migrate の設定値をまとめた構造体 |
| `Load` | 関数 | 環境変数を読み込んで Config を返す |

## migrate/src/model

migrate が持つ、1つの値の中で決まる規則(Kubernetes のバージョンの範囲)を持つ

### [kubernetes_version.go](../../../migrate/src/model/kubernetes_version.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `KubernetesVersion` | 構造体 | Kubernetes のバージョンのうち、範囲の判断に使うメジャーとマイナー |
| `NewKubernetesVersion` | 関数 | /version の gitVersion から KubernetesVersion を作る |
| `KubernetesVersion.CheckSupported` | メソッド | 動かせる範囲の中のバージョンかを確かめる |

## migrate/src/repository

migrate が使う DB の操作を持つ

### [cluster.go](../../../migrate/src/repository/cluster.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `ClusterRepository` | 構造体 | cluster テーブル(DB とクラスタの組み合わせの記録)を扱う |
| `NewClusterRepository` | 関数 | ClusterRepository を作る |
| `ClusterRepository.RecordIfEmpty` | メソッド | まだ記録が無ければクラスタを記録する |
| `ClusterRepository.Verify` | メソッド | 記録したクラスタと今のクラスタが同じかを確かめる |

### [migration.go](../../../migrate/src/repository/migration.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `MigrationRepository` | 構造体 | 番号付きの SQL(migration パッケージに埋め込んだもの)を DB に適用する |
| `NewMigrationRepository` | 関数 | MigrationRepository を作る |
| `MigrationRepository.Up` | メソッド | まだ適用していない SQL を、番号の順にすべて適用する |

## migrate/src/service

migrate の手順を組み立てる

### [migrate.go](../../../migrate/src/service/migrate.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `Migrator` | interface | DB にマイグレーションを適用する(migration.Up を包む) |
| `VersionReader` | interface | つないでいる Kubernetes のバージョン(gitVersion)を返す |
| `ClusterIdentifier` | interface | つないでいるクラスタの ID を返す |
| `ClusterRecorder` | interface | DB とクラスタの組み合わせを記録し、確かめる |
| `MigrateService` | 構造体 | runner、reconciler、watcher、logger より先に1回だけ動かす初期化の手順 |
| `NewMigrateService` | 関数 | MigrateService を作る |
| `MigrateService.Run` | メソッド | 初期化の手順を順に行う |
| `MigrateService.checkKubernetesVersion` | メソッド | Kubernetes のバージョンを読み、動かせる範囲の中かを確かめる |
