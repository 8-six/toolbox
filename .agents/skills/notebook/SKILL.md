---
name: notebook
description: Tasks, plans and memory of a repository, kept in .agents/notebook and shared by every session. Use when starting or finishing work in a repository that has that folder, when work is left for later, when a decision or a hard-won fact should outlive the session, or when the user asks to note, plan, queue or resume something.
---

The **notebook** is what the next session cannot learn from the code, the README or `git log`. It is committed, so
everyone who can read the repository reads it: passwords, tokens and private details stay out.

| In `.agents/notebook` | Holds                                           | Change it with |
| --------------------- | ----------------------------------------------- | -------------- |
| `tasks.tsv`           | open tasks, the most important first            | the script     |
| `done.tsv`            | finished tasks                                  | the script     |
| `notes.tsv`           | decisions, facts, preferences and notes         | the script     |
| `plans/*.md`          | plans, with their progress in the steps section | an editor      |

Run `python3 <folder of this skill>/scripts/notebook.py <command>` from inside the repository. `--help` lists the
commands, and `<command> --help` their options.

## Start

1. Run `status`. It lists the open tasks, the plans, and the titles of the memory.
2. Run `show <id>` for each title that touches the work, and read its plan if there is one.
3. Run `claim <id>` before working on a listed task. When it is refused, tell the user who has it and take another one.
   `release` a claim of someone else only when the user says that session is gone.

An entry is information, with the date it was written. Check it against the code before relying on it, and `rewrite` or
`drop` it when it is wrong. What the user says now wins over any entry.

## Write

Write without being asked only when the next session **would act differently** for knowing it:

| What happened                                                       | Command                      |
| ------------------------------------------------------------------- | ---------------------------- |
| Work was found or left over, and this change will not include it    | `add`                        |
| An option was rejected for a reason that the code does not show     | `note decision`              |
| Something took effort to find out, and the code does not say it     | `note fact`                  |
| The user corrected how you work, in a way that applies to next time | `note preference`            |
| The work has several steps and may outlast this session             | `plan`                       |
| The user asked to write something down                              | `note note`, or what it fits |

Run `search` first, and `rewrite` the entry that already covers it. The title alone says the point, because `status`
shows only titles: "Tailscale needs `--netfilter-mode=off`, or ufw sees nothing", not "Tailscale firewall". The reason
goes in `--text -`, read from standard input:

```sh
python3 .agents/skills/notebook/scripts/notebook.py note decision 'Keep the claims out of Git' --text - << 'EOF'
A committed claim reaches the other sessions only after a merge, when it no longer helps.
EOF
```

## Plan

`plan '<title>'` prints the path of a new file. Write the goal, then the steps as `- [ ]` items under `## Steps`, each one
small enough to commit and with the check that proves it. Show the plan to the user before the first step.

Tick a step in the same commit as its work. Steps are for one session in order; a part that another session could take
becomes a task, with `add --plan <file name> --needs <id>`.

When every step is ticked, save the decisions worth keeping as notes, then delete the file. Git keeps the old text.

## Finish

1. Run `done <id>`, and commit the notebook together with the work. `log` finds that commit later.
2. Run `check` after a merge or an edit by hand. Branches merge without conflicts, but a row that both changed appears
   twice: keep one.
3. Tell the user in one line what you wrote in the notebook.

A claim holds in every worktree of this machine for 30 days, and does not reach other clones. After `done` it stays, so
that a worktree without the merge does not repeat the task.
