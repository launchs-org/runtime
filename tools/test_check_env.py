"""check_env.py のテスト。"""
import os
import shutil
import tempfile
import unittest

import check_env


class CheckEnvTest(unittest.TestCase):
    def setUp(self):
        self.root = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, self.root)
        for name in ("compose.yaml", "Taskfile.yml"):
            shutil.copy(os.path.join(check_env.ROOT, name), self.root)

    def write(self, path, content):
        os.makedirs(os.path.dirname(os.path.join(self.root, path)), exist_ok=True)
        with open(os.path.join(self.root, path), "w", encoding="utf-8") as handle:
            handle.write(content)

    def test_正しい場所なら通る(self):
        self.write(".env", "# 説明\nSECRET_ENCRYPTION_KEY=a\nKUBE_CONTEXT=b\nPOSTGRES_PORT=1\nKUBECONFIG_PATH=c\n# RUNTIME_CLASS_NAME=d\n")
        self.write("reconciler/.env", "RUNTIME_CLASS_NAME=gvisor\n")
        self.assertEqual(check_env.problems(self.root), [])

    def test_ファイルが無くても通る(self):
        self.assertEqual(check_env.problems(self.root), [])

    def test_根に残った既定値のある設定を止め_値は出さない(self):
        self.write(".env", "RUNTIME_CLASS_NAME=hidden-value\nexport MAX_COUNT=5\n")
        found = check_env.problems(self.root)
        self.assertEqual(len(found), 2)
        self.assertIn("RUNTIME_CLASS_NAME", found[0])
        self.assertNotIn("hidden-value", "".join(found))

    def test_composeが上書きする設定をサービスの側に書いたら止める(self):
        self.write("reconciler/.env", "KUBE_CONTEXT=a\n")
        self.write("runner/.env", "ADDR=b\n")
        self.assertEqual(len(check_env.problems(self.root)), 2)


if __name__ == "__main__":
    unittest.main()
