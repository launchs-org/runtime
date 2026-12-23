"""api_docs_reminder.py のテスト。使い捨ての git リポジトリで動かす。"""
import os
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(__file__))
import api_docs_reminder  # noqa: E402

CONTROLLER_FILE = "/work/runner/src/controller/tenant.go"


class ApiDocsReminderTest(unittest.TestCase):
    """controller の編集で、変わっていない API の文書だけを知らせることを確かめる。"""

    def setUp(self):
        self.directory = tempfile.mkdtemp()
        for command in (["init", "-q", "-b", "work"], ["config", "user.email", "t@example.com"], ["config", "user.name", "t"]):
            subprocess.run(["git", *command], cwd=self.directory, check=True)
        os.makedirs(os.path.join(self.directory, "runner", "docs"))
        for name in api_docs_reminder.DOCUMENTS:
            self.write(name, "v1\n")
        subprocess.run(["git", "add", "-A"], cwd=self.directory, check=True)
        subprocess.run(["git", "commit", "-q", "-m", "init"], cwd=self.directory, check=True)

    def write(self, name, text):
        with open(os.path.join(self.directory, name), "w", encoding="utf-8") as handle:
            handle.write(text)

    def edit(self, path):
        return api_docs_reminder.decide({"tool_input": {"file_path": path}}, self.directory)

    def test_feature_controller_edit_reminds(self):
        self.assertIsNotNone(self.edit("/work/runner/src/volume/controller/volume.go"))

    def test_controller_edit_reminds_both_documents(self):
        message = self.edit(CONTROLLER_FILE)["hookSpecificOutput"]["additionalContext"]
        self.assertIn("openapi.yaml", message)
        self.assertIn("api.http", message)

    def test_only_unchanged_document_is_reminded(self):
        self.write("runner/docs/openapi.yaml", "v2\n")
        message = self.edit(CONTROLLER_FILE)["hookSpecificOutput"]["additionalContext"]
        self.assertNotIn("openapi.yaml", message)
        self.assertIn("api.http", message)

    def test_nothing_when_both_documents_changed(self):
        for name in api_docs_reminder.DOCUMENTS:
            self.write(name, "v2\n")
        self.assertIsNone(self.edit(CONTROLLER_FILE))

    def test_test_file_and_other_packages_are_ignored(self):
        self.assertIsNone(self.edit("/work/runner/src/controller/tenant_test.go"))
        self.assertIsNone(self.edit("/work/runner/src/service/tenant.go"))
        self.assertIsNone(self.edit("/work/reconciler/src/controller/x.go"))


if __name__ == "__main__":
    unittest.main()
