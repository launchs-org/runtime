<!-- task docs:code がコードのコメントから作る。手で直さず、コードのコメントを直して作り直す。 -->

# tools のコード

最終更新: 2026-12-27 01:37 JST

[← コードの索引](README.md)

- [tools/checks](#toolschecks)

## tools/checks

checks は、golangci-lint では確かめられない決まり事(dev-docs/rules.md)を確かめる

### [codeindex.go](../../../tools/checks/codeindex.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `indexGroup` | 構造体 | 1つの文書にまとめるコードの範囲 |
| `indexEntry` | 構造体 | 一覧の1行(型か関数) |
| `writeCodeIndex` | 関数 | サービスごとの関数の一覧と、その目次を作る |
| `writeDocument` | 関数 | 文書を1つ、更新日時を付けて書く |
| `goSources` | 関数 | ディレクトリの下の、テストでない Go のファイルを、ディレクトリごとにまとめて返す(リポジトリの根からの経路) |
| `renderGroup` | 関数 | 1つの範囲の文書を組み立て、文書、ファイルの数、型と関数の数を返す |
| `renderEntries` | 関数 | 1つのファイルの型と関数を表にする |
| `fileEntries` | 関数 | 1つのファイルの型と関数を、書かれた順に返す |
| `typeEntries` | 関数 | 宣言の中の型を返す(定数、変数、import は載せない) |
| `receiverName` | 関数 | レシーバーの型の名前を返す(ポインターと型引数は除く) |
| `packageSummary` | 関数 | ディレクトリのパッケージの説明の、最初の文を返す |
| `summarize` | 関数 | コメントの最初の文を、表に入る1行にする |
| `firstSentence` | 関数 | 最初の「。」までを返す |
| `headingAnchor` | 関数 | GitHub が見出しに付けるアンカーを返す |

### [columns.go](../../../tools/checks/columns.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `columnWriters` | 型 | テーブルごとの、列を書いてよいサービスの一覧(dev-docs/database.md の「書く」の列) |
| `readColumnWriters` | 関数 | database.md の表から、列ごとに書いてよいサービスを読む |
| `splitRow` | 関数 | 表の1行をセルに分ける |
| `indexOf` | 関数 | items の中の target の位置を返す |
| `recordWriters` | 関数 | 1行分(「`a` / `b`」のように複数の列を持つこともある)の書くサービスを記録する |
| `checkColumnWriters` | 関数 | 各サービスの repository にある、テーブルの行の構造体(TableName メソッドを持つもの)が、そのサービスが書いてよい列だけを持つかを確かめる |
| `checkRowStructs` | 関数 | 1つのファイルの、行の構造体の列を確かめる |
| `checkRowField` | 関数 | 行の構造体の1つのフィールドが、書いてよい列かを確かめる |
| `tableNames` | 関数 | TableName() が文字列を返す型を探し、型の名前からテーブルの名前への対応を返す |
| `receiverTypeName` | 関数 | メソッドのレシーバーの型の名前(ポインターは外す)を返す |
| `columnName` | 関数 | フィールドが対応する列の名前を返す |
| `reflectTag` | 関数 | 構造体のタグから key の値を取り出す(reflect.StructTag の Get と同じ) |

### [coverage.go](../../../tools/checks/coverage.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `isCoveredName` | 関数 | カバレッジの下限を求めるパッケージ名(model か service)かを返す |
| `checkCoverage` | 関数 | `go test -cover` の出力を読み、model と service のパッケージが下限を下回っていないか、テストが無くないかを確かめる |
| `isCoveredLayer` | 関数 | パッケージが下限を求める層(model、service)かを返す |

### [dockerfile.go](../../../tools/checks/dockerfile.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `checkDockerfiles` | 関数 | すべてのサービスの Dockerfile が、同じ形で、再現できる作りかを確かめる |
| `checkDockerfileBase` | 関数 | 1つの Dockerfile のベースイメージとステージを確かめる |
| `dockerfileShape` | 関数 | Dockerfile を比べるために、コメント、空行、サービスごとに違う行を除き、サービスの名前を置き換える |
| `readGoVersion` | 関数 | shared/go.mod の Go の版を返す |

### [docrefs.go](../../../tools/checks/docrefs.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `checkDocReferences` | 関数 | CLAUDE.md と dev-docs の文書が指すファイルが実在するかを確かめる |
| `referenceExists` | 関数 | 経路がリポジトリの根の下か、どれかのサービスの下に実在するかを返す |
| `checkDocumentReferences` | 関数 | 1つの文書の中の経路を確かめる |

### [docsize.go](../../../tools/checks/docsize.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `checkAlwaysReadSize` | 関数 | Claude が毎回読む文書が長くなりすぎていないかを確かめる |

### [features.go](../../../tools/checks/features.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `featureOf` | 関数 | パッケージの経路(サービスの src からの相対)が、機能の層なら、機能と層を返す |
| `checkFeatureImports` | 関数 | 機能どうしが直接つながっていないかを確かめる |
| `featureImportProblem` | 関数 | パッケージ directory が、同じサービスの target を使ってはいけない理由を返す |

### [main.go](../../../tools/checks/main.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `isSkippedDir` | 関数 | Go のコードを探さないディレクトリかを返す |
| `finding` | 構造体 | 決まりに合わなかった1か所 |
| `main` | 関数 | 引数のコマンド(rules、coverage、codeindex)を動かし、指摘があれば場所と理由を出して 1 で終わる |
| `run` | 関数 | リポジトリの根から、すべての決まりを確かめる |
| `checkSingleFiles` | 関数 | 決まったファイルだけを読む確認(毎回読む文書の大きさ、seccomp のプロファイル)をまとめて行う |

### [names.go](../../../tools/checks/names.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `nameChecker` | 構造体 | 1つの Go のファイルで、1文字の名前の宣言を集める |
| `checkShortNames` | 関数 | 1つの Go のファイルで、1文字の名前を宣言しているところを探す |
| `nameChecker.report` | メソッド | 名前が1文字なら指摘に足す |
| `nameChecker.reportFields` | メソッド | 引数や構造体のフィールドの名前を確かめる |
| `nameChecker.visit` | メソッド | 構文木の1つの節について、名前を宣言する場所なら確かめる |
| `nameChecker.visitVariable` | メソッド | 変数を宣言する節(var、:=、range、type switch)の名前を確かめる |
| `nameChecker.visitSignature` | メソッド | 関数の引数と戻り値の名前を確かめる |
| `nameChecker.reportIdents` | メソッド | 式の並びのうち、名前のものを確かめる |

### [seccomp.go](../../../tools/checks/seccomp.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `checkSeccomp` | 関数 | ノードに置くプロファイルが OCI の形式で、ビルドに要らない危ないシステムコールを許さないことを確かめる |

### [services.go](../../../tools/checks/services.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `readServices` | 関数 | リポジトリの根の services.txt から、サービスの一覧を読む |
| `checkLayout` | 関数 | 各サービスのディレクトリの形を確かめる |
| `registration` | 構造体 | サービスを足したときに、足し忘れてはいけない場所と、その確かめ方 |
| `registrations` | 関数 | サービスの足し忘れを確かめる場所の一覧 |
| `checkRegistrations` | 関数 | services.txt のサービスが、compose、Taskfile、architecture.md に足されているかを確かめる |

### [source.go](../../../tools/checks/source.go)

| 名前 | 種類 | 何をするか |
|---|---|---|
| `isLayerPackage` | 関数 | 公開する関数をコンストラクタ(New...)だけにする層のパッケージ名かを返す |
| `packageComments` | 構造体 | パッケージごとに、パッケージのコメントがあるかを覚える |
| `newPackageComments` | 関数 | 空の packageComments を作る |
| `packageComments.findings` | メソッド | パッケージのコメントが無いディレクトリを指摘にする |
| `checkSource` | 関数 | 1つの Go のファイルで、コメント、行数、層の公開関数、テストの名前、DB のテストのタグを確かめる |
| `packageComments.record` | メソッド | 1つのファイルを見て、ディレクトリのパッケージのコメントの状況を覚える |
| `checkFileLength` | 関数 | ファイルの行数が上限を超えていないかを確かめる |
| `checkDeclarations` | 関数 | 型と関数のコメントと、層のパッケージの公開関数を確かめる |
| `checkTypeComments` | 関数 | 型の宣言のコメントを確かめる(type ( ... ) のまとまりも見る) |
| `checkComment` | 関数 | コメントがあり、名前で始まっていることを確かめる(godoc の形) |
| `checkTestFile` | 関数 | テストの名前と、DB のテストの build タグを確かめる |
| `usesTestDatabase` | 関数 | 使い捨てのデータベース(testdb)を import しているファイルかを返す |
| `hasBuildTag` | 関数 | ファイルの先頭の //go:build 行に、タグが入っているかを返す |
| `isGenerated` | 関数 | 生成されたコード(Code generated ... DO NOT EDIT.)かを返す |
