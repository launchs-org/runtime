#!/usr/bin/env python3
"""変えたファイルから、確かめる範囲(モジュール、E2E のテスト)を決める(task check:changed と CI)。

なぜ: 小さな変更でも全部を確かめると、待ち時間が長いため。
決め方: 影響の範囲がはっきり分かるものだけを絞り、分からないものが1つでもあれば全部にする。
絞ったことで見逃したものは、main に入った後の CI(いつも全部を流す)が見つける。

使い方:
  tools/affected.py modules          確かめる Go のモジュール(空白区切り)
  tools/affected.py e2e              E2E: none(要らない)、all(全部)、go test -run に渡す正規表現のどれか
  tools/affected.py touched 正規表現  当てはまるファイルを変えていれば yes、いなければ no

比べる相手は環境変数 AFFECTED_BASE(既定は origin/main との分かれ目)。まだコミットしていないものも含む。
"""
import os
import re
import subprocess
import sys

# ほかのモジュールを使わない(= 変えても、ほかに影響しない)モジュール
LEAF_MODULES = ["migrate/src", "runner/src", "reconciler/src", "watcher/src", "logger/src", "tools/checks", "e2e"]
ALL_MODULES = ["shared", "migrate/migration", *LEAF_MODULES]
# 変えると、使っている側も確かめるモジュール(各 go.mod の replace と同じ)
SERVICES = ["migrate/src", "runner/src", "reconciler/src", "watcher/src", "logger/src"]
DEPENDENTS = {"shared": SERVICES, "migrate/migration": ["shared", *SERVICES]}
# 変えると、どのモジュールの結果も変わりうるもの
GLOBAL_FILES = re.compile(r"^(Taskfile\.yml|\.golangci\.yml|compose\.yaml|tools/(each_module\.sh|affected\.py)|\.github/)")

# いつも流す E2E(起動して、Tenant と Workload を作り、デプロイできる)
SMOKE = ["TestRunner_", "TestTenant_CreateBecomesReady", "TestWorkload_Lifecycle", "TestDeploy_VersionsAndRollback"]
# ファイル名の先頭と、その機能の E2E。ここに無い名前(workload、tenant など、ほかの機能の土台)は全部を流す
FEATURES = {
    "volume": ["TestVolume_"],
    "route": ["TestRoute_"],
    "job": ["TestJob_", "TestVolume_JobThenDelete", "TestHistory_Job"],
    "log": ["TestLogs", "TestObservability_"],
    "history": ["TestHistory_", "TestDowntime_WatcherKilled"],
    "instance_exit": ["TestHistory_", "TestDowntime_WatcherKilled"],
    "api_key": ["TestAPIKey_"],
    "cleanup": ["TestCleanup_"],
    "manifest_migration": ["TestDowntime_ManifestMigration"],
}
# どの機能を足しても触る、組み立てと設定。機能のファイルと一緒に変えたときは、絞るのを妨げない
WIRING = re.compile(r"^[a-z]+/src/(wire\.go|config/[a-z_]+\.go)$")
# tools/ の中でも、E2E の流し方を決めるもの。壊れると E2E が流れなくなるので、変えたら全部を流す
E2E_TOOLS = re.compile(r"^tools/(affected|e2e_shard)\.py$")
# E2E の結果に関わらないもの
NO_E2E = re.compile(r"(\.md|\.http|\.drawio)$|^(dev-docs|\.claude|\.githooks|tools)/|^[a-z]+/docs/|^\.golangci\.yml$")


def modules(files):
    """確かめるモジュールを、決まった順番で返す。"""
    if any(GLOBAL_FILES.match(path) for path in files):
        return ALL_MODULES
    found = set()
    for path in files:
        for module in ALL_MODULES:
            if path.startswith(module + "/"):
                found.update([module, *DEPENDENTS.get(module, [])])
    return [module for module in ALL_MODULES if module in found]


def e2e_of(path, read):
    """1つのファイルのための E2E を返す。空は「要らない」、None は「全部」。"""
    if E2E_TOOLS.match(path):
        return None
    if NO_E2E.search(path):
        return []
    if path.startswith("e2e/"):
        # テストのあるファイルはそのテストだけ。補助のファイルは、どのテストも使うので全部
        return [name + "$" for name in re.findall(r"^func (Test\w+)\(", read(path), re.M) if name != "TestMain"] or None
    if path.endswith("_test.go") or "/testdata/" in path:
        return []
    if path.startswith(("logger/src/", "fluent-bit/")):
        return FEATURES["log"]
    # 機能ごとに分けたパッケージ(src/volume/service/... など)は、中のどのファイルでもその機能だけ
    packaged = re.match(r"^[a-z]+/src/([a-z_]+)/(?:controller|service|model|repository|cluster)/[a-z_]+\.go$", path)
    if packaged:
        return FEATURES.get(packaged.group(1))
    layered = re.match(r"^[a-z]+/src/(?:controller|service|model|repository|cluster)/([a-z_]+)\.go$", path)
    if layered:
        for prefix, tests in FEATURES.items():
            if re.match(prefix + r"(_|$)", layered.group(1)):
                return tests
    return None


def e2e(files, read):
    """流す E2E を返す(none、all、正規表現)。"""
    wiring = [path for path in files if WIRING.match(path)]
    tests = []
    for path in files:
        if path in wiring:
            continue
        found = e2e_of(path, read)
        if found is None:
            return "all"
        tests += found
    if not tests:
        # 組み立てや設定だけの変更は、どの機能に関わるか分からない
        return "all" if wiring else "none"
    return "^(" + "|".join(sorted(set(tests + SMOKE))) + ")"


def git(*arguments):
    """git を動かして、出力の行を返す。"""
    result = subprocess.run(["git", "-c", "core.quotepath=off", *arguments], capture_output=True, text=True, check=True)
    return result.stdout.splitlines()


def changed_files():
    """比べる相手から変わったファイル(消したもの、名前を変える前のもの、未追跡のものも含む)を返す。"""
    base = os.environ.get("AFFECTED_BASE") or git("merge-base", "origin/main", "HEAD")[0]
    files = git("diff", "--name-only", "--no-renames", base) + git("ls-files", "--others", "--exclude-standard")
    return sorted(set(files))


def read_file(path):
    """ファイルの中身を返す。消したファイルは空。"""
    if not os.path.exists(path):
        return ""
    with open(path, encoding="utf-8") as handle:
        return handle.read()


def main(arguments):
    """引数に合う範囲を出す。"""
    os.chdir(os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))
    try:
        files = changed_files()
    except (subprocess.CalledProcessError, IndexError) as error:
        # 比べる相手が分からないときに「変更なし」とみなすと、確かめずに通ってしまう
        print(f"変えたファイルを調べられないので、全部を確かめます: {error}", file=sys.stderr)
        files = ["Taskfile.yml"]
        if arguments[:1] == ["touched"]:
            print("yes")
            return 0
    if arguments == ["modules"]:
        print(" ".join(modules(files)))
    elif arguments == ["e2e"]:
        print(e2e(files, read_file))
    elif len(arguments) == 2 and arguments[0] == "touched":
        print("yes" if any(re.search(arguments[1], path) for path in files) else "no")
    else:
        print(__doc__, file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
