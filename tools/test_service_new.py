"""service_new.py のテスト。リポジトリのファイルを使い捨ての場所に写して動かす。"""
import os
import shutil
import subprocess
import sys
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, HERE)
import service_new  # noqa: E402

COPIED = ["services.txt", "compose.yaml", "compose.k3s.yaml", "Taskfile.yml", "dev-docs", "CLAUDE.md", "watcher", "shared/go.mod", "runner", "migrate", "reconciler"]


class ServiceNewTest(unittest.TestCase):
    """作ったサービスが、登録の足し忘れの確認(tools/checks)を通ることを確かめる。"""

    def setUp(self):
        self.directory = tempfile.mkdtemp()
        for name in COPIED:
            source = os.path.join(ROOT, name)
            target = os.path.join(self.directory, name)
            os.makedirs(os.path.dirname(target), exist_ok=True)
            if os.path.isdir(source):
                shutil.copytree(source, target)
            else:
                shutil.copy(source, target)
        os.environ["SERVICE_NEW_ROOT"] = self.directory

    def tearDown(self):
        os.environ.pop("SERVICE_NEW_ROOT", None)
        shutil.rmtree(self.directory, ignore_errors=True)

    def test_created_service_is_registered_everywhere(self):
        self.assertEqual(service_new.main(["x", "notifier"]), 0)
        self.assertIn("notifier", service_new.services(self.directory))
        self.assertTrue(os.path.exists(os.path.join(self.directory, "notifier", "src", "main.go")))
        with open(os.path.join(self.directory, "notifier", "src", "go.mod"), encoding="utf-8") as handle:
            self.assertIn("module github.com/launchs-org/notifier", handle.read())
        result = subprocess.run(
            ["go", "run", ".", "rules", self.directory],
            cwd=os.path.join(ROOT, "tools", "checks"), capture_output=True, text=True, check=False,
            env={**os.environ, "GOTOOLCHAIN": "go1.27.5"},
        )
        # 生成した Go のコードが整形済みであること(並び順が崩れていると lint が失敗する)
        formatted = subprocess.run(["gofmt", "-l", os.path.join(self.directory, "notifier")], capture_output=True, text=True, check=False)
        self.assertEqual(formatted.stdout.strip(), "")
        # 足し忘れがあれば、指摘に新しいサービスの名前が出る(写し元が一部だけなので、他の指摘は見ない)
        self.assertNotIn("notifier", result.stderr)

    def test_existing_or_invalid_name_is_refused(self):
        self.assertEqual(service_new.main(["x", "runner"]), 1)
        self.assertEqual(service_new.main(["x", "Bad Name"]), 2)
        self.assertEqual(service_new.main(["x"]), 2)


if __name__ == "__main__":
    unittest.main()
