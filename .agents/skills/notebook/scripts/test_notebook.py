import os
import subprocess
import sys
import tempfile
import unittest
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

SCRIPT = Path(__file__).with_name("notebook.py")


class NotebookTest(unittest.TestCase):
    def setUp(self) -> None:
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.home = Path(temporary.name).resolve()
        self.root = self.home / "project"
        self.folder = self.root / ".agents" / "notebook"
        self.root.mkdir()

        self.git("init", "-q", "-b", "main")
        self.git("commit", "-q", "--allow-empty", "-m", "start")

    def git(self, *arguments: str, directory: Path | None = None) -> str:
        environment = os.environ | {
            "GIT_AUTHOR_NAME": "Test",
            "GIT_AUTHOR_EMAIL": "test@example.org",
            "GIT_COMMITTER_NAME": "Test",
            "GIT_COMMITTER_EMAIL": "test@example.org",
            "GIT_CONFIG_GLOBAL": "/dev/null",
        }
        command = ["git", *arguments]
        return subprocess.run(
            command, cwd=directory or self.root, env=environment, check=True, capture_output=True, text=True
        ).stdout.strip()

    def execute(
        self, *arguments: str, directory: Path | None = None, text: str = ""
    ) -> subprocess.CompletedProcess[str]:
        command = [sys.executable, str(SCRIPT), *arguments]
        return subprocess.run(command, cwd=directory or self.root, input=text, capture_output=True, text=True)

    def run_ok(self, *arguments: str, directory: Path | None = None, text: str = "") -> str:
        result = self.execute(*arguments, directory=directory, text=text)
        self.assertEqual(result.returncode, 0, result.stderr)
        return result.stdout.strip()

    def assert_refused(self, message: str, *arguments: str, directory: Path | None = None) -> None:
        result = self.execute(*arguments, directory=directory)
        self.assertEqual(result.returncode, 1, result.stdout)
        self.assertIn(message, result.stderr)
        self.assertNotIn("Traceback", result.stderr)

    def commit(self, message: str) -> None:
        self.git("add", "-A")
        self.git("commit", "-q", "-m", message)

    def test_status_writes_nothing_to_the_repository(self) -> None:
        self.assertEqual(self.run_ok("status"), "Empty notebook")
        self.assertEqual(self.git("status", "--porcelain"), "")

    def test_a_task_waits_until_its_needs_are_done(self) -> None:
        first = self.run_ok("add", "Write the parser")
        second = self.run_ok("add", "Use the parser", "--needs", first)

        self.assertIn(f"Waiting\n  {second}  Use the parser  (waits for {first})", self.run_ok("status"))
        self.assert_refused(f"waits for {first}", "claim", second)
        self.assert_refused(f"waits for {first}", "done", second)

        self.run_ok("done", first)
        self.assertEqual(self.run_ok("status"), f"Ready\n  {second}  Use the parser")

    def test_tasks_cannot_wait_for_each_other(self) -> None:
        first = self.run_ok("add", "One")
        second = self.run_ok("add", "Two", "--needs", first)

        self.assert_refused("wait for each other", "edit", first, "--needs", second)
        self.assert_refused("no open task zzzz", "edit", first, "--needs", "zzzz")
        self.assertIn(f"Ready\n  {first}", self.run_ok("status"))

    def test_first_moves_a_task_to_the_top(self) -> None:
        first = self.run_ok("add", "One")
        second = self.run_ok("add", "Two")
        self.run_ok("edit", second, "--first")

        self.assertEqual(self.run_ok("status"), f"Ready\n  {second}  Two\n  {first}  One")

    def test_drop_frees_the_tasks_that_waited(self) -> None:
        first = self.run_ok("add", "One")
        second = self.run_ok("add", "Two", "--needs", first)
        self.run_ok("drop", first)

        self.assertEqual(self.run_ok("status"), f"Ready\n  {second}  Two")

    def test_a_claim_reaches_the_other_worktrees(self) -> None:
        task = self.run_ok("add", "Shared")
        self.commit("add a task")
        other = self.home / "other"
        self.git("worktree", "add", "-q", "-b", "other", str(other))

        self.run_ok("claim", task)
        self.assert_refused("already claimed in this worktree", "claim", task)
        self.assert_refused(f"was claimed by main in {self.root}", "claim", task, directory=other)

        self.run_ok("done", task)
        self.assert_refused(f"was claimed by main in {self.root}", "claim", task, directory=other)

        self.run_ok("release", task, directory=other)
        self.run_ok("claim", task, directory=other)

    def test_parallel_writes_keep_every_row(self) -> None:
        with ThreadPoolExecutor(8) as pool:
            list(pool.map(lambda number: self.run_ok("add", f"Task {number}"), range(24)))

        self.assertEqual(self.run_ok("status").count("  Task "), 24)

    def test_only_one_of_many_sessions_claims_a_task(self) -> None:
        task = self.run_ok("add", "Wanted")
        with ThreadPoolExecutor(8) as pool:
            results = list(pool.map(lambda _: self.execute("claim", task).returncode, range(8)))

        self.assertEqual(sorted(results), [0] + [1] * 7)

    def test_branches_merge_without_conflicts(self) -> None:
        old = self.run_ok("add", "Old")
        self.commit("add a task")

        self.git("switch", "-q", "-c", "side")
        self.run_ok("add", "From side")
        self.commit("side")

        self.git("switch", "-q", "main")
        self.run_ok("done", old)
        self.run_ok("add", "From main")
        self.commit("main")
        self.git("merge", "-q", "--no-edit", "side")

        status = self.run_ok("status")
        self.assertIn("From side", status)
        self.assertIn("From main", status)
        self.assertNotIn("Old", status)
        self.assertEqual(self.run_ok("check"), "No problems")

    def test_two_branches_can_start_the_notebook(self) -> None:
        self.git("switch", "-q", "-c", "side")
        self.run_ok("add", "From side")
        self.commit("side")

        self.git("switch", "-q", "main")
        self.run_ok("add", "From main")
        self.commit("main")
        self.git("merge", "-q", "--no-edit", "side")

        self.assertEqual(self.run_ok("status").count("From"), 2)

    def test_a_note_keeps_its_exact_text(self) -> None:
        text = 'path\\to\\new\n\ttab and "quotes"\u2028\nação'
        note = self.run_ok("note", "fact", "Odd  \n characters", "--text", "-", text=text)

        self.assertEqual(len((self.folder / "notes.tsv").read_text().split("\n")), 3)
        self.assertTrue(self.run_ok("show", note).endswith(text))
        self.assertIn("Memory\n  " + note + "  fact: Odd characters", self.run_ok("status"))

        self.run_ok("rewrite", note, "--title", "New")
        self.assertTrue(self.run_ok("show", note).endswith(text))

    def test_search_reads_tasks_notes_and_plans(self) -> None:
        self.run_ok("add", "Fix the Parser")
        self.run_ok("note", "decision", "Use TSV", "--text", "the parser stays small")
        path = Path(self.run_ok("plan", "Release"))
        path.write_text("# Release\n\nNeeds the parser.\n")

        self.assertEqual(self.run_ok("search", "parser").count("\n"), 2)
        self.assertIn("Use TSV", self.run_ok("search", "SMALL", "tsv"))
        self.assert_refused("nothing has all of", "search", "absent")

    def test_only_the_steps_section_counts_as_progress(self) -> None:
        path = Path(self.run_ok("plan", "Olá, New Login!"))
        self.assertEqual(path, self.folder / "plans" / "olá-new-login.md")
        self.assertIn("(no steps yet)", self.run_ok("status"))
        path.write_text(
            "# New login\n\n- [x] not a step\n\n## Steps\n\n- [x] One\n- [ ] Two\n\n```\n- [x] code\n```\n\n"
            "### Later\n\n- [ ] Three\n\n## Risks\n\n- [x] not a step\n"
        )

        self.assertIn("olá-new-login  New login  (1 of 3 steps)", self.run_ok("status"))
        self.assert_refused("already exists", "plan", "olá new login")

    def test_a_task_needs_an_existing_plan(self) -> None:
        self.assert_refused("no plan ghost", "add", "Task", "--plan", "ghost")

        path = Path(self.run_ok("plan", "Login"))
        task = self.run_ok("add", "Task", "--plan", "login")
        path.unlink()
        self.assert_refused("plans/login.md, which does not exist", "check")
        self.assertIn("Problems", self.run_ok("status"))

        self.run_ok("edit", task, "--plan", "")
        self.assertEqual(self.run_ok("check"), "No problems")

    def test_broken_files_stop_every_write(self) -> None:
        task = self.run_ok("add", "One")
        path = self.folder / "tasks.tsv"
        good = path.read_text()

        for damage, message in (
            (f"{good}abcd\ttoo few\n", "tasks.tsv:3: 2 columns, expected 5"),
            (good + good.split("\n")[1] + "\n", f"tasks.tsv:3: {task} is also on line 2"),
            (f"{good}<<<<<<< HEAD\n", "tasks.tsv:3: Git conflict"),
            (good.split("\n", 1)[1], "tasks.tsv:1: the header must be"),
        ):
            with self.subTest(message):
                path.write_text(damage)
                self.assert_refused(message, "add", "Two")
                self.assert_refused(message, "check")
                self.assertEqual(path.read_text(), damage)

    def test_log_finds_the_commit_that_finished_a_task(self) -> None:
        first = self.run_ok("add", "One")
        second = self.run_ok("add", "Two")
        self.run_ok("done", first)
        self.commit("finish one")
        self.run_ok("done", second)

        lines = self.run_ok("log").split("\n")
        self.assertIn(f"{self.git('rev-parse', 'HEAD')[:10]}  {first}  One", lines[0])
        self.assertIn(f"uncommitted  {second}  Two", lines[1])
        self.assertNotIn("One", self.run_ok("log", "--count", "1"))
        self.assert_refused("is already done", "claim", first)

    def test_it_needs_a_repository(self) -> None:
        self.assert_refused("not a git repository", "status", directory=self.home)


if __name__ == "__main__":
    unittest.main()
