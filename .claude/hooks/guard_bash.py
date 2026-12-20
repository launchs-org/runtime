#!/usr/bin/env python3
"""Claude Code の PreToolUse(Bash)で動かす。取り返しのつかない操作と、決まりを飛ばす操作を断る。

断るもの(理由は dev-docs/review.md の「ハーネス」):
- 検証用の k3s 以外への kubectl(kubeconfig の current-context は実クラスタのことがある)
- main への commit、merge、push(main には PR を通して、人がマージする)
- force push、--no-verify、git の hooks の場所の変更(確認を飛ばさない)
- .k3s、.env、.tools の git add と、git add -f(秘密の値と道具をコミットしない)
"""
import json
import os
import re
import subprocess
import sys

ROOT = os.environ.get("CLAUDE_PROJECT_DIR") or os.getcwd()
PROTECTED = ("main", "master")


def deny(reason: str) -> int:
    print(json.dumps({
        "hookSpecificOutput": {
            "hookEventName": "PreToolUse",
            "permissionDecision": "deny",
            "permissionDecisionReason": reason,
        }
    }, ensure_ascii=False))
    return 0


def current_branch() -> str:
    result = subprocess.run(["git", "rev-parse", "--abbrev-ref", "HEAD"], cwd=ROOT, capture_output=True, text=True)
    return result.stdout.strip()


def main() -> int:
    payload = json.load(sys.stdin)
    command = (payload.get("tool_input") or {}).get("command") or ""
    # 1つのコマンドの中に複数の命令があっても見られるよう、区切りで分ける
    parts = [part.strip() for part in re.split(r"&&|\|\||;|\n|\|", command) if part.strip()]

    for part in parts:
        # kubectl は、検証用の k3s のコンテナの中か、.k3s の kubeconfig を指定したときだけ
        # 命令の先頭(環境変数の指定と sudo の後)にあるときだけ見る。grep kubectl などは対象外。
        # docker compose exec k3s kubectl は k3s のコンテナの中で動くので、先頭ではなく対象外になる
        if re.match(r"^(\w+=\S*\s+)*(sudo\s+)?(\S*/)?kubectl(\s|$)", part):
            if ".k3s/kubeconfig" not in part:
                return deny("kubectl は検証用の k3s にだけ使います(task k3s:kubectl -- ... か --kubeconfig .k3s/kubeconfig.host)。"
                            "kubeconfig の current-context は実クラスタのことがあるため")

        if not re.search(r"(^|\s)git(\s|$)", part):
            continue
        if "--no-verify" in part or re.search(r"\bcommit\b.*\s-n(\s|$)", part):
            return deny("--no-verify で git の hooks(task check:commit)を飛ばさないでください。失敗したら直してからコミットします")
        if re.search(r"core\.hooksPath", part) and ".githooks" not in part:
            return deny("git の hooks の場所(core.hooksPath)は .githooks から変えません")
        if re.search(r"\bpush\b", part):
            if re.search(r"(\s--force(-with-lease)?\b|\s-f(\s|$)|\s\+\S)", part):
                return deny("force push はしません。履歴を書き換えずに、直すコミットを足します")
            if re.search(r"\bpush\b.*(\s|:)(main|master)(\s|$)", part) or (
                re.search(r"\bpush\s*$|\bpush\s+(-u\s+)?origin\s*$", part) and current_branch() in PROTECTED):
                return deny("main には直接 push しません。ブランチを push して PR を作り、マージは人が行います")
        if re.search(r"\b(commit|merge|cherry-pick|revert|rebase)\b", part) and current_branch() in PROTECTED:
            return deny("main の上では commit、merge などをしません。ブランチ(サービス名/機能名)を切ってから作業します")
        if re.search(r"\badd\b", part):
            if re.search(r"\badd\b.*(\s-f(\s|$)|--force)", part):
                return deny("git add -f はしません。.gitignore にあるものは、コミットしてはいけないものです")
            if re.search(r"(\.k3s|\.env(\s|$|\.)|\.tools/|kubeconfig)", part):
                return deny(".k3s、.env、.tools、kubeconfig はコミットしません(鍵と道具のため)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
