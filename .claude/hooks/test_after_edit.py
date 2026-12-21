"""after_edit.py のテスト。テストケースは dev-docs/testing.md の「品質の仕組み(hooks)」。

本物の golangci-lint と tools/checks を使うので、先に task tools:install が要る(task hooks:test が先に入れる)。
決まりに合わない Go のファイルは、リポジトリの中の使い捨てのパッケージに作り、終わったら消す。
"""
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
HOOK = os.path.join(HERE, "after_edit.py")
ROOT = os.path.dirname(os.path.dirname(HERE))

CLEAN_BUT_UNFORMATTED = """// Package hooktest は、hook のテストの見本。
package hooktest

// Add は2つの数を足す。
func Add(left, right int) int {
return left + right
}
"""

BREAKS_RULES = """package hooktest

import "fmt"

// Print は値を出す。
func Print() {
	x := 1
	fmt.Println(x)
}
"""


class AfterEditTest(unittest.TestCase):
    def setUp(self):
        tools = os.path.join(ROOT, ".tools", "bin")
        for name in ("golangci-lint", "checks"):
            # 道具が無いまま飛ばすと、確かめていないことに気づかないので失敗にする
            self.assertTrue(os.path.exists(os.path.join(tools, name)), "task tools:install を先に実行してください")
        # shared モジュールの中に、使い捨てのパッケージを作る
        self.package = tempfile.mkdtemp(prefix="hooktest", dir=os.path.join(ROOT, "shared"))
        self.addCleanup(shutil.rmtree, self.package, True)

    def run_hook(self, path: str, root: str = ROOT) -> subprocess.CompletedProcess:
        payload = json.dumps({"tool_name": "Edit", "tool_input": {"file_path": path}})
        return subprocess.run([sys.executable, HOOK], input=payload, capture_output=True, text=True,
                              env=dict(os.environ, CLAUDE_PROJECT_DIR=root), timeout=600)

    def write(self, name: str, content: str) -> str:
        path = os.path.join(self.package, name)
        with open(path, "w", encoding="utf-8") as file:
            file.write(content)
        return path

    def test_ignores_what_it_does_not_check(self):
        outside = tempfile.TemporaryDirectory()
        self.addCleanup(outside.cleanup)
        outside_file = os.path.join(outside.name, "main.go")
        with open(outside_file, "w", encoding="utf-8") as file:
            file.write(BREAKS_RULES)
        cases = {
            "Go 以外のファイル": self.write("notes.md", "x"),
            "リポジトリの外の Go のファイル": outside_file,
            "消えたファイル": os.path.join(self.package, "missing.go"),
        }
        for name, path in cases.items():
            with self.subTest(name):
                result = self.run_hook(path)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(result.stderr, "")

    def test_formats_clean_file(self):
        path = self.write("add.go", CLEAN_BUT_UNFORMATTED)
        result = self.run_hook(path)
        self.assertEqual(result.returncode, 0, result.stderr)
        with open(path, encoding="utf-8") as file:
            self.assertIn("\treturn left + right", file.read(), "整形されていません")

    def test_reports_broken_rules(self):
        path = self.write("print.go", BREAKS_RULES)
        result = self.run_hook(path)
        self.assertEqual(result.returncode, 2)
        self.assertIn("tools/checks", result.stderr)  # 1文字の名前 x
        self.assertIn("golangci-lint", result.stderr)
        self.assertIn("forbidigo", result.stderr)  # fmt.Println

    def test_asks_to_install_tools(self):
        # 道具の無いプロジェクトを作り、そこを CLAUDE_PROJECT_DIR にする
        project = tempfile.TemporaryDirectory()
        self.addCleanup(project.cleanup)
        with open(os.path.join(project.name, "go.mod"), "w", encoding="utf-8") as file:
            file.write("module example.com/hooktest\n")
        path = os.path.join(project.name, "add.go")
        with open(path, "w", encoding="utf-8") as file:
            file.write(CLEAN_BUT_UNFORMATTED)
        result = self.run_hook(path, root=project.name)
        self.assertEqual(result.returncode, 2)
        self.assertIn("task tools:install", result.stderr)


if __name__ == "__main__":
    unittest.main()
