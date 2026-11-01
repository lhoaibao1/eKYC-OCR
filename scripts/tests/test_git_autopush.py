"""Integration checks use temporary local repositories, never live services or databases."""
import importlib.machinery
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / "git-autopush"
loader = importlib.machinery.SourceFileLoader("git_autopush", str(SCRIPT))
spec = importlib.util.spec_from_loader(loader.name, loader)
sync = importlib.util.module_from_spec(spec)
loader.exec_module(sync)


class BackupTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.source, self.remote, self.state = self.root / "source", self.root / "remote.git", self.root / "state"
        self.source.mkdir()
        self.state.mkdir()
        self.env = {**os.environ, "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
                    "GIT_AUTHOR_NAME": "Test", "GIT_AUTHOR_EMAIL": "test@example.test",
                    "GIT_COMMITTER_NAME": "Test", "GIT_COMMITTER_EMAIL": "test@example.test"}
        self.git(self.source, "init", "-q", "-b", "main")
        self.write("go.mod", "module example.test/backup\n")
        self.write("frontend/package.json", '{"private":true}\n')
        self.write("AGENTS.md", "Test source\n")
        self.write(".gitignore", "ignored.txt\n.env\n")
        self.git(self.source, "add", ".")
        self.git(self.source, "commit", "-qm", "Initial source")
        self.git(self.root, "init", "--bare", "-q", str(self.remote))
        self.git(self.source, "push", "-q", str(self.remote), "main")
        self.config = {"remote": str(self.remote), "branch": "backup/source", "base_branch": "main",
                       "author_name": "Backup Test", "author_email": "test@example.test"}
        self.job = sync.Snapshot(self.source, self.state, self.config)
        self.job.env.update(self.env)

    def git(self, root, *args):
        return subprocess.check_output(["git", "-C", str(root), *args], env=self.env, stderr=subprocess.DEVNULL).decode().strip()

    def write(self, name, content):
        p = self.source / name
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(content)

    def head(self, branch="backup/source"):
        return self.git(self.remote, "rev-parse", "refs/heads/" + branch)

    def test_filtered_snapshot_symlink_staging_and_no_empty_commits(self):
        self.write("staged.go", "package staged\n")
        self.git(self.source, "add", "staged.go")
        self.write("staged.go", "package newer\n")
        self.write("untracked.go", "package backup\n")
        self.write("ignored.txt", "ignored\n")
        for path in [".env", "nested/.env.local", "data/customer.txt", "secrets/key.txt",
                     "Techcombank/customers.xlsx", "contract.docx", "private.csv", "logs/run.log", "bin/api"]:
            self.write(path, "private contents must never be copied\n")
        os.symlink("AGENTS.md", self.source / "GEMINI.md")
        before = self.git(self.source, "status", "--porcelain=v1")
        staged = self.git(self.source, "diff", "--cached")
        source_head, main = self.git(self.source, "rev-parse", "HEAD"), self.head("main")
        first = self.job.sync()
        entries = self.git(self.remote, "ls-tree", "-r", "--name-only", first["commit"]).splitlines()
        self.assertEqual(set(entries), {".gitignore", "go.mod", "frontend/package.json", "AGENTS.md", "GEMINI.md", "staged.go", "untracked.go"})
        self.assertEqual(self.git(self.remote, "show", first["commit"] + ":GEMINI.md"), "AGENTS.md")
        self.assertTrue(self.git(self.remote, "ls-tree", first["commit"], "GEMINI.md").startswith("120000"))
        second = self.job.sync()
        self.assertEqual(first["commit"], second["commit"])
        self.assertEqual(second["outcome"], "up to date")
        self.assertEqual(self.git(self.source, "status", "--porcelain=v1"), before)
        self.assertEqual(self.git(self.source, "diff", "--cached"), staged)
        self.assertEqual(self.git(self.source, "rev-parse", "HEAD"), source_head)
        self.assertEqual(self.head("main"), main)
        self.assertFalse((self.job.repo / ".env").exists())

    def test_secret_aborts_without_publishing(self):
        first = self.job.sync()
        self.write("unsafe.go", "ghp_" + "A" * 36)
        with self.assertRaisesRegex(sync.SyncError, "Possible secret"):
            self.job.sync()
        self.assertEqual(self.head(), first["commit"])
        (self.source / "unsafe.go").unlink()
        self.write(".env", "AUTH_SECRET=fixture-private-value-not-to-publish\n")
        self.write("unsafe.go", "fixture-private-value-not-to-publish")
        with self.assertRaisesRegex(sync.SyncError, "Possible secret"):
            self.job.sync()
        self.assertEqual(self.head(), first["commit"])

    def test_retry_failed_push_even_without_new_source_edits(self):
        first = self.job.sync()
        self.write("new.go", "package pending\n")
        real_git = self.job.git

        def fail_push(root, *args, **kwargs):
            if args[0] == "push":
                raise sync.SyncError("Simulated offline push")
            return real_git(root, *args, **kwargs)

        self.job.git = fail_push
        with self.assertRaisesRegex(sync.SyncError, "offline"):
            self.job.sync()
        pending = self.git(self.job.repo, "rev-parse", "refs/heads/backup/source")
        self.assertNotEqual(pending, first["commit"])
        self.assertEqual(self.head(), first["commit"])
        self.job.git = real_git
        recovered = self.job.sync()
        self.assertEqual(recovered["commit"], pending)
        self.assertEqual(self.head(), pending)

    def test_external_symlink_and_tracked_deletions(self):
        self.write("delete.go", "package delete\n")
        self.git(self.source, "add", "delete.go")
        self.git(self.source, "commit", "-qm", "Track deletion fixture")
        first = self.job.sync()
        (self.source / "delete.go").unlink()
        dry = self.job.sync(dry_run=True)
        self.assertTrue(dry["would_commit"])
        self.assertEqual(self.head(), first["commit"])
        second = self.job.sync()
        self.assertNotIn("delete.go", self.git(self.remote, "ls-tree", "-r", "--name-only", second["commit"]).splitlines())
        os.symlink("/etc/passwd", self.source / "outside")
        with self.assertRaisesRegex(sync.SyncError, "Unsafe source symlink"):
            self.job.sync()
        self.assertEqual(self.head(), second["commit"])

    def test_symlinked_parent_cannot_read_outside_source(self):
        self.write("directory/file.go", "package original\n")
        self.git(self.source, "add", "directory/file.go")
        self.git(self.source, "commit", "-qm", "Track directory fixture")
        outside = self.root / "outside"
        outside.mkdir()
        (outside / "file.go").write_text("private outside content\n")
        (self.source / "directory/file.go").unlink()
        (self.source / "directory").rmdir()
        os.symlink(outside, self.source / "directory")
        with self.assertRaises(sync.SyncError):
            self.job.scan()

    def test_refuses_divergent_remote_and_invalid_configuration(self):
        first = self.job.sync()
        self.write("pending.go", "package pending\n")
        real_git = self.job.git

        def fail_push(root, *args, **kwargs):
            if args[0] == "push":
                raise sync.SyncError("offline")
            return real_git(root, *args, **kwargs)

        self.job.git = fail_push
        with self.assertRaises(sync.SyncError):
            self.job.sync()
        self.job.git = real_git
        # Another writer advances the backup branch independently.
        tree = self.git(self.remote, "rev-parse", first["commit"] + "^{tree}")
        other = self.git(self.remote, "commit-tree", tree, "-p", first["commit"], "-m", "Other writer")
        self.git(self.remote, "update-ref", "refs/heads/backup/source", other)
        with self.assertRaisesRegex(sync.SyncError, "diverged"):
            self.job.sync()
        self.assertEqual(self.head(), other)
        p = self.root / "config.json"
        for remote in ["https://user:secret@github.com/a/b.git", "http://github.com/a/b.git", "https://other.example/a/b.git"]:
            p.write_text(json.dumps({**self.config, "remote": remote}))
            with self.assertRaises(sync.SyncError):
                sync.load_config(p)


if __name__ == "__main__":
    unittest.main()
