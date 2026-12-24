package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	// currentLink leads to the version in use. The commands and the menu pass through it, so one rename changes them all.
	currentLink = "current"

	menuTimeout = 10 * time.Second
	writeBits   = 0o222
)

var errTaken = errors.New("already exists and is not from this project")

// activate puts a version in use. If a step fails, the version that was in use returns.
func (program *program) activate(ctx context.Context, project *installedProject, wanted *installedVersion) error {
	err := program.checkTaken(project, wanted)
	if err != nil {
		return err
	}

	err = program.link(project, wanted)
	if err != nil {
		if project.Current.Directory == "" {
			return errors.Join(err, program.unlink(project, wanted, nil))
		}

		return errors.Join(err, program.link(project, &project.Current), program.unlink(project, wanted, &project.Current))
	}

	err = program.unlink(project, &project.Current, wanted)

	program.refreshMenu(ctx)

	return err
}

// checkTaken refuses to replace a file that this project did not install.
func (program *program) checkTaken(project *installedProject, wanted *installedVersion) error {
	directory := program.directories.projectDirectory(project.repository())

	for _, entry := range wanted.Commands {
		name := filepath.Join(program.directories.binaries, entry.Name)

		_, err := os.Lstat(name)
		if err == nil && !leadsInside(name, directory) {
			return fmt.Errorf("%s %w", name, errTaken)
		}
	}

	for _, entry := range wanted.Launchers {
		name := program.launcherFile(entry)

		text, err := os.ReadFile(name)
		if err == nil && !strings.Contains(string(text), launcherMark(project)) {
			return fmt.Errorf("%s %w", name, errTaken)
		}
	}

	return nil
}

func leadsInside(link, directory string) bool {
	destination, err := os.Readlink(link)

	return err == nil && strings.HasPrefix(destination, directory+string(filepath.Separator))
}

func launcherMark(project *installedProject) string {
	return "X-Grab-Project=" + project.repository().String()
}

func (program *program) link(project *installedProject, wanted *installedVersion) error {
	directory := program.directories.projectDirectory(project.repository())
	current := filepath.Join(directory, currentLink)

	err := replaceLink(wanted.Directory, current)
	if err != nil {
		return err
	}

	for _, entry := range wanted.Commands {
		err = os.MkdirAll(program.directories.binaries, directoryMode)
		if err != nil {
			return err
		}

		err = replaceLink(filepath.Join(current, entry.Path), filepath.Join(program.directories.binaries, entry.Name))
		if err != nil {
			return err
		}
	}

	for _, entry := range wanted.Launchers {
		err = program.writeLauncher(project, entry, current)
		if err != nil {
			return err
		}
	}

	return nil
}

func (program *program) writeLauncher(project *installedProject, entry launcher, current string) error {
	text, err := os.ReadFile(filepath.Join(current, entry.Path))
	if err != nil {
		return err
	}

	icon := ""
	if entry.Icon != "" {
		icon = filepath.Join(current, entry.Icon)
	}

	desktop := desktopFile(string(text), filepath.Join(program.directories.binaries, entry.Command), icon)
	desktop = strings.Replace(desktop, "[Desktop Entry]", "[Desktop Entry]\n"+launcherMark(project), 1)

	err = os.MkdirAll(program.directories.applications, directoryMode)
	if err != nil {
		return err
	}

	return replaceFile(program.launcherFile(entry), []byte(desktop), privateFile)
}

func replaceLink(destination, name string) error {
	temporary := name + ".grab-new"

	err := os.Remove(temporary)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	err = os.Symlink(destination, temporary)
	if err != nil {
		return err
	}

	return os.Rename(temporary, name)
}

// unlink removes the commands and the menu entries of a version, except those that the kept version also has.
func (program *program) unlink(project *installedProject, unused, kept *installedVersion) error {
	directory := program.directories.projectDirectory(project.repository())

	var names []string

	for _, entry := range unused.Commands {
		name := filepath.Join(program.directories.binaries, entry.Name)

		if leadsInside(name, directory) && !kept.hasCommand(entry.Name) {
			names = append(names, name)
		}
	}

	for _, entry := range unused.Launchers {
		name := program.launcherFile(entry)

		text, err := os.ReadFile(name)
		if err == nil && strings.Contains(string(text), launcherMark(project)) && !kept.hasLauncher(name) {
			names = append(names, name)
		}
	}

	failures := make([]error, 0, len(names))

	for _, name := range names {
		failures = append(failures, os.Remove(name))
	}

	return errors.Join(failures...)
}

func (version *installedVersion) hasCommand(name string) bool {
	return version != nil && slices.ContainsFunc(version.Commands, func(entry command) bool {
		return entry.Name == name
	})
}

func (version *installedVersion) hasLauncher(name string) bool {
	return version != nil && slices.ContainsFunc(version.Launchers, func(entry launcher) bool {
		return filepath.Base(entry.Path) == filepath.Base(name)
	})
}

// refreshMenu updates which app opens which file. The menu itself needs nothing.
func (program *program) refreshMenu(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, menuTimeout)
	defer cancel()

	// Without desktop-file-utils there is no list to update.
	_ = exec.CommandContext(ctx, "update-desktop-database", "--quiet", program.directories.applications).Run()
}

// protect makes a version read-only, so that an app that updates itself cannot leave grab with the wrong version.
func protect(directory string) error {
	return changeModes(directory, func(mode fs.FileMode) fs.FileMode {
		return mode &^ writeBits
	})
}

func removeProtected(directory string) error {
	err := changeModes(directory, func(mode fs.FileMode) fs.FileMode {
		return mode | ownerWrite
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	return os.RemoveAll(directory)
}

func changeModes(directory string, change func(fs.FileMode) fs.FileMode) error {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }() // It was only used to find the files.

	return fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.Type()&fs.ModeSymlink != 0 {
			return err
		}

		information, err := entry.Info()
		if err != nil {
			return err
		}

		return root.Chmod(name, change(information.Mode().Perm()))
	})
}
