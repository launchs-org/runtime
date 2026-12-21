"""stop_check.py と session_start.py のテスト。使い捨ての git リポジトリで動かす。"""
import os
import subprocess
import sys
import tempfile
import time
import unittest

sys.path.insert(0, os.path.dirname(__file__))
import session_start  # noqa: E402
import stop_check  # noqa: E402


def make_repository(directory):
    """空のコミットがある、使い捨ての git リポジトリを作る。"""
    for command in (["init", "-q", "-b", "work"], ["config", "user.email", "t@example.com"], ["config", "user.name", "t"]):
        subprocess.run(["git", *command], cwd=directory, check=True)
    subprocess.run(["git", "commit", "-q", "--allow-empty", "-m", "init"], cwd=directory, check=True)


class StopCheckTest(unittest.TestCase):
    """Go を変えたのに task check を通していないときだけ止めることを確かめる。"""

    def setUp(self):
        self.directory = tempfile.mkdtemp()
        make_repository(self.directory)

    def write(self, name, text="package x\n"):
        with open(os.path.join(self.directory, name), "w", encoding="utf-8") as handle:
            handle.write(text)

    def test_no_change_does_not_block(self):
        self.assertIsNone(stop_check.decide({}, self.directory))

    def test_go_change_without_marker_blocks(self):
        self.write("a.go")
        result = stop_check.decide({}, self.directory)
        self.assertEqual(result["decision"], "block")
        self.assertIn("a.go", result["reason"])

    def test_non_go_change_does_not_block(self):
        self.write("note.md", "x")
        self.assertIsNone(stop_check.decide({}, self.directory))

    def test_already_blocked_once_does_not_loop(self):
        self.write("a.go")
        self.assertIsNone(stop_check.decide({"stop_hook_active": True}, self.directory))

    def test_marker_newer_than_change_does_not_block(self):
        self.write("a.go")
        os.makedirs(os.path.join(self.directory, ".tools"))
        marker = os.path.join(self.directory, ".tools", "last-check-ok")
        with open(marker, "w", encoding="utf-8"):
            pass
        future = time.time() + 10
        os.utime(marker, (future, future))
        self.assertIsNone(stop_check.decide({}, self.directory))

    def test_edit_after_marker_blocks(self):
        os.makedirs(os.path.join(self.directory, ".tools"))
        marker = os.path.join(self.directory, ".tools", "last-check-ok")
        with open(marker, "w", encoding="utf-8"):
            pass
        past = time.time() - 100
        os.utime(marker, (past, past))
        self.write("a.go")
        self.assertEqual(stop_check.decide({}, self.directory)["decision"], "block")


class SpecStateTest(unittest.TestCase):
    """承認前の仕様書のブランチで src/ を変えたときだけ止めることを確かめる。"""

    def setUp(self):
        self.directory = tempfile.mkdtemp()
        make_repository(self.directory)

    def write(self, name, text):
        path = os.path.join(self.directory, name)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w", encoding="utf-8") as handle:
            handle.write(text)

    def spec(self, state, branch="work"):
        self.write("dev-docs/specs/01-a.md", f"# x\n\n- 状態: {state}\n- ブランチ: `{branch}`\n")

    def test_unapproved_spec_and_source_change_blocks(self):
        self.spec("下書き")
        self.write("runner/src/note.txt", "x")
        result = stop_check.decide({}, self.directory)
        self.assertEqual(result["decision"], "block")
        self.assertIn("01-a.md", result["reason"])

    def test_approved_or_done_spec_does_not_block(self):
        for state in ("承認済み(2026-12-21)", "完了(2026-12-22)"):
            self.spec(state)
            self.write("runner/src/note.txt", "x")
            self.assertIsNone(stop_check.decide({}, self.directory))

    def test_other_branch_spec_or_no_source_change_does_not_block(self):
        self.spec("下書き", branch="other")
        self.write("runner/src/note.txt", "x")
        self.assertIsNone(stop_check.decide({}, self.directory))
        self.spec("下書き")
        os.remove(os.path.join(self.directory, "runner/src/note.txt"))
        self.write("dev-docs/note.md", "x")
        self.assertIsNone(stop_check.decide({}, self.directory))

    def test_does_not_loop(self):
        self.spec("下書き")
        self.write("runner/src/note.txt", "x")
        self.assertIsNone(stop_check.decide({"stop_hook_active": True}, self.directory))


class SessionStartTest(unittest.TestCase):
    """状態の説明文に、必要な注意が入ることを確かめる。"""

    def setUp(self):
        self.directory = tempfile.mkdtemp()
        make_repository(self.directory)

    def test_reports_branch_and_missing_tools(self):
        message = session_start.build_message(self.directory)
        self.assertIn("ブランチ: work", message)
        self.assertIn("task tools:install", message)
        self.assertIn("task hooks:install", message)

    def test_warns_on_main(self):
        subprocess.run(["git", "checkout", "-q", "-b", "main"], cwd=self.directory, check=True)
        self.assertIn("main の上です", session_start.build_message(self.directory))

    def test_lists_unapproved_specs_only(self):
        specs = os.path.join(self.directory, "dev-docs", "specs")
        os.makedirs(specs)
        for name, state in (("01-a.md", "承認待ち"), ("02-b.md", "承認済み(2026-12-21)")):
            with open(os.path.join(specs, name), "w", encoding="utf-8") as handle:
                handle.write(f"# x\n\n- 状態: {state}\n")
        message = session_start.build_message(self.directory)
        self.assertIn("01-a.md", message)
        self.assertNotIn("02-b.md", message)


if __name__ == "__main__":
    unittest.main()
