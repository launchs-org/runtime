#!/usr/bin/env python3
"""Go のテストの一覧(名前と、確かめること)を Markdown で作る(task test:list)。

なぜ: 段階ごとの報告書(dev-docs/reports/)に、どんなテストがあるかを載せるため。手で写すと、
テストを足したときに抜けるので、テストの関数のコメントから作る。
"""
import collections
import os
import re
import sys

SKIP = {".git", ".tools", ".k3s", ".claude"}
FUNCTION = re.compile(r"((?:^//.*\n)*)^func (Test\w+)\(test \*testing\.T\)", re.M)


def describe(name, comment):
    """関数のコメントを1行にし、先頭の「<名前> は、」を除く。"""
    lines = [line[2:].strip() for line in comment.splitlines() if "nolint" not in line]
    text = re.sub(rf"^{name}\s*は、?\s*", "", " ".join(lines))
    return text.replace("|", "/") or "(コメント無し。名前のとおり)"


def collect(root):
    """パッケージごとに、テストの (名前, 説明, DB を使うか) を集める。"""
    groups = collections.OrderedDict()
    for folder, folders, files in os.walk(root):
        folders[:] = sorted(name for name in folders if name not in SKIP)
        for file in sorted(files):
            if not file.endswith("_test.go"):
                continue
            with open(os.path.join(folder, file), encoding="utf-8") as handle:
                source = handle.read()
            uses_db = source.startswith("//go:build dbtest")
            for match in FUNCTION.finditer(source):
                if match.group(2) != "TestMain":
                    item = (match.group(2), describe(match.group(2), match.group(1)), uses_db)
                    groups.setdefault(os.path.relpath(folder, root), []).append(item)
    return groups


def render(groups):
    """一覧を Markdown にする。"""
    total = sum(len(items) for items in groups.values())
    database = sum(1 for items in groups.values() for item in items if item[2])
    out = ["# テストの一覧", "",
           "`task test:list` が、テストの関数のコメントから作る。手で直さない。", "",
           f"Go のテストの関数は {total} 本。うち E2E(検証用の k3s)が {len(groups.get('e2e', []))} 本、"
           f"本物の PostgreSQL を使うものが {database} 本。1本の中で、表の形で多くのケースを確かめるものが多い。",
           "品質の仕組み(hooks、lint の設定、サービスを足す道具)のテストは Python で、ここには入らない(`dev-docs/testing.md`)。"]
    for package, items in groups.items():
        out += ["", f"## {package}({len(items)} 本)", "", "| テスト | 確かめること | DB |", "|---|---|---|"]
        out += [f"| `{name}` | {text} | {'使う' if uses_db else ''} |" for name, text, uses_db in items]
    return "\n".join(out) + "\n"


if __name__ == "__main__":
    REPOSITORY = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    with open(os.path.join(REPOSITORY, "dev-docs", "reports", "tests.md"), "w", encoding="utf-8") as target:
        target.write(render(collect(REPOSITORY)))
    sys.exit(0)
