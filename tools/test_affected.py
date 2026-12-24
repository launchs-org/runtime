"""affected.py のテスト。絞りすぎて確かめ漏れが出ないことを、特に確かめる。"""
import os
import re
import unittest

import affected

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")


def e2e(*files, content=""):
    return affected.e2e(list(files), lambda path: content)


class ModulesTest(unittest.TestCase):
    def test_1つのサービスだけ(self):
        self.assertEqual(affected.modules(["runner/src/service/route.go", "dev-docs/memory.md"]), ["runner/src"])

    def test_共通のものは使う側も(self):
        self.assertEqual(affected.modules(["shared/kube/cache.go"]), ["shared", *affected.SERVICES])
        self.assertIn("shared", affected.modules(["migrate/migration/00001_a.sql"]))

    def test_文書だけなら無し(self):
        self.assertEqual(affected.modules(["dev-docs/memory.md"]), [])

    def test_仕組みを変えたら全部(self):
        for path in ["Taskfile.yml", ".golangci.yml", "tools/affected.py", ".github/workflows/ci.yml"]:
            self.assertEqual(affected.modules([path]), affected.ALL_MODULES, path)

    def test_依存の表がgo_modと同じ(self):
        found = {}
        for module in affected.ALL_MODULES:
            with open(os.path.join(ROOT, module, "go.mod"), encoding="utf-8") as handle:
                for name in re.findall(r"launchs-org/(\w+) =>", handle.read()):
                    found.setdefault({"migration": "migrate/migration"}.get(name, name), set()).add(module)
        self.assertEqual(found, {key: set(value) for key, value in affected.DEPENDENTS.items()})


class E2ETest(unittest.TestCase):
    def test_要らないもの(self):
        self.assertEqual(e2e("dev-docs/memory.md", "runner/docs/openapi.yaml", "runner/src/service/route_test.go"), "none")

    def test_機能のファイルならその機能と最小限(self):
        pattern = e2e("runner/src/service/route.go", "watcher/src/cluster/route.go", "runner/src/wire.go")
        for name, expected in {"TestRoute_Traffic": True, "TestWorkload_Lifecycle": True, "TestVolume_Lifecycle": False}.items():
            self.assertEqual(bool(re.match(pattern, name)), expected, name)

    def test_分からないものが混ざれば全部(self):
        for path in ["shared/kube/cache.go", "runner/src/service/workload.go", "runner/src/service/tenant.go", "runner/Dockerfile",
                     "deploy/base/system/rbac.yaml", "migrate/migration/00001_a.sql", "compose.k3s.yaml", "Taskfile.yml",
                     ".github/workflows/ci.yml", "runner/src/go.mod", "runner/src/main.go", "runner/src/service/routes_other.go",
                     "tools/e2e_shard.py", "tools/affected.py"]:
            self.assertEqual(e2e("runner/src/service/route.go", path), "all", path)

    def test_機能のパッケージならその機能だけ(self):
        pattern = e2e("runner/src/volume/model/cursor.go", "runner/src/volume/repository/tenant.go")
        self.assertTrue(re.match(pattern, "TestVolume_Lifecycle"))
        self.assertFalse(re.match(pattern, "TestRoute_Traffic"))
        self.assertEqual(e2e("runner/src/base/web/error.go"), "all")
        self.assertEqual(e2e("runner/src/unknown/service/volume.go"), "all")

    def test_組み立てだけなら全部(self):
        self.assertEqual(e2e("runner/src/wire.go"), "all")

    def test_E2Eのファイルはそのテストだけ_補助は全部(self):
        pattern = e2e("e2e/job_test.go", content="func TestJob_Fails(test *testing.T) {\n")
        self.assertTrue(re.match(pattern, "TestJob_Fails"))
        self.assertFalse(re.match(pattern, "TestJob_Succeeds"))
        self.assertEqual(e2e("e2e/wait_test.go", content="func wait() {\n"), "all")

    def test_表の名前のテストが実在する(self):
        names = []
        for file in os.listdir(os.path.join(ROOT, "e2e")):
            if file.endswith("_test.go"):
                names += re.findall(r"^func (Test\w+)\(", affected.read_file(os.path.join(ROOT, "e2e", file)), re.M)
        for prefix in affected.SMOKE + sum(affected.FEATURES.values(), []):
            self.assertTrue(any(name.startswith(prefix) for name in names), prefix)


if __name__ == "__main__":
    unittest.main()
