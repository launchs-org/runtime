#!/usr/bin/env python3
"""Stop hook: Go のファイルを変えたまま終わろうとしたら、task check:changed を通すよう促す。

なぜ: 編集のたびの確認(after_edit.py)は1ファイルずつなので、パッケージをまたぐ崩れや
テストの失敗は、最後に全体を確かめないと見逃す。人が確かめ忘れても、ここで止める。

無限に止め続けないよう、すでに Stop hook で止められた後(stop_hook_active)は何もしない。
"""
import glob
import json
import os
import re
import subprocess
import sys


def changed_go_files(root):
    """作業ツリーで変わっている(ステージ済み、未追跡も含む)Go のファイルを返す。"""
    result = subprocess.run(
        ["git", "status", "--porcelain", "-uall"], cwd=root, capture_output=True, text=True, check=False
    )
    files = []
    for line in result.stdout.splitlines():
        path = line[3:].strip().strip('"')
        if path.endswith((".go", "go.mod", "go.sum")):
            files.append(path)
    return files


def changed_source_files(root):
    """作業ツリーで変わっている、サービスの src/ の下のファイルを返す。"""
    result = subprocess.run(
        ["git", "status", "--porcelain", "-uall"], cwd=root, capture_output=True, text=True, check=False
    )
    paths = [line[3:].strip().strip('"') for line in result.stdout.splitlines()]
    return [path for path in paths if re.match(r"^[a-z]+/src/", path)]


def unapproved_spec(root):
    """今のブランチの仕様書が、承認済みでも完了でもなければ、その名前を返す。無ければ None。"""
    branch = subprocess.run(
        ["git", "branch", "--show-current"], cwd=root, capture_output=True, text=True, check=False
    ).stdout.strip()
    if not branch:
        return None
    for path in sorted(glob.glob(os.path.join(root, "dev-docs", "specs", "*.md"))):
        if os.path.basename(path) == "template.md":
            continue
        with open(path, encoding="utf-8") as handle:
            head = handle.read(800)
        state = re.search(r"状態[::]\s*(.+)", head)
        owner = re.search(r"ブランチ[::]\s*`([^`]+)`", head)
        if state and owner and owner.group(1) == branch and not re.search("承認済み|完了", state.group(1)):
            return os.path.basename(path)
    return None


def spec_reason(root):
    """承認前の仕様書のブランチで src/ を変えていれば、止める理由を返す。"""
    files = changed_source_files(root)
    spec = unapproved_spec(root) if files else None
    if not spec:
        return None
    return (
        f"仕様書 {spec} がまだ承認されていないのに、サービスの src/ を変えています"
        "(dev-docs/review.md の2: 承認されるまで実装を始めない)。仕様書の承認を受けるか、変更を戻してください。変えたファイル: "
        + ", ".join(files[:10])
    )


def decide(payload, root):
    """止めるべきなら、Claude に返す JSON(辞書)を返す。止めなくてよければ None。"""
    if payload.get("stop_hook_active"):
        return None
    reason = spec_reason(root)
    if reason:
        return {"decision": "block", "reason": reason}
    files = changed_go_files(root)
    if not files:
        return None
    marker = os.path.join(root, ".tools", "last-check-ok")
    if os.path.exists(marker) and all(
        os.path.getmtime(os.path.join(root, name)) <= os.path.getmtime(marker)
        for name in files
        if os.path.exists(os.path.join(root, name))
    ):
        return None
    return {
        "decision": "block",
        "reason": "Go のファイルを変えたまま、task check:changed をまだ通していません。"
        "終わる前に task check:changed を実行し、失敗があれば直してください。変えたファイル: "
        + ", ".join(files[:10]),
    }


def main():
    try:
        payload = json.load(sys.stdin)
    except json.JSONDecodeError:
        payload = {}
    root = os.environ.get("CLAUDE_PROJECT_DIR", os.getcwd())
    result = decide(payload, root)
    if result:
        print(json.dumps(result, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
