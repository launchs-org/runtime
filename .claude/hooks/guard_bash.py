#!/usr/bin/env python3
"""Claude Code の PreToolUse(Bash)で動かす。取り返しのつかない操作と、決まりを飛ばす操作を断る。

断るもの(理由は dev-docs/review.md の「ハーネス」、テストケースは dev-docs/testing.md の「品質の仕組み」):
- 検証用の k3s と、名指しした検証用の Talos 以外への kubectl と helm(kubeconfig の current-context は実クラスタのことがある)
- main への commit、merge、push(main には PR を通して、人がマージする)
- force push、--no-verify、git の hooks の場所の変更(確認を飛ばさない)
- .k3s、.env、.tools、kubeconfig の git add と、git add -f(秘密の値と道具をコミットしない)

コマンドは shell の書き方どおりに読む。正規表現で文字列を探すだけだと、引用符の中の文
(コミットのメッセージなど)に出てくる kubectl を断ったり、`bash -c "..."` の中を見逃したりするため。
"""
import json
import os
import re
import shlex
import subprocess
import sys

ROOT = os.environ.get("CLAUDE_PROJECT_DIR") or os.getcwd()
PROTECTED = ("main", "master")
PROTECTED_REFS = PROTECTED + tuple("refs/heads/" + name for name in PROTECTED)

# 命令の区切りになる記号。shlex はこれらを単独の字句として切り出す
PUNCTUATION = "();<>|&\n`"
# 前に付けて別の命令を動かすもの。この後ろの語を本当の命令として見る
WRAPPERS = {"sudo", "env", "command", "exec", "nohup", "time", "builtin", "nice", "timeout", "xargs", "watch"}
# 包むものの選択肢のうち、次の語を値として取るもの
WRAPPER_VALUE_OPTIONS = {"-u", "-g", "-n", "-I", "-P", "-L", "-d", "-s", "-E", "-k", "-C"}
SHELLS = {"bash", "sh", "zsh", "dash"}
KUBE_COMMANDS = {"kubectl", "helm"}
# 利用者が launchs の検証に使ってよいと決めた、k3s 以外のクラスタ(2026-12-23)。毎回、名指しさせる
TEST_CONTEXTS = {"admin@home-cluster"}
CONTEXT_OPTIONS = {"--context", "--kube-context"}
ASSIGNMENT = re.compile(r"^[A-Za-z_][A-Za-z0-9_]*=")
# ヒアドキュメントの始まり(<<EOF、<<'EOF'、<<-EOF)。<<< はヒアストリングなので外す
HEREDOC = re.compile(r"(?<!<)<<-?\s*(['\"]?)([A-Za-z_][A-Za-z0-9_]*)\1")

KUBECTL_REASON = ("kubectl と helm は検証用の k3s にだけ使います(task k3s:kubectl -- ... か --kubeconfig .k3s/kubeconfig.host)。"
                  "検証用の Talos には --context admin@home-cluster(helm は --kube-context)を付けます。"
                  "kubeconfig の current-context は実クラスタのことがあるため")
NO_VERIFY_REASON = "--no-verify で git の hooks(task check:commit)を飛ばさないでください。失敗したら直してからコミットします"
HOOKS_PATH_REASON = "git の hooks の場所(core.hooksPath)は .githooks から変えません"
FORCE_PUSH_REASON = "force push はしません。履歴を書き換えずに、直すコミットを足します"
MAIN_PUSH_REASON = "main には直接 push しません。ブランチを push して PR を作り、マージは人が行います"
MAIN_CHANGE_REASON = "main の上では commit、merge などをしません。ブランチ(サービス名/機能名)を切ってから作業します"
FORCE_ADD_REASON = "git add -f はしません。.gitignore にあるものは、コミットしてはいけないものです"
SECRET_ADD_REASON = ".k3s、.env、.tools、kubeconfig はコミットしません(鍵と道具のため)"


def deny(reason: str) -> int:
    print(json.dumps({
        "hookSpecificOutput": {
            "hookEventName": "PreToolUse",
            "permissionDecision": "deny",
            "permissionDecisionReason": reason,
        }
    }, ensure_ascii=False))
    return 0


def current_branch(repo_dir: str | None) -> str:
    """git -C で指定されたリポジトリ(無ければプロジェクト)の今のブランチを返す。"""
    directory = os.path.join(ROOT, repo_dir) if repo_dir else ROOT
    result = subprocess.run(["git", "rev-parse", "--abbrev-ref", "HEAD"], cwd=directory, capture_output=True, text=True)
    return result.stdout.strip()


def strip_heredocs(command: str) -> str:
    """ヒアドキュメントの中身の行を取り除く。中身は命令ではなく文(コミットのメッセージなど)なので。"""
    lines = command.split("\n")
    kept = []
    index = 0
    while index < len(lines):
        line = lines[index]
        kept.append(line)
        index += 1
        for match in HEREDOC.finditer(line):
            delimiter = match.group(2)
            while index < len(lines) and lines[index].strip() != delimiter:
                index += 1
            index += 1  # 終わりの印の行も飛ばす
    return "\n".join(kept)


def tokenize(command: str) -> list[str]:
    """shell の書き方どおりに字句に分ける。引用符の中は1つの語のまま残す。"""
    try:
        lexer = shlex.shlex(command, posix=True, punctuation_chars=PUNCTUATION)
        lexer.whitespace = " \t\r"  # 改行は区切りとして残す
        lexer.whitespace_split = True
        lexer.commenters = ""  # 語の途中の # をコメントにしない(shell と違うため)
        return list(lexer)
    except ValueError:
        # 引用符が閉じていないなど読めないときも、確かめずに通すことはしない。ざっくり切って同じ確認をする
        return [token.strip("'\"") for token in re.findall(r"[^\s;&|()`<>]+|[;&|()`<>\n]+", command)]


def is_separator(token: str) -> bool:
    return token != "" and all(char in PUNCTUATION for char in token)


def segments(tokens: list[str]) -> list[list[str]]:
    """区切り(; && | ( ) ` 改行)で命令ごとに分ける。リダイレクト(> file)の行き先は語から外す。"""
    result: list[list[str]] = [[]]
    skip_next = False
    for token in tokens:
        if skip_next:
            skip_next = False
            continue
        if is_separator(token):
            if "<" in token or ">" in token:
                # > file、2>&1 などは命令の区切りではなく、次の語は行き先(2>&1 の 1 も飛ばしてよい)
                skip_next = True
                continue
            result.append([])
            continue
        result[-1].append(token)
    return [segment for segment in result if segment]


def unwrap(words: list[str]) -> tuple[list[str], dict[str, str]]:
    """前に付いた環境変数の指定と、sudo などの包むものを外し、本当の命令と環境変数を返す。"""
    env: dict[str, str] = {}
    index = 0
    while index < len(words):
        word = words[index]
        if ASSIGNMENT.match(word):
            name, _, value = word.partition("=")
            env[name] = value
            index += 1
            continue
        if os.path.basename(word) in WRAPPERS:
            name = os.path.basename(word)
            index += 1
            while index < len(words) and words[index].startswith("-"):
                index += 2 if words[index] in WRAPPER_VALUE_OPTIONS else 1
            if name == "timeout" and index < len(words):
                index += 1  # timeout 10s kubectl ... の時間
            continue
        break
    return words[index:], env


def check_command(command: str, depth: int = 0) -> str | None:
    """断る理由を返す。通してよければ None。"""
    if depth > 3:
        return None
    for words in segments(tokenize(strip_heredocs(command))):
        reason = check_segment(words, depth)
        if reason:
            return reason
    return None


def check_segment(words: list[str], depth: int) -> str | None:
    words, env = unwrap(words)
    if not words:
        return None
    name = os.path.basename(words[0])
    args = words[1:]

    # bash -c "..." と eval "..." は、中のコマンドも同じように確かめる
    if name in SHELLS:
        for index, arg in enumerate(args):
            if re.fullmatch(r"-[a-zA-Z]*c[a-zA-Z]*", arg) and index + 1 < len(args):
                return check_command(args[index + 1], depth + 1)
        return None
    if name == "eval":
        return check_command(" ".join(args), depth + 1)

    if name in KUBE_COMMANDS:
        return None if uses_test_cluster(args, env) else KUBECTL_REASON
    if name == "git":
        return check_git(args)
    return None


def uses_test_cluster(args: list[str], env: dict[str, str]) -> bool:
    """検証用の k3s の kubeconfig(.k3s/kubeconfig*)か、検証用の Talos の context を指定しているか。"""
    contexts = named_contexts(args)
    if contexts:
        # 2 つ書くと後ろが効くので、全部が検証用であることを確かめる
        return all(context in TEST_CONTEXTS for context in contexts)
    if ".k3s/kubeconfig" in env.get("KUBECONFIG", ""):
        return True
    for index, arg in enumerate(args):
        if arg.startswith("--kubeconfig="):
            return ".k3s/kubeconfig" in arg
        if arg == "--kubeconfig" and index + 1 < len(args):
            return ".k3s/kubeconfig" in args[index + 1]
    return False


def named_contexts(args: list[str]) -> list[str]:
    """--context(helm は --kube-context)で指定した名前をすべて返す。"""
    contexts = []
    for index, arg in enumerate(args):
        if arg == "--":
            break  # kubectl exec ... -- の後ろは、コンテナの中の命令
        option, separator, value = arg.partition("=")
        if option in CONTEXT_OPTIONS:
            contexts.append(value if separator else "".join(args[index + 1:index + 2]))
    return contexts


def check_git(args: list[str]) -> str | None:
    # git の前に付く選択肢(-C <場所>、-c <設定> など)を読み飛ばす
    repo_dir = None
    index = 0
    while index < len(args) and args[index].startswith("-"):
        option = args[index]
        if option in ("-C", "-c", "--git-dir", "--work-tree", "--namespace") and index + 1 < len(args):
            value = args[index + 1]
            if option == "-C":
                repo_dir = value
            if option == "-c" and hooks_path_changed(value):
                return HOOKS_PATH_REASON
            index += 2
            continue
        index += 1
    if index >= len(args):
        return None
    subcommand = args[index]
    rest = args[index + 1:]

    if "--no-verify" in rest:
        return NO_VERIFY_REASON
    if subcommand == "commit" and commit_skips_hooks(rest):
        return NO_VERIFY_REASON
    if subcommand == "config":
        return check_config(rest)
    if subcommand == "push":
        return check_push(rest, repo_dir)
    if subcommand in ("commit", "merge", "rebase", "cherry-pick", "revert", "am") and current_branch(repo_dir) in PROTECTED:
        return MAIN_CHANGE_REASON
    if subcommand == "add":
        return check_add(rest)
    return None


def hooks_path_changed(setting: str) -> bool:
    """git -c core.hooksPath=<値> が .githooks 以外を指すか。"""
    key, _, value = setting.partition("=")
    return key.lower() == "core.hookspath" and value != ".githooks"


def commit_skips_hooks(rest: list[str]) -> bool:
    """git commit の -n(--no-verify の短い形)を探す。-nm のようにまとめた形も見る。"""
    value_options = ("--message", "--file", "--reuse-message", "--reedit-message", "--template", "--author", "--date", "--trailer")
    index = 0
    while index < len(rest):
        token = rest[index]
        index += 1
        if token == "--":
            break
        if token.startswith("--"):
            if token in value_options:
                index += 1  # 値(メッセージなど)は選択肢として読まない
            continue
        if token.startswith("-") and len(token) > 1:
            letters = token[1:]
            for position, letter in enumerate(letters):
                if letter == "n":
                    return True
                if letter in "mFcCt":
                    if position == len(letters) - 1:
                        index += 1  # -m の次の語はメッセージ
                    break
    return False


def check_config(rest: list[str]) -> str | None:
    for index, token in enumerate(rest):
        if token.lower() != "core.hookspath":
            continue
        if "--get" in rest or "--get-all" in rest or (rest and rest[0] == "get"):
            return None  # 読むだけなら変えない
        value = rest[index + 1] if index + 1 < len(rest) else None
        if value != ".githooks" or "--unset" in rest or "--unset-all" in rest:
            return HOOKS_PATH_REASON
    return None


def check_push(rest: list[str], repo_dir: str | None) -> str | None:
    positionals = []
    index = 0
    while index < len(rest):
        token = rest[index]
        index += 1
        if token == "--":
            positionals.extend(rest[index:])
            break
        if token.startswith("--"):
            option = token.split("=", 1)[0]
            if option in ("--force", "--force-with-lease", "--force-if-includes"):
                return FORCE_PUSH_REASON
            if option in ("--all", "--mirror", "--branches"):
                return MAIN_PUSH_REASON  # main も含めて全部送るため
            if option in ("--repo", "--receive-pack", "--exec", "--push-option") and "=" not in token:
                index += 1
            continue
        if token.startswith("-") and len(token) > 1:
            if "f" in token[1:]:
                return FORCE_PUSH_REASON
            if token.endswith("o"):
                index += 1  # -o <値>
            continue
        positionals.append(token)

    refspecs = positionals[1:]  # 1つ目は送り先(origin など)
    if not refspecs:
        # 送るものを書かなければ、今のブランチを送る
        return MAIN_PUSH_REASON if current_branch(repo_dir) in PROTECTED else None
    for refspec in refspecs:
        if refspec.startswith("+"):
            return FORCE_PUSH_REASON
        destination = refspec.rsplit(":", 1)[-1]
        if destination in PROTECTED_REFS:
            return MAIN_PUSH_REASON
        if refspec == "HEAD" and current_branch(repo_dir) in PROTECTED:
            return MAIN_PUSH_REASON
    return None


def check_add(rest: list[str]) -> str | None:
    options_done = False
    for token in rest:
        if not options_done and token == "--":
            options_done = True
            continue
        if not options_done and token.startswith("-"):
            if token == "--force" or (not token.startswith("--") and "f" in token[1:]):
                return FORCE_ADD_REASON
            continue
        for part in token.split("/"):
            if part in (".k3s", ".tools") or part == ".env" or part.startswith(".env.") or "kubeconfig" in part:
                return SECRET_ADD_REASON
    return None


def main() -> int:
    payload = json.load(sys.stdin)
    command = (payload.get("tool_input") or {}).get("command") or ""
    reason = check_command(command)
    if reason:
        return deny(reason)
    return 0


if __name__ == "__main__":
    sys.exit(main())
