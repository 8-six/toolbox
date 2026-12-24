# Configuration

- **Write only what differs from the default.** Check the default in the documentation of the installed version.
- **Every file has a consumer.** Name the program that reads it, or remove it. The same goes for ignore patterns,
  variables, packages and permissions.
- **One place per value.** Two files that must agree need a check that fails when they do not.
- **The key is the label.** A comment gives the reason for a value that looks wrong or arbitrary, such as a pinned
  version or a disabled check.
- **A silenced warning carries its reason** beside it.
- **Test the effect, not the text.** Ask the running program for the value it uses.

```yaml
# Slop
# ==== Network settings ====
network:
  # Set the port
  port: 8080        # the default
  retries: 0

# Instead
network:
  # The registry bans clients that retry a failed login.
  retries: 0
```
