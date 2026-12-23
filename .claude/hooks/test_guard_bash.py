"""guard_bash.py のテスト。テストケースは dev-docs/testing.md の「品質の仕組み(hooks)」。

コマンドを実際には流さず、Claude Code が hook に渡すのと同じ入力を渡して、断るか通すかだけを見る。
今のブランチで結果が変わるので、main の上とブランチの上の、使い捨てのリポジトリを1つずつ作る。
"""
import json
import os
import subprocess
import sys
import tempfile
import unittest

HOOK = os.path.join(os.path.dirname(os.path.abspath(__file__)), "guard_bash.py")
# 利用者の git の設定(hooks の場所や署名)に左右されないようにする
GIT_ENV = dict(os.environ, GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1",
               GIT_AUTHOR_NAME="test", GIT_AUTHOR_EMAIL="test@example.com",
               GIT_COMMITTER_NAME="test", GIT_COMMITTER_EMAIL="test@example.com")


def make_repo(parent: str, name: str, branch: str) -> str:
    """branch を今のブランチにした、コミットが1つある使い捨てのリポジトリを作る。"""
    path = os.path.join(parent, name)
    os.makedirs(path)
    for command in (["git", "init", "-q", "-b", "main"],
                    ["git", "commit", "-q", "--allow-empty", "-m", "init"]):
        subprocess.run(command, cwd=path, env=GIT_ENV, check=True)
    if branch != "main":
        subprocess.run(["git", "switch", "-q", "-c", branch], cwd=path, env=GIT_ENV, check=True)
    return path


class GuardBashTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.temp = tempfile.TemporaryDirectory()
        cls.on_branch = make_repo(cls.temp.name, "branch", "dev/test")
        cls.on_main = make_repo(cls.temp.name, "main", "main")

    @classmethod
    def tearDownClass(cls):
        cls.temp.cleanup()

    def denied(self, command: str, root: str) -> bool:
        payload = json.dumps({"tool_name": "Bash", "tool_input": {"command": command}})
        result = subprocess.run([sys.executable, HOOK], input=payload, capture_output=True, text=True,
                                cwd=root, env=dict(GIT_ENV, CLAUDE_PROJECT_DIR=root), timeout=30)
        self.assertEqual(result.returncode, 0, result.stderr)
        if not result.stdout.strip():
            return False
        decision = json.loads(result.stdout)["hookSpecificOutput"]
        self.assertEqual(decision["permissionDecision"], "deny")
        self.assertTrue(decision["permissionDecisionReason"])
        return True

    def assert_denied(self, commands: list[str], root: str | None = None):
        for command in commands:
            with self.subTest(command=command):
                self.assertTrue(self.denied(command, root or self.on_branch), f"断るはずが通りました: {command}")

    def assert_allowed(self, commands: list[str], root: str | None = None):
        for command in commands:
            with self.subTest(command=command):
                self.assertFalse(self.denied(command, root or self.on_branch), f"通すはずが断りました: {command}")

    def test_kubectl(self):
        self.assert_denied([
            "kubectl get pods",
            "KUBECONFIG=~/.kube/config kubectl get ns",
            "sudo kubectl delete ns demo",
            "/usr/local/bin/kubectl apply -f x.yaml",
            "cd /tmp && kubectl get pods",
            "echo $(kubectl get pods)",
            "echo `kubectl get pods`",
            'bash -c "kubectl get pods"',
            "sh -lc 'kubectl get pods'",
            "env kubectl get pods",
            "timeout 10s kubectl get pods",
            "helm list",
            "kubectl --kubeconfig ~/.kube/config get pods",
            "kubectl --context production get pods",
            "kubectl --context admin@home-cluster --context production get pods",
            "kubectl exec pod -- sh --context admin@home-cluster",
            "helm --kube-context=production list",
        ])
        self.assert_allowed([
            "kubectl --kubeconfig .k3s/kubeconfig.host get pods",
            "kubectl --kubeconfig=.k3s/kubeconfig.host get pods",
            "kubectl --context admin@home-cluster get pods",
            "kubectl --context=admin@home-cluster get pods",
            "helm --kube-context admin@home-cluster list",
            "KUBECONFIG=.k3s/kubeconfig.host kubectl get pods",
            "docker compose exec -T k3s kubectl get pods",
            "task k3s:kubectl -- get pods",
            "grep -rn kubectl dev-docs",
            'echo "kubectl get pods"',
            'git commit -m "kubectl の説明を直す"',
            "cat > notes.md <<'EOF'\nkubectl get pods\n| `kubectl` | 説明 |\nEOF",
            'git commit -m "$(cat <<\'EOF\'\nkubectl の扱いを直す\n\nit\'s fine\nEOF\n)"',
        ])

    def test_skipping_checks(self):
        self.assert_denied([
            "git commit --no-verify -m x",
            "git commit -n -m x",
            "git commit -nm x",
            "git commit -m x -n",
            "git push --no-verify",
            "git merge --no-verify dev/x",
            "git config core.hooksPath /dev/null",
            "git config --unset core.hooksPath",
            "git -c core.hooksPath=/dev/null commit -m x",
        ])
        self.assert_allowed([
            "git config core.hooksPath .githooks",
            "git config --get core.hooksPath",
            'git commit -m "-n の扱いを直す"',
            "git commit -m -n",
            "git commit -am x",
        ])

    def test_force_push(self):
        self.assert_denied([
            "git push --force",
            "git push --force origin dev/test",
            "git push -f origin dev/test",
            "git push -uf origin dev/test",
            "git push --force-with-lease",
            "git push --force-with-lease=dev/test origin dev/test",
            "git push origin +dev/test",
        ])
        self.assert_allowed(["git push -u origin dev/quality"])

    def test_push_to_main(self):
        self.assert_denied([
            "git push origin main",
            "git push origin master",
            "git push origin HEAD:main",
            "git push origin dev/test:refs/heads/main",
            "git push origin :main",
            "git push origin --delete main",
            "git push --all",
            "git push --mirror",
        ])
        self.assert_denied(["git push", "git push origin", "git push -u origin", "git push origin HEAD"], self.on_main)
        self.assert_allowed([
            "git push",
            "git push origin",
            "git push origin HEAD",
            "git push origin dev/maintenance",
            "git push origin maintenance",
        ])

    def test_changes_on_main(self):
        self.assert_denied([
            "git commit -m x",
            "git merge dev/test",
            "git merge --ff-only dev/test",
            "git rebase dev/test",
            "git cherry-pick abc123",
            "git revert abc123",
        ], self.on_main)
        # -C で main の上のリポジトリを指したときも断る
        self.assert_denied([f"git -C {self.on_main} commit -m x"])
        self.assert_allowed([
            "git status",
            "git pull",
            "git log main",
            "git diff main...HEAD",
            "git switch -c dev/commit-tools",
            "git checkout -b runner/merge-tools",
        ], self.on_main)
        self.assert_allowed(["git commit -m x", "git merge main", "git rebase main"])

    def test_files_not_to_commit(self):
        self.assert_denied([
            "git add -f x",
            "git add --force x",
            "git add -fA",
            "git add .k3s/kubeconfig",
            "git add .k3s",
            "git add .env",
            "git add .env.local",
            "git add runner/.env",
            "git add .tools/bin/x",
            "git add path/kubeconfig",
            "git add -- .env",
        ])
        self.assert_allowed([
            "git add dev-docs/review.md",
            "git add -A",
            "git add .",
            "git add .envrc.example",
        ])

    def test_unreadable_command(self):
        # 引用符が閉じていなくても、確かめずに通すことはしない
        self.assert_denied([
            "echo 'unterminated && kubectl get pods",
            'git push origin main "unterminated',
        ])

    def test_other_commands(self):
        self.assert_allowed(["ls -la", "task check", "go test ./...", ""])


if __name__ == "__main__":
    unittest.main()
