"""git の hooks(.githooks)のテスト。テストケースは dev-docs/testing.md の「品質の仕組み(hooks)」。

使い捨てのリポジトリと送り先(bare)を作り、core.hooksPath をこのディレクトリに向けて、本物の git の操作で確かめる。
pre-commit が呼ぶ task は偽物にして、呼ばれた引数を記録し、成功か失敗かを決められるようにする。
"""
import os
import stat
import subprocess
import tempfile
import unittest

HOOKS = os.path.dirname(os.path.abspath(__file__))

FAKE_TASK = """#!/bin/sh
echo "$@" >> "$FAKE_TASK_LOG"
exit "${FAKE_TASK_EXIT:-0}"
"""


class GitHooksTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.repo = os.path.join(temp.name, "repo")
        self.remote = os.path.join(temp.name, "remote.git")
        bin_dir = os.path.join(temp.name, "bin")
        os.makedirs(bin_dir)
        fake = os.path.join(bin_dir, "task")
        with open(fake, "w", encoding="utf-8") as file:
            file.write(FAKE_TASK)
        os.chmod(fake, os.stat(fake).st_mode | stat.S_IEXEC)
        self.task_log = os.path.join(temp.name, "task.log")
        # 利用者の git の設定に左右されないようにし、偽物の task を先に見つけさせる
        self.env = dict(os.environ, GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1",
                        GIT_AUTHOR_NAME="test", GIT_AUTHOR_EMAIL="test@example.com",
                        GIT_COMMITTER_NAME="test", GIT_COMMITTER_EMAIL="test@example.com",
                        PATH=bin_dir + os.pathsep + os.environ["PATH"],
                        FAKE_TASK_LOG=self.task_log, FAKE_TASK_EXIT="0")

        subprocess.run(["git", "init", "-q", "--bare", "-b", "main", self.remote], env=self.env, check=True)
        os.makedirs(self.repo)
        # 最初のコミットは main の上に作るので、hooks を有効にする前に作る
        self.git("init", "-q", "-b", "main")
        self.git("commit", "-q", "--allow-empty", "-m", "init")
        self.git("remote", "add", "origin", self.remote)
        self.git("config", "core.hooksPath", HOOKS)

    def git(self, *args: str, check: bool = True) -> subprocess.CompletedProcess:
        return subprocess.run(["git", *args], cwd=self.repo, env=self.env, capture_output=True, text=True, check=check)

    def task_calls(self) -> list[str]:
        if not os.path.exists(self.task_log):
            return []
        with open(self.task_log, encoding="utf-8") as file:
            return file.read().splitlines()

    def make_branch_with_commit(self, branch: str):
        self.git("switch", "-q", "-c", branch)
        self.git("commit", "-q", "--allow-empty", "-m", branch)

    def test_pre_commit(self):
        with self.subTest("main の上ではコミットできず、task も呼ばない"):
            result = self.git("commit", "--allow-empty", "-m", "x", check=False)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("main", result.stderr)
            self.assertEqual(self.task_calls(), [])
        with self.subTest("ブランチの上では task check:commit が通ればコミットできる"):
            self.git("switch", "-q", "-c", "dev/x")
            result = self.git("commit", "--allow-empty", "-m", "x", check=False)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(self.task_calls(), ["check:commit"])
        with self.subTest("task check:commit が失敗すればコミットできない"):
            self.env["FAKE_TASK_EXIT"] = "1"
            result = self.git("commit", "--allow-empty", "-m", "y", check=False)
            self.assertNotEqual(result.returncode, 0)

    def test_pre_merge_commit(self):
        self.make_branch_with_commit("dev/x")
        self.git("switch", "-q", "main")
        # --no-ff で、早送りできるときもマージのコミットを作らせる(pre-merge-commit が呼ばれる)
        with self.subTest("main の上ではマージのコミットを作れない"):
            result = self.git("merge", "--no-ff", "-m", "merge", "dev/x", check=False)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("main", result.stderr)
            # 断られたマージは途中の状態で残るので、取り消してから次へ進む
            self.git("merge", "--abort")
        with self.subTest("ブランチの上ではマージできる"):
            self.git("switch", "-q", "-c", "dev/y")
            result = self.git("merge", "--no-ff", "-m", "merge", "dev/x", check=False)
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_fast_forward_merge_is_not_stopped_by_git_hooks(self):
        # 早送りのマージは git が hook を呼ばないので止まらない。止めるのは guard_bash.py、pre-push、
        # GitHub のブランチの保護。この前提が変わったら、review.md の表も見直す
        self.make_branch_with_commit("dev/x")
        self.git("switch", "-q", "main")
        result = self.git("merge", "--ff-only", "dev/x", check=False)
        self.assertEqual(result.returncode, 0, result.stderr)
        with self.subTest("その main は push できない"):
            result = self.git("push", "origin", "main", check=False)
            self.assertNotEqual(result.returncode, 0)

    def test_pre_push(self):
        self.make_branch_with_commit("dev/x")
        for refspec in ("main", "dev/x:main", "dev/x:master", "dev/x:refs/heads/main"):
            with self.subTest(f"{refspec} は push できない"):
                result = self.git("push", "origin", refspec, check=False)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("main", result.stderr)
        with self.subTest("ブランチは push できる"):
            result = self.git("push", "origin", "dev/x", check=False)
            self.assertEqual(result.returncode, 0, result.stderr)


if __name__ == "__main__":
    unittest.main()
