#!/usr/bin/env python3
"""Stop hook: Go のファイルを変えたまま終わろうとしたら、task check を通すよう促す。

なぜ: 編集のたびの確認(after_edit.py)は1ファイルずつなので、パッケージをまたぐ崩れや
テストの失敗は、最後に全体を確かめないと見逃す。人が確かめ忘れても、ここで止める。

無限に止め続けないよう、すでに Stop hook で止められた後(stop_hook_active)は何もしない。
"""
import json
import os
import subprocess
import sys


def changed_go_files(root):
    """作業ツリーで変わっている(ステージ済み、未追跡も含む)Go のファイルを返す。"""
    result = subprocess.run(
        ["git", "status", "--porcelain"], cwd=root, capture_output=True, text=True, check=False
    )
    files = []
    for line in result.stdout.splitlines():
        path = line[3:].strip().strip('"')
        if path.endswith((".go", "go.mod", "go.sum")):
            files.append(path)
    return files


def decide(payload, root):
    """止めるべきなら、Claude に返す JSON(辞書)を返す。止めなくてよければ None。"""
    if payload.get("stop_hook_active"):
        return None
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
        "reason": "Go のファイルを変えたまま、task check をまだ通していません。"
        "終わる前に task check を実行し、失敗があれば直してください。変えたファイル: "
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
