#!/usr/bin/env python3
"""PostToolUse hook: runner の controller を直したのに API の文書が変わっていなければ、思い出させる。

なぜ: API を足したり変えたりしたら openapi.yaml と api.http も直す決まり(dev-docs/rules.md)だが、
コードの編集に集中していると直し忘れる。編集の直後に、まだ変わっていない文書を名指しで知らせる。
知らせるだけで、編集は止めない(controller の直しがすべて API の変更とは限らないため)。
"""
import json
import os
import re
import subprocess
import sys

DOCUMENTS = ("runner/docs/openapi.yaml", "runner/docs/api.http")
CONTROLLER = re.compile(r"(^|/)runner/src/(?:[a-z_]+/)?controller/[^/]+\.go$")


def is_controller_source(path):
    """runner の controller の、テストではない Go のファイルか。"""
    return bool(CONTROLLER.search(path)) and not path.endswith("_test.go")


def untouched_documents(root):
    """作業ツリーで、まだ変わっていない API の文書を返す。"""
    result = subprocess.run(
        ["git", "status", "--porcelain", "--", *DOCUMENTS],
        cwd=root, capture_output=True, text=True, check=False,
    )
    changed = {line[3:].strip() for line in result.stdout.splitlines()}
    return [name for name in DOCUMENTS if name not in changed]


def decide(payload, root):
    """知らせる内容(Claude に返す JSON の辞書)を返す。知らせなくてよければ None。"""
    path = (payload.get("tool_input") or {}).get("file_path", "")
    if not is_controller_source(path):
        return None
    pending = untouched_documents(root)
    if not pending:
        return None
    message = (
        "runner の controller を変えました。API を足したか変えたなら、次の文書も直してください(dev-docs/rules.md): "
        + ", ".join(pending)
    )
    return {"hookSpecificOutput": {"hookEventName": "PostToolUse", "additionalContext": message}}


def main():
    try:
        payload = json.load(sys.stdin)
    except json.JSONDecodeError:
        return 0
    result = decide(payload, os.environ.get("CLAUDE_PROJECT_DIR", os.getcwd()))
    if result:
        print(json.dumps(result, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
