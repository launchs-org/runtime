#!/usr/bin/env python3
"""普段の環境(task up)の設定が、効かない場所に書かれていないかを確かめる。

なぜ: 書く場所を間違えた設定は、黙って既定値になる。隔離(RUNTIME_CLASS_NAME)や接続先(KUBE_CONTEXT)が
気づかないうちに効かなくなると危ないので、起動する前に止める。

  - 根の .env: compose.yaml か Taskfile.yml が読む名前だけ。ほかは、どのサービスにも届かない
  - <サービス>/.env: compose.yaml が値を渡す名前は書けない。compose の値(空のこともある)が勝つ

値は秘密のことがあるので、出すのは名前だけ。
"""
import os
import re
import sys

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
NAME = re.compile(r"^\s*(?:export\s+)?([A-Za-z_]\w*)\s*=", re.M)


def read(path):
    """ファイルの中身を返す。無ければ空。"""
    if not os.path.exists(path):
        return ""
    with open(path, encoding="utf-8") as handle:
        return handle.read()


def problems(root):
    """効かない設定を、直し方と一緒に返す。"""
    compose, taskfile = read(os.path.join(root, "compose.yaml")), read(os.path.join(root, "Taskfile.yml"))
    substituted = set(re.findall(r"\$\{(\w+)", compose))
    known = substituted | set(re.findall(r"\.([A-Z][A-Z0-9_]+)", taskfile))
    found = []
    for name in NAME.findall(read(os.path.join(root, ".env"))):
        # OTel の設定は、サービスごとの .env に書く。COMPOSE_ と DOCKER_ は、compose そのものが読む
        if name not in known and not name.startswith(("COMPOSE_", "DOCKER_")):
            found.append(f".env の {name} は、どのサービスにも届きません。使うサービスの .env(例: runner/.env)に移してください")
    for path in sorted(set(re.findall(r"path: (\w+/\.env)", compose))):
        # compose.yaml が environment で渡す名前(${...} でないもの、例: ADDR も含む)
        fixed = substituted | set(re.findall(r"^\s+([A-Z][A-Z0-9_]+):", compose, re.M))
        for name in NAME.findall(read(os.path.join(root, path))):
            if name in fixed:
                found.append(f"{path} の {name} は、compose.yaml の値が優先されて効きません。リポジトリの根の .env に書いてください")
    return found


def main():
    """効かない設定があれば、名前を出して失敗する。"""
    found = problems(ROOT)
    for message in found:
        print(message, file=sys.stderr)
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main())
