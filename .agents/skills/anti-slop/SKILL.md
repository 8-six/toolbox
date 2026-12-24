---
name: anti-slop
description: Slop removal for anything a person will read. Use when writing, editing or reviewing prose, code, comments, configuration or CI.
---

**Slop** is output that costs the reader attention and gives nothing back. It looks finished, so nobody questions it, and
it usually comes from filling a shape (a section, a layer, a third bullet) instead of answering a need.

## The three tests

Every line passes all three, or goes:

1. **Delete it.** Name what the reader can no longer do or know. Nothing to name: it stays deleted.
2. **Move it to another project.** Still true there word for word: it says nothing about this one. Replace it with the
   fact that only fits here, such as a number, a name, a limit or a reason.
3. **Prove it.** Point to the code, the command output or the source behind it. No source: check it now, or say that it
   is not checked.

## Steps

1. Read the reference for each area the change touches:
   - **Writing** (docs, README, commits, PRs, messages to the user, error messages): [`writing.md`](references/writing.md).
   - **Code** (any language, tests and comments included): [`code.md`](references/code.md).
   - **Configuration** (YAML, TOML, Containerfile, CI, ignore files): [`configuration.md`](references/configuration.md).
2. Write the change.
3. Print the diff and put every added line through the three tests, one at a time. Done when each line has been judged in
   the printed diff, not from memory, and you have printed the diff again after the last cut.
4. Tell the user what you cut from your own work, in one line. Report slop that was already there, outside the lines you
   changed, in one more line with its file and place, and leave it as it is.

A line the user wrote or asked for is theirs. Question it in the report instead of cutting it.
