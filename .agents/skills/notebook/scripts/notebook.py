#!/usr/bin/env python3
"""Keep the tasks, plans and notes of a Git repository in .agents/notebook."""

import argparse
import fcntl
import os
import re
import secrets
import subprocess
import sys
import tempfile
from collections.abc import Iterator, Sequence
from contextlib import contextmanager
from dataclasses import dataclass, field, fields
from datetime import UTC, datetime, timedelta
from graphlib import CycleError, TopologicalSorter
from pathlib import Path

KINDS = ("decision", "fact", "preference", "note")
ID_LETTERS = "bcdfghjkmnpqrstvwxz"
CLAIM_LIFETIME = timedelta(days=30)
ESCAPES = {"\\": "\\\\", "\t": "\\t", "\n": "\\n"}
PLAN_TEMPLATE = "# {title}\n\n## Goal\n\n## Steps\n\n- [ ]\n"


class NotebookError(Exception):
    """A problem that the caller can fix."""


@dataclass
class Row:
    id: str


@dataclass
class Task(Row):
    title: str
    plan: str = ""
    needs: str = ""
    added: str = ""

    @property
    def needed_ids(self) -> list[str]:
        return self.needs.split(",") if self.needs else []


@dataclass
class Done(Row):
    title: str
    plan: str = ""
    finished: str = ""


@dataclass
class Note(Row):
    kind: str
    title: str
    text: str = ""
    updated: str = ""


@dataclass
class Claim(Row):
    owner: str
    since: str


@dataclass
class Plan:
    slug: str
    title: str
    ticked: int
    steps: int


@dataclass
class Notebook:
    folder: Path
    shared: Path
    owner: str
    tasks: list[Task] = field(default_factory=list)
    done: list[Done] = field(default_factory=list)
    notes: list[Note] = field(default_factory=list)
    claims: list[Claim] = field(default_factory=list)
    plans: list[Plan] = field(default_factory=list)
    problems: list[str] = field(default_factory=list)

    def open_needs(self, task: Task) -> list[str]:
        finished = {done.id for done in self.done}
        return [needed for needed in task.needed_ids if needed not in finished]

    def claim_of(self, task: Task) -> Claim | None:
        return next((claim for claim in self.claims if claim.id == task.id), None)

    def task(self, task_id: str) -> Task:
        for task in self.tasks:
            if task.id == task_id:
                return task

        if any(done.id == task_id for done in self.done):
            raise NotebookError(f"task {task_id} is already done")
        raise NotebookError(f"no open task {task_id}, see: notebook.py status")

    def require_plan(self, slug: str) -> None:
        if slug and slug not in {plan.slug for plan in self.plans}:
            raise NotebookError(f'no plan {slug}, create it with: notebook.py plan "<title>"')

    def new_id(self) -> str:
        rows: list[Row] = [*self.tasks, *self.done, *self.notes, *self.claims]
        used = {row.id for row in rows}

        while True:
            candidate = "".join(secrets.choice(ID_LETTERS) for _ in range(4))
            if candidate not in used:
                return candidate

    def save_tasks(self) -> None:
        self._save("tasks.tsv", Task, self.tasks)

    def save_done(self) -> None:
        self._save("done.tsv", Done, self.done)

    def save_notes(self) -> None:
        self._save("notes.tsv", Note, self.notes)

    def save_claims(self) -> None:
        write_rows(self.shared / "claims.tsv", Claim, self.claims)

    def _save(self, name: str, row_type: type[Row], rows: Sequence[Row]) -> None:
        self.prepare()
        write_rows(self.folder / name, row_type, rows)

    def prepare(self) -> None:
        self.folder.mkdir(parents=True, exist_ok=True)
        attributes = self.folder / ".gitattributes"
        if not attributes.exists():
            attributes.write_text("*.tsv merge=union\n", encoding="utf-8")


def escape(value: str) -> str:
    return "".join(ESCAPES.get(character, character) for character in value.replace("\r", ""))


def unescape(value: str) -> str:
    letters = {"\\": "\\", "t": "\t", "n": "\n"}
    return re.sub(r"\\([\\tn])", lambda match: letters[match[1]], value)


def write_rows(path: Path, row_type: type[Row], rows: Sequence[Row]) -> None:
    names = [column.name for column in fields(row_type)]
    lines = ["\t".join(names)]
    lines += ["\t".join(escape(getattr(row, name)) for name in names) for row in rows]

    with tempfile.NamedTemporaryFile(
        "w", dir=path.parent, prefix=path.name, delete=False, encoding="utf-8", newline="\n"
    ) as file:
        file.write("\n".join(lines) + "\n")
    os.chmod(file.name, 0o644)
    os.replace(file.name, path)


def read_rows[RowT: Row](path: Path, row_type: type[RowT], problems: list[str]) -> list[RowT]:
    if not path.exists():
        return []

    names = [column.name for column in fields(row_type)]
    rows: list[RowT] = []
    line_by_id: dict[str, int] = {}

    for number, line in enumerate(path.read_text(encoding="utf-8").split("\n"), start=1):
        cells = line.split("\t")
        if not line or (number == 1 and cells == names):
            continue

        if line.startswith(("<<<<<<<", "=======", ">>>>>>>", "|||||||")):
            problems.append(f"{path.name}:{number}: Git conflict, keep the rows and delete this line")
        elif number == 1:
            problems.append(f"{path.name}:1: the header must be: {' '.join(names)}, separated by tabs")
        elif len(cells) != len(names):
            problems.append(f"{path.name}:{number}: {len(cells)} columns, expected {len(names)}")
        elif cells[0] in line_by_id:
            problems.append(f"{path.name}:{number}: {cells[0]} is also on line {line_by_id[cells[0]]}, delete one")
        else:
            line_by_id[cells[0]] = number
            rows.append(row_type(*map(unescape, cells)))

    return rows


def read_plan(path: Path) -> Plan:
    title = path.stem
    ticked = steps = 0
    is_steps_section = is_code = False

    for line in path.read_text(encoding="utf-8").splitlines():
        if line.lstrip().startswith(("```", "~~~")):
            is_code = not is_code
        elif is_code:
            continue
        elif line.startswith("# ") and title == path.stem:
            title = line[2:].strip()
        elif re.match(r"##? ", line):
            is_steps_section = line.strip().lower() == "## steps"
        elif is_steps_section and (step := re.match(r"[-*] \[([ xX])\] +\S", line)):
            steps += 1
            ticked += step[1] != " "

    return Plan(path.stem, title, ticked, steps)


def find_problems(notebook: Notebook) -> Iterator[str]:
    slugs = {plan.slug for plan in notebook.plans}
    known = {task.id for task in notebook.tasks} | {done.id for done in notebook.done}

    for task in notebook.tasks:
        if task.plan and task.plan not in slugs:
            yield f"tasks.tsv: {task.id} belongs to plans/{task.plan}.md, which does not exist"
        for needed in task.needed_ids:
            if needed not in known:
                yield f"tasks.tsv: {task.id} needs {needed}, which does not exist"

    if circle := find_circle(notebook.tasks):
        yield f"tasks.tsv: {circle}"

    for note in notebook.notes:
        if note.kind not in KINDS:
            yield f"notes.tsv: {note.id} has the kind {note.kind!r}, expected one of: {' '.join(KINDS)}"


def find_circle(tasks: Sequence[Task]) -> str | None:
    try:
        TopologicalSorter({task.id: task.needed_ids for task in tasks}).prepare()
    except CycleError as error:
        return f"these tasks wait for each other: {' '.join(error.args[1])}"
    return None


def git(*arguments: str) -> str:
    result = subprocess.run(["git", *arguments], capture_output=True, text=True, check=False)
    if result.returncode != 0:
        raise NotebookError(f"git {arguments[0]}: {result.stderr.strip()}")
    return result.stdout.strip()


@contextmanager
def open_notebook() -> Iterator[Notebook]:
    root = Path(git("rev-parse", "--show-toplevel"))
    # Every worktree of the repository shares this folder, so a claim in one is seen in the others.
    shared = Path(git("rev-parse", "--path-format=absolute", "--git-common-dir")) / "notebook"
    shared.mkdir(exist_ok=True)

    branch = git("branch", "--show-current") or "detached"
    folder = root / ".agents" / "notebook"
    notebook = Notebook(folder, shared, f"{branch} in {root}")

    with open(shared / "lock", "w", encoding="utf-8") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)

        notebook.done = read_rows(folder / "done.tsv", Done, notebook.problems)
        # A union merge can bring back the row of a task that the other branch finished.
        finished = {done.id for done in notebook.done}
        tasks = read_rows(folder / "tasks.tsv", Task, notebook.problems)
        notebook.tasks = [task for task in tasks if task.id not in finished]

        notebook.notes = read_rows(folder / "notes.tsv", Note, notebook.problems)
        notebook.claims = read_rows(shared / "claims.tsv", Claim, notebook.problems)
        notebook.plans = [read_plan(path) for path in sorted((folder / "plans").glob("*.md"))]

        yield notebook


def one_line(value: str) -> str:
    title = " ".join(value.split())
    if not title:
        raise NotebookError("the title is empty")
    return title


def read_text(value: str) -> str:
    return (sys.stdin.read() if value == "-" else value).strip()


def today() -> str:
    return f"{datetime.now(UTC):%Y-%m-%d}"


def add_task(notebook: Notebook, arguments: argparse.Namespace) -> None:
    task = Task(notebook.new_id(), one_line(arguments.title), added=today())
    change_task(notebook, task, arguments)
    notebook.tasks.insert(0 if arguments.first else len(notebook.tasks), task)
    save_checked_tasks(notebook)

    print(task.id)


def edit_task(notebook: Notebook, arguments: argparse.Namespace) -> None:
    task = notebook.task(arguments.id)
    if arguments.title is not None:
        task.title = one_line(arguments.title)
    change_task(notebook, task, arguments)
    if arguments.first:
        notebook.tasks.remove(task)
        notebook.tasks.insert(0, task)
    save_checked_tasks(notebook)


def change_task(notebook: Notebook, task: Task, arguments: argparse.Namespace) -> None:
    if arguments.plan is not None:
        notebook.require_plan(arguments.plan)
        task.plan = arguments.plan
    if arguments.needs is not None:
        for needed in arguments.needs:
            if needed not in {done.id for done in notebook.done}:
                notebook.task(needed)
        task.needs = ",".join(dict.fromkeys(arguments.needs))


def save_checked_tasks(notebook: Notebook) -> None:
    if circle := find_circle(notebook.tasks):
        raise NotebookError(circle)
    notebook.save_tasks()


def require_free(notebook: Notebook, task: Task) -> None:
    claim = notebook.claim_of(task)
    if claim and claim.owner != notebook.owner:
        raise NotebookError(f"{task.id} was claimed by {claim.owner} at {claim.since}")

    waiting = notebook.open_needs(task)
    if waiting:
        raise NotebookError(f"{task.id} waits for {' '.join(waiting)}")


def claim_task(notebook: Notebook, arguments: argparse.Namespace) -> None:
    task = notebook.task(arguments.id)
    require_free(notebook, task)

    claim = notebook.claim_of(task)
    if claim:
        raise NotebookError(f"{task.id} was already claimed in this worktree at {claim.since}")

    now = datetime.now(UTC)
    oldest = f"{now - CLAIM_LIFETIME:%Y-%m-%dT%H:%MZ}"
    notebook.claims = [claim for claim in notebook.claims if claim.since > oldest]
    notebook.claims.append(Claim(task.id, notebook.owner, f"{now:%Y-%m-%dT%H:%MZ}"))
    notebook.save_claims()


def release_task(notebook: Notebook, arguments: argparse.Namespace) -> None:
    claim = notebook.claim_of(notebook.task(arguments.id))
    if not claim:
        raise NotebookError(f"{arguments.id} is not claimed")
    notebook.claims.remove(claim)
    notebook.save_claims()


def finish_task(notebook: Notebook, arguments: argparse.Namespace) -> None:
    task = notebook.task(arguments.id)
    require_free(notebook, task)

    # The claim stays: until this branch is merged, the task is still open in the other worktrees.
    notebook.done.append(Done(task.id, task.title, task.plan, today()))
    notebook.save_done()
    notebook.tasks.remove(task)
    notebook.save_tasks()


def drop_row(notebook: Notebook, arguments: argparse.Namespace) -> None:
    for note in notebook.notes:
        if note.id == arguments.id:
            notebook.notes.remove(note)
            notebook.save_notes()
            return

    task = notebook.task(arguments.id)
    notebook.tasks.remove(task)
    for other in notebook.tasks:
        other.needs = ",".join(needed for needed in other.needed_ids if needed != task.id)
    notebook.save_tasks()


def write_note(notebook: Notebook, arguments: argparse.Namespace) -> None:
    note = Note(notebook.new_id(), arguments.kind, one_line(arguments.title), read_text(arguments.text), today())
    notebook.notes.append(note)
    notebook.save_notes()

    print(note.id)


def rewrite_note(notebook: Notebook, arguments: argparse.Namespace) -> None:
    note = next((note for note in notebook.notes if note.id == arguments.id), None)
    if not note:
        raise NotebookError(f"no note {arguments.id}, see: notebook.py notes")

    note.kind = arguments.kind or note.kind
    if arguments.title is not None:
        note.title = one_line(arguments.title)
    if arguments.text is not None:
        note.text = read_text(arguments.text)
    note.updated = today()
    notebook.save_notes()


def create_plan(notebook: Notebook, arguments: argparse.Namespace) -> None:
    title = one_line(arguments.title)
    slug = re.sub(r"[\W_]+", "-", title.lower()).strip("-")[:60].strip("-")
    if not slug:
        raise NotebookError("the title needs a letter or a number, because it names the file")

    path = notebook.folder / "plans" / f"{slug}.md"
    if path.exists():
        raise NotebookError(f"{path} already exists")

    notebook.prepare()
    path.parent.mkdir(exist_ok=True)
    path.write_text(PLAN_TEMPLATE.format(title=title), encoding="utf-8")

    print(path)


def show_status(notebook: Notebook, _arguments: argparse.Namespace) -> None:
    ready: list[str] = []
    claimed: list[str] = []
    waiting: list[str] = []

    for task in notebook.tasks:
        line = f"  {task.id}  {task.title}" + (f"  [{task.plan}]" if task.plan else "")
        if needs := notebook.open_needs(task):
            waiting.append(f"{line}  (waits for {' '.join(needs)})")
        elif claim := notebook.claim_of(task):
            claimed.append(f"{line}  ({claim.owner}, since {claim.since})")
        else:
            ready.append(line)

    plans = []
    for plan in notebook.plans:
        progress = f"{plan.ticked} of {plan.steps} steps" if plan.steps else "no steps yet"
        plans.append(f"  {plan.slug}  {plan.title}  ({progress})")

    memory = [f"  {note.id}  {note.kind}: {note.title}" for note in notebook.notes if note.kind != "note"]
    notes = [f"  {note.id}  {note.title}" for note in notebook.notes if note.kind == "note"]

    sections = {
        "Problems": [f"  {problem}" for problem in find_problems(notebook)],
        "Ready": ready,
        "Claimed": claimed,
        "Waiting": waiting,
        "Plans": plans,
        "Memory": memory,
        "Notes": notes,
    }
    print("\n\n".join("\n".join([name, *lines]) for name, lines in sections.items() if lines) or "Empty notebook")


def show_row(notebook: Notebook, arguments: argparse.Namespace) -> None:
    rows: list[Row] = [*notebook.notes, *notebook.tasks, *notebook.done]
    for row in rows:
        if row.id == arguments.id:
            for column in fields(row):
                value = getattr(row, column.name)
                if value and column.name != "text":
                    print(f"{column.name}: {value}")
            if isinstance(row, Note) and row.text:
                print(f"\n{row.text}")
            return
    raise NotebookError(f"no task or note {arguments.id}")


def search(notebook: Notebook, arguments: argparse.Namespace) -> None:
    words = [word.casefold() for word in arguments.words]
    found = [("task", f"{task.id}  {task.title}", task.plan) for task in notebook.tasks]
    found += [("done", f"{done.id}  {done.title}", done.plan) for done in notebook.done]
    found += [(note.kind, f"{note.id}  {note.title}", note.text) for note in notebook.notes]
    for plan in notebook.plans:
        path = notebook.folder / "plans" / f"{plan.slug}.md"
        found.append(("plan", f"{plan.slug}  {plan.title}", path.read_text(encoding="utf-8")))

    lines = [
        f"{kind}  {label}" for kind, label, text in found if all(word in f"{label} {text}".casefold() for word in words)
    ]
    if not lines:
        raise NotebookError(f"nothing has all of: {' '.join(arguments.words)}")
    print("\n".join(lines))


def show_log(notebook: Notebook, arguments: argparse.Namespace) -> None:
    commit_by_id: dict[str, str] = {}
    path = notebook.folder / "done.tsv"

    if notebook.done and git("ls-files", str(path)):
        commit = ""
        for line in git("blame", "--line-porcelain", str(path)).split("\n"):
            if header := re.match(r"([0-9a-f]{40}) \d+ \d+", line):
                commit = header[1]
            elif line.startswith("\t"):
                commit_by_id[line[1:].split("\t")[0]] = commit[:10] if commit.strip("0") else "uncommitted"

    for done in notebook.done[-arguments.count :]:
        print(f"{done.finished}  {commit_by_id.get(done.id, 'uncommitted')}  {done.id}  {done.title}")


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(prog="notebook.py", description=__doc__, allow_abbrev=False)
    commands = parser.add_subparsers(metavar="command", required=True)

    def command(name: str, action: object, description: str) -> argparse.ArgumentParser:
        subparser = commands.add_parser(name, help=description, description=description, allow_abbrev=False)
        subparser.set_defaults(action=action)
        return subparser

    command("status", show_status, "show what is open, and the titles of the memory")
    command("check", check, "report broken rows, missing references and circles")

    for name, action, description in (
        ("add", add_task, "add a task and print its ID"),
        ("edit", edit_task, "change a task"),
    ):
        subparser = command(name, action, description)
        if name == "add":
            subparser.add_argument("title")
        else:
            subparser.add_argument("id")
            subparser.add_argument("--title")
        subparser.add_argument("--plan", help="file name of the plan, without .md; empty for none")
        subparser.add_argument("--needs", nargs="*", metavar="ID", help="tasks that must be done first")
        subparser.add_argument("--first", action="store_true", help="put it at the top")

    for name, action, description in (
        ("claim", claim_task, "take a task, so that no other session of this machine does"),
        ("release", release_task, "give a claimed task back"),
        ("done", finish_task, "move a task to done.tsv"),
        ("drop", drop_row, "delete a task or note"),
        ("show", show_row, "print a task or note in full"),
    ):
        command(name, action, description).add_argument("id")

    subparser = command("note", write_note, "write a note and print its ID")
    subparser.add_argument("kind", choices=KINDS)
    subparser.add_argument("title")
    subparser.add_argument("--text", default="", help="the body, or - to read it from standard input")

    subparser = command("rewrite", rewrite_note, "change a note")
    subparser.add_argument("id")
    subparser.add_argument("--kind", choices=KINDS)
    subparser.add_argument("--title")
    subparser.add_argument("--text", help="the body, or - to read it from standard input")

    command("plan", create_plan, "create a plan and print its path").add_argument("title")
    command("search", search, "find tasks, notes and plans").add_argument("words", nargs="+")

    subparser = command("log", show_log, "list the finished tasks with their commits, newest last")
    subparser.add_argument("--count", type=int, default=20)

    return parser


def check(notebook: Notebook, _arguments: argparse.Namespace) -> None:
    problems = list(find_problems(notebook))
    if problems:
        raise NotebookError("\n".join(["references to fix:", *problems]))
    print("No problems")


def main() -> None:
    arguments = build_parser().parse_args()
    try:
        with open_notebook() as notebook:
            if notebook.problems:
                raise NotebookError("\n".join([f"rows to fix in {notebook.folder}:", *notebook.problems]))
            arguments.action(notebook, arguments)
    except (NotebookError, OSError, UnicodeDecodeError) as error:
        sys.exit(f"notebook.py: {error}")


if __name__ == "__main__":
    main()
