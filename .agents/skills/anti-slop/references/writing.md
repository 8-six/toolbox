# Writing

- **Start with the answer.** The first sentence is the one the reader would keep if they kept only one.
- **One idea per sentence**, with a subject that acts: "`up` creates the file", not "the file is created".
- **Use the plain word** the reader would say aloud, and the same word for the same thing every time.
- **Say it once.** A summary of a text that fits on one screen repeats it.
- **As many items as there are.** Two reasons are two reasons.
- **Match the form to the content.** Prose for reasoning, a list for parallel items, a table for items with several
  attributes, a heading once the reader needs to jump.
- **State limits as plainly as results.** What was not tested goes beside what was.
- **Error messages** name what failed and the next action, with the command when there is one.
- **Commit subjects** name the change in behaviour. The diff already shows the files.

| Slop                                                      | Instead                                                             |
| --------------------------------------------------------- | ------------------------------------------------------------------- |
| A powerful, flexible tool for managing browsers           | Runs a shared browser in rootless Podman                            |
| It's not just a config file, it's the heart of your setup | Settings live in `~/.config/neko/neko.conf`                         |
| This should significantly improve performance             | Starts in 2.5 s once the image is downloaded, measured once         |
| Something went wrong while processing your request        | `neko.conf:7: http_port: invalid port "80", expected 1024 to 65535` |
