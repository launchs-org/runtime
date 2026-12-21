#!/usr/bin/env python3
"""Claude Code の PostToolUse(Edit / Write)で動かす。

Go のファイルを編集したら、その場で整形(gofmt、goimports)し、golangci-lint と
tools/checks(1文字の名前、ディレクトリの形)を当てる。問題があれば終了コード 2 で
stderr に書き、Claude に直させる。コミットの前ではなく編集のたびに確かめるのは、
問題を作った直後に直すほうが、まとめて直すより手戻りが小さいため。
"""
import json
import os
import subprocess
import sys

ROOT = os.environ.get("CLAUDE_PROJECT_DIR") or os.getcwd()
TOOLS_BIN = os.path.join(ROOT, ".tools", "bin")
# モジュールと同じ Go で動かす(Taskfile.yml の GO_TOOLCHAIN と同じ値)
ENV = dict(os.environ, GOTOOLCHAIN="go1.27.5")


def module_dir(path: str) -> str | None:
    """path を含む Go のモジュール(go.mod のあるディレクトリ)を返す。"""
    current = os.path.dirname(path)
    while current.startswith(ROOT):
        if os.path.exists(os.path.join(current, "go.mod")):
            return current
        parent = os.path.dirname(current)
        if parent == current:
            break
        current = parent
    return None


def main() -> int:
    payload = json.load(sys.stdin)
    path = (payload.get("tool_response") or {}).get("filePath") or (payload.get("tool_input") or {}).get("file_path") or ""
    path = os.path.abspath(path)
    if not path.endswith(".go") or not path.startswith(ROOT + os.sep) or not os.path.exists(path):
        return 0
    module = module_dir(path)
    if module is None:
        return 0

    lint = os.path.join(TOOLS_BIN, "golangci-lint")
    checks = os.path.join(TOOLS_BIN, "checks")
    if not (os.path.exists(lint) and os.path.exists(checks)):
        print("開発の道具がありません。task tools:install を実行してください", file=sys.stderr)
        return 2

    relative = os.path.relpath(path, module)
    # 整形はファイルを書き換えるだけなので、結果は見ない(直せないものは lint が指摘する)
    subprocess.run([lint, "fmt", relative], cwd=module, env=ENV, capture_output=True, timeout=120)

    problems = []
    package = "./" + os.path.relpath(os.path.dirname(path), module)
    result = subprocess.run([lint, "run", package], cwd=module, env=ENV, capture_output=True, text=True, timeout=300)
    if result.returncode != 0:
        problems.append("golangci-lint:\n" + (result.stdout + result.stderr).strip())
    result = subprocess.run([checks, "rules", ROOT], cwd=ROOT, env=ENV, capture_output=True, text=True, timeout=120)
    if result.returncode != 0:
        problems.append("tools/checks:\n" + (result.stdout + result.stderr).strip())

    if problems:
        print(f"{os.path.relpath(path, ROOT)} を編集した後の確認で、決まりに合わないものがあります。直してください。\n\n" + "\n\n".join(problems), file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
