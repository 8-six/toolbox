# Code

- **Write for the caller that exists.** A parameter, interface, option or layer arrives with its second real user.
- **Handle the failures that can happen,** where something can be done about them. Let every other error travel up with
  what was being attempted.
- **Reuse before writing.** Search the project and the standard library first.
- **Change what was asked.** Renames and reformatting outside the change go in a separate one.
- **A finished change leaves one version**: the old path, its flag and its tests go with it.
- **A test fails when a behaviour someone relies on breaks.** Its expected value is worked out by hand, not by the logic
  under test. Break the code once and watch the test go red.

## Comments

A comment gives the reason that the code cannot show: a constraint from outside, a surprising order, a workaround and
what forces it. Plain sentences, next to the line they explain. Names and blank lines divide the code; a block that seems
to need a title wants to be a function. A public API used from another package also gets one sentence per name, with what
its signature leaves out.

```go
// Slop
// Remove the profile locks
removeProfileLocks(profile)

// Earns its place
// Chromium leaves these behind when it is killed, and then refuses to open the profile.
removeProfileLocks(profile)
```

```go
// Slop: the check cannot fail, and hides the day it does.
if config != nil && config.Port != 0 {
	start(config)
}

// Instead
start(config)
```
