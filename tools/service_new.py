#!/usr/bin/env python3
"""新しいサービスの骨組みを作り、足す場所すべてに登録する(task service:new NAME)。

なぜ: サービスを足すたびに、ディレクトリ、Dockerfile、compose、Taskfile、文書、一覧に足す必要があり、
足し忘れやすい。骨組みは watcher(リーダーを選んで仕事を繰り返す形)を写して作り、
足し忘れていないかは tools/checks が services.txt と突き合わせて確かめる。
"""
import os
import re
import shutil
import subprocess
import sys

TEMPLATE = "watcher"
NAME_PATTERN = re.compile(r"^[a-z][a-z0-9]{2,19}$")
TEXT_SUFFIXES = (".go", ".mod", ".sum", ".md", "Dockerfile", ".yaml", ".yml")


def read(path):
    with open(path, encoding="utf-8") as handle:
        return handle.read()


def write(path, text):
    with open(path, "w", encoding="utf-8") as handle:
        handle.write(text)


def services(root):
    """services.txt のサービスの一覧(コメントと空行を除く)。"""
    lines = read(os.path.join(root, "services.txt")).splitlines()
    return [line.strip() for line in lines if line.strip() and not line.startswith("#")]


def copy_skeleton(root, name):
    """テンプレートのサービスを写し、名前を置き換える。テストの結果の印などは写さない。"""
    source = os.path.join(root, TEMPLATE)
    target = os.path.join(root, name)
    shutil.copytree(source, target)
    for folder, _, files in os.walk(target):
        for file in files:
            path = os.path.join(folder, file)
            if not file.endswith(TEXT_SUFFIXES):
                continue
            text = read(path).replace(TEMPLATE, name).replace(TEMPLATE.capitalize(), name.capitalize())
            write(path, text)
    # 名前が変わると import の並び順が変わるので、整形し直す(整形していないと lint が失敗する)
    subprocess.run(["gofmt", "-w", target], check=True)


def insert_after(text, anchor, addition, count=1):
    """anchor の直後に addition を差し込む。anchor が無ければ失敗にする(登録の場所が変わったことに気づくため)。"""
    if text.count(anchor) < 1:
        raise SystemExit(f"登録の場所が見つかりません: {anchor!r}")
    return text.replace(anchor, anchor + addition, count)


def register(root, name):
    """services.txt、compose、Taskfile、architecture.md に足す。"""
    path = os.path.join(root, "services.txt")
    write(path, read(path).rstrip("\n") + f"\n{name}\n")

    path = os.path.join(root, "compose.yaml")
    text = read(path)
    block = (
        f"\n  # TODO: {name} の役割を書く\n  {name}:\n    <<: *platform\n    build:\n      context: .\n"
        f"      dockerfile: {name}/Dockerfile\n    environment:\n      <<: *platform-environment\n"
    )
    anchor = "      WATCH_INTERVAL: ${WATCH_INTERVAL:-3s}\n"
    write(path, insert_after(text, anchor, block))

    path = os.path.join(root, "deploy", "base", "system", "service-accounts.yaml")
    account = f"---\napiVersion: v1\nkind: ServiceAccount\nmetadata:\n  name: {name}\n  namespace: launchs-system\n"
    write(path, read(path).rstrip("\n") + "\n" + account)

    path = os.path.join(root, "deploy", "k3s", "services", "kustomization.yaml")
    image = f"  - name: launchs.invalid/{name}\n    newName: launchs.local/{name}\n    newTag: dev\n"
    write(path, insert_after(read(path), "images:\n", image))

    path = os.path.join(root, "Taskfile.yml")
    text = read(path)
    text = text.replace("watcher/src logger/src tools/checks", f"watcher/src logger/src {name}/src tools/checks", 1)
    text = text.replace("[migrate, runner, reconciler, watcher, logger]", f"[migrate, runner, reconciler, watcher, logger, {name}]")
    text = insert_after(text, "  PLATFORM_IMAGES: migrate runner reconciler watcher logger", f" {name}")
    text = insert_after(text, "app.kubernetes.io/name in (runner,reconciler,watcher,logger", f",{name}")
    run_task = (
        f"\n  {name}:run:\n    desc: {name} をホスト上で直接実行(開発用)\n    deps: [migrate:run]\n    dir: {name}/src\n"
        '    env:\n      DATABASE_URL: "{{.LOCAL_DATABASE_URL}}"\n    cmds:\n      - go run .\n'
    )
    anchor = '  watcher:run:\n    desc: watcher をホスト上で直接実行(開発用)\n    deps: [migrate:run]\n    dir: watcher/src\n    env:\n      DATABASE_URL: "{{.LOCAL_DATABASE_URL}}"\n    cmds:\n      - go run .\n'
    write(path, insert_after(text, anchor, run_task))

    path = os.path.join(root, "dev-docs", "architecture.md")
    text = read(path)
    row = f"| {name} | TODO: 役割を書く | 未着手 |\n"
    anchor = next(line for line in text.splitlines(keepends=True) if line.startswith("| watcher |"))
    write(path, insert_after(text, anchor, row))


def main(argv):
    if len(argv) != 2 or not NAME_PATTERN.match(argv[1]):
        print("使い方: service_new.py <名前>(英小文字で始まり、英小文字と数字だけ。3〜20 文字)", file=sys.stderr)
        return 2
    name = argv[1]
    root = os.environ.get("SERVICE_NEW_ROOT", os.getcwd())
    if name in services(root) or os.path.exists(os.path.join(root, name)):
        print(f"{name} は既にあります", file=sys.stderr)
        return 1
    copy_skeleton(root, name)
    register(root, name)
    print(f"{name} を作りました。次を済ませてください:")
    print(f"  - {name}/src/main.go、wire.go、config の説明と、compose.yaml の TODO、architecture.md の TODO を書く")
    print(f"  - deploy/base/services に {name} の Deployment を、dev-docs/rbac.md と deploy/base/system/rbac.yaml に権限を書く")
    print("  - 仕様書(dev-docs/specs/)を書いて承認を受ける")
    print("  - task check を通す")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
