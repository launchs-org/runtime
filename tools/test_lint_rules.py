"""golangci-lint の設定(.golangci.yml)が、決まりを破るコードを止めることのテスト。

使い捨てのモジュールに、決まりを破る(または守る)小さなコードを置き、本物の golangci-lint を動かして、
狙った linter の指摘が出るか(出ないか)だけを見る。設定の追加時は通ったが、後で設定が緩んでも気づけるようにするため。
"""
import os
import shutil
import subprocess
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
LINT = os.path.join(ROOT, ".tools", "bin", "golangci-lint")
ENV = {**os.environ, "GOTOOLCHAIN": "go1.27.5"}


def many_lines(count):
    """count 行の本体を持つ関数。"""
    body = "\n".join("\tvalue++" for _ in range(count))
    return f"// Long は長い関数。\nfunc Long() int {{\n\tvalue := 0\n{body}\n\treturn value\n}}\n"


def branches(count):
    """分かれ道が count 個ある関数(循環的複雑度は count + 1)。"""
    body = "\n".join("\tif input > %d {\n\t\tinput--\n\t}" % index for index in range(count))
    return f"// Branchy は分かれ道が多い関数。\nfunc Branchy(input int) int {{\n{body}\n\treturn input\n}}\n"


class LintRulesTest(unittest.TestCase):
    """決まりを破るコードが、狙った linter で止まることを確かめる。"""

    def lint(self, name, source, module="github.com/launchs-org/sample", fakes=(), subdir=""):
        """source を1つのファイルとして lint にかけ、出力を返す。

        fakes は、import を解決するための偽のパッケージの(モジュール、パッケージの経路)の一覧。
        依存を取りに行かず、手元の偽物を replace で差し込む。
        """
        directory = tempfile.mkdtemp()
        self.addCleanup(shutil.rmtree, directory, ignore_errors=True)
        shutil.copy(os.path.join(ROOT, ".golangci.yml"), directory)
        requires = ""
        for index, (fake_module, fake_package) in enumerate(fakes):
            fake_root = os.path.join(directory, "fake%d" % index)
            os.makedirs(os.path.join(fake_root, fake_package.removeprefix(fake_module).strip("/")), exist_ok=True)
            package_dir = os.path.join(fake_root, fake_package.removeprefix(fake_module).strip("/"))
            with open(os.path.join(fake_root, "go.mod"), "w", encoding="utf-8") as handle:
                handle.write(f"module {fake_module}\n\ngo 1.27.5\n")
            with open(os.path.join(package_dir, "fake.go"), "w", encoding="utf-8") as handle:
                handle.write(f"// Package fake は偽物。\npackage {os.path.basename(fake_package)}\n")
            requires += f"require {fake_module} v0.0.0\nreplace {fake_module} => ./fake{index}\n"
        with open(os.path.join(directory, "go.mod"), "w", encoding="utf-8") as handle:
            handle.write(f"module {module}\n\ngo 1.27.5\n\n{requires}")
        os.makedirs(os.path.join(directory, subdir), exist_ok=True)
        with open(os.path.join(directory, subdir, name), "w", encoding="utf-8") as handle:
            handle.write("// Package sample はテストの見本。\npackage sample\n\n" + source)
        result = subprocess.run([LINT, "run", "./..."], cwd=directory, capture_output=True, text=True, env=ENV, check=False)
        return result.stdout + result.stderr

    def test_global_state_and_init(self):
        output = self.lint("a.go", "// registry は登録を覚える。\nvar registry = map[string]int{}\n\n// Add は登録する。\nfunc Add(name string) { registry[name]++ }\n\n// init は初期化する。\nfunc init() { registry[\"a\"] = 1 }\n")
        self.assertIn("gochecknoglobals", output)
        self.assertIn("gochecknoinits", output)

    def test_error_variable_and_constant_are_allowed(self):
        output = self.lint("a.go", 'import "errors"\n\n// ErrSample は見本のエラー。\nvar ErrSample = errors.New("見本")\n\n// Limit は上限。\nconst Limit = 3\n')
        self.assertNotIn("gochecknoglobals", output)

    def test_time_now_is_forbidden(self):
        output = self.lint("a.go", 'import "time"\n\n// Stamp は今の時刻を返す。\nfunc Stamp() time.Time { return time.Now() }\n')
        self.assertIn("forbidigo", output)

    def test_time_now_is_allowed_in_main(self):
        output = self.lint("main.go", 'import "time"\n\n// Stamp は今の時刻を返す。\nfunc Stamp() time.Time { return time.Now() }\n')
        self.assertNotIn("forbidigo", output)

    def test_function_size_limits(self):
        self.assertIn("funlen", self.lint("a.go", many_lines(61)))
        self.assertNotIn("funlen", self.lint("a.go", many_lines(50)))
        self.assertIn("gocyclo", self.lint("a.go", branches(15)))
        self.assertNotIn("gocyclo", self.lint("a.go", branches(10)))

    def test_argument_limit(self):
        many = "// Many は引数が多い。\nfunc Many(first, second, third, fourth, fifth, sixth int) int { return first + second + third + fourth + fifth + sixth }\n"
        self.assertIn("argument-limit", self.lint("a.go", many))

    def test_kubernetes_patch_is_forbidden(self):
        source = "// client は見本。\ntype client struct{}\n\n// Patch は見本。\nfunc (client) Patch() {}\n\n// Use は Patch を呼ぶ。\nfunc Use() { client{}.Patch() }\n"
        self.assertIn("forbidigo", self.lint("a.go", source))

    def test_gorm_save_is_forbidden(self):
        source = "// store は見本。\ntype store struct{}\n\n// Save は見本。\nfunc (store) Save() {}\n\n// Use は Save を呼ぶ。\nfunc Use() { store{}.Save() }\n"
        self.assertIn("forbidigo", self.lint("a.go", source))

    def test_mock_library_import_is_forbidden(self):
        output = self.lint("a.go", 'import _ "github.com/stretchr/testify/mock"\n', fakes=[("github.com/stretchr/testify", "github.com/stretchr/testify/mock")])
        self.assertIn("depguard", output)

    def test_other_service_import_is_forbidden(self):
        output = self.lint("a.go", 'import _ "github.com/launchs-org/reconciler/service"\n', module="github.com/launchs-org/runner", fakes=[("github.com/launchs-org/reconciler", "github.com/launchs-org/reconciler/service")], subdir="runner/src")
        self.assertIn("depguard", output)


if __name__ == "__main__":
    unittest.main()
