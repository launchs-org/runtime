#!/usr/bin/env python3
"""SessionStart hook: 作業の始めに、今の状態を Claude に見せる。

なぜ: 会話が切れて続きから始めるとき、ブランチ、道具、git の hooks、承認待ちの仕様書を
思い出し直さずに、同じ前提で作業を続けられるようにする。
"""
import glob
import json
import os
import re
import subprocess
import sys


def git(root, *args):
    """git を実行して標準出力を返す。失敗したら空文字。"""
    result = subprocess.run(["git", *args], cwd=root, capture_output=True, text=True, check=False)
    return result.stdout.strip()


def pending_specs(root):
    """承認待ち(状態が「承認済み」以外)の仕様書の名前を返す。"""
    names = []
    for path in sorted(glob.glob(os.path.join(root, "dev-docs", "specs", "[0-9a-z]*.md"))):
        if os.path.basename(path) == "template.md":
            continue
        with open(path, encoding="utf-8") as handle:
            head = handle.read(600)
        match = re.search(r"状態[::]\s*(.+)", head)
        if match and "承認済み" not in match.group(1):
            names.append(os.path.basename(path))
    return names


def build_message(root):
    """Claude に渡す、状態の説明文を作る。"""
    lines = []
    branch = git(root, "branch", "--show-current")
    lines.append(f"ブランチ: {branch or '(不明)'}")
    if branch == "main":
        lines.append("警告: main の上です。main には直接コミットできません。ブランチを切ってください。")
    if not os.path.exists(os.path.join(root, ".tools", "bin", "golangci-lint")):
        lines.append("道具(.tools/bin)が無いようです。task tools:install を実行してください。")
    hooks_path = git(root, "config", "core.hooksPath")
    if hooks_path != ".githooks":
        lines.append("git の hooks が有効ではありません。task hooks:install を実行してください。")
    specs = pending_specs(root)
    if specs:
        lines.append("承認待ちの仕様書: " + ", ".join(specs) + "(承認されるまで実装を始めない)")
    return "\n".join(lines)


def main():
    root = os.environ.get("CLAUDE_PROJECT_DIR", os.getcwd())
    output = {
        "hookSpecificOutput": {
            "hookEventName": "SessionStart",
            "additionalContext": build_message(root),
        }
    }
    print(json.dumps(output, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
