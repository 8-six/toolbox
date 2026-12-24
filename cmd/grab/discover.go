package main

import (
	"bytes"
	"cmp"
	"context"
	"debug/elf"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	extractTimeout = 2 * time.Minute
	libraryTimeout = 5 * time.Second
	executableBits = 0o111

	// menuDirectory has the menu entry and the icon that come from inside an AppImage.
	menuDirectory = ".grab-menu"
)

var errNoProgram = errors.New("no program for Linux in the file")

// content is what grab found in the unpacked files.
type content struct {
	commands  []command
	launchers []launcher
	missing   []string
}

// tree is the unpacked files, by their path inside the folder.
type tree struct {
	root     *os.Root
	files    []string
	programs []string
	scripts  []string
}

func readTree(root *os.Root) (*tree, error) {
	found := &tree{root: root}

	err := fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}

		// This follows a link, and fails for one that leads nowhere.
		information, err := root.Stat(name)
		if err != nil || !information.Mode().IsRegular() {
			return nil //nolint:nilerr // A broken link is of no use to grab, and does no harm to the project.
		}

		found.files = append(found.files, name)

		switch isExecutable := information.Mode()&executableBits != 0; {
		case isProgram(root, name):
			found.programs = append(found.programs, name)
		case isExecutable && isScript(root, name):
			found.scripts = append(found.scripts, name)
		default:
		}

		return nil
	})

	return found, err
}

// isProgram tells a program from a library, since both may have the same type of ELF file.
func isProgram(root *os.Root, name string) bool {
	file, err := root.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()

	binary, err := elf.NewFile(file)
	if err != nil {
		return false
	}

	if binary.Type == elf.ET_EXEC {
		return true
	}

	flags, err := binary.DynValue(elf.DT_FLAGS_1)
	isPositionIndependent := err == nil && len(flags) > 0 && flags[0]&uint64(elf.DF_1_PIE) != 0

	hasInterpreter := slices.ContainsFunc(binary.Progs, func(segment *elf.Prog) bool {
		return segment.Type == elf.PT_INTERP
	})

	return binary.Type == elf.ET_DYN && (isPositionIndependent || hasInterpreter && !isLibrary(name))
}

func isLibrary(name string) bool {
	return regexp.MustCompile(`\.so(\.\d+)*$`).MatchString(name)
}

func isScript(root *os.Root, name string) bool {
	file, err := root.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()

	start := make([]byte, len("#!"))
	_, err = io.ReadFull(file, start)

	return err == nil && string(start) == "#!"
}

// discover finds the commands and the menu entries of an unpacked release.
func (program *program) discover(ctx context.Context, plan *plan, directory string) (content, error) {
	if assetForm(plan.asset.Name) == formAppImage {
		err := program.extractMenu(ctx, directory, programName(plan.asset.Name))
		if err != nil {
			program.warnf("%s gets no menu entry: %v", plan.repository.name, err)
		}
	}

	root, err := os.OpenRoot(directory)
	if err != nil {
		return content{}, err
	}
	defer func() { _ = root.Close() }() // It was only read.

	files, err := readTree(root)
	if err != nil {
		return content{}, err
	}

	entries := files.menuEntries()

	paths, err := files.commandPaths(plan, entries)
	if err != nil {
		return content{}, err
	}

	var found content

	for _, file := range paths {
		// A zip made on Windows does not say which files are programs.
		err = root.Chmod(file, programMode)
		if err != nil {
			return content{}, err
		}

		name := path.Base(file)
		if !slices.Contains(plan.commands, name) {
			name = programName(name)
		}

		found.commands = append(found.commands, command{Name: name, Path: file})
	}

	for _, entry := range entries {
		found.launchers = append(found.launchers, files.launcherOf(entry, found.commands))
	}

	if assetForm(plan.asset.Name) != formAppImage {
		found.missing = files.missingLibraries(ctx, paths)
	}

	return found, nil
}

// commandPaths chooses what goes to PATH: what the user named, else the program of the menu entry, else the content of
// bin, else the programs nearest to the top.
func (files *tree) commandPaths(plan *plan, entries []menuEntry) ([]string, error) {
	if len(plan.commands) > 0 {
		return files.named(plan.commands)
	}

	candidates := files.programs
	if len(candidates) == 0 {
		candidates = slices.DeleteFunc(slices.Clone(files.scripts), func(name string) bool {
			return path.Ext(name) == ".sh" || slices.Contains([]string{"install", "configure"}, path.Base(name))
		})
	}

	if len(candidates) == 0 {
		return nil, fmt.Errorf("%w %s", errNoProgram, plan.asset.Name)
	}

	for _, entry := range entries {
		started := slices.IndexFunc(candidates, func(name string) bool {
			return path.Base(name) == path.Base(entry.program())
		})
		if started >= 0 {
			return candidates[started : started+1], nil
		}
	}

	everything := slices.Concat(files.programs, files.scripts)

	inBin := slices.IndexFunc(everything, func(name string) bool {
		return path.Base(path.Dir(name)) == "bin"
	})
	if inBin >= 0 {
		return beside(everything, everything[inBin]), nil
	}

	return files.nearestPrograms(candidates, plan.repository.name), nil
}

func (files *tree) nearestPrograms(candidates []string, projectName string) []string {
	nearest := slices.MinFunc(candidates, func(first, second string) int {
		return cmp.Compare(strings.Count(first, "/"), strings.Count(second, "/"))
	})
	programs := beside(candidates, nearest)

	// An app with its own libraries also has helpers, which are not commands.
	if slices.ContainsFunc(files.files, isLibrary) {
		main := slices.IndexFunc(programs, func(name string) bool {
			return strings.EqualFold(programName(path.Base(name)), projectName)
		})
		if main >= 0 {
			return programs[main : main+1]
		}
	}

	return programs
}

func beside(names []string, chosen string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		return path.Dir(name) != path.Dir(chosen)
	})
}

func (files *tree) named(commands []string) ([]string, error) {
	paths := make([]string, 0, len(commands))
	candidates := slices.Concat(files.programs, files.scripts)

	for _, wanted := range commands {
		index := slices.IndexFunc(candidates, func(name string) bool {
			return path.Base(name) == wanted
		})

		if index < 0 {
			return nil, fmt.Errorf("%w is called %s; it has %s", errNoProgram, wanted, strings.Join(candidates, ", "))
		}

		paths = append(paths, candidates[index])
	}

	return paths, nil
}

// missingLibraries returns the libraries that neither the project nor the system has.
func (files *tree) missingLibraries(ctx context.Context, programs []string) []string {
	ctx, cancel := context.WithTimeout(ctx, libraryTimeout)
	defer cancel()

	// Debian keeps ldconfig out of the PATH of users.
	system, err := exec.CommandContext(ctx, "/sbin/ldconfig", "-p").Output()
	if err != nil {
		return nil
	}

	var missing []string

	for _, name := range programs {
		for _, library := range files.importedLibraries(name) {
			isOwn := slices.ContainsFunc(files.files, func(file string) bool {
				return path.Base(file) == library
			})

			if !isOwn && !bytes.Contains(system, []byte("\t"+library+" ")) && !slices.Contains(missing, library) {
				missing = append(missing, library)
			}
		}
	}

	return missing
}

func (files *tree) importedLibraries(name string) []string {
	file, err := files.root.Open(name)
	if err != nil {
		return nil
	}
	defer file.Close()

	binary, err := elf.NewFile(file)
	if err != nil {
		return nil
	}

	libraries, err := binary.ImportedLibraries()
	if err != nil {
		return nil
	}

	return libraries
}

// extractMenu copies the menu entry and the icon out of an AppImage. Only the file itself can unpack its content.
func (program *program) extractMenu(ctx context.Context, directory, name string) error {
	temporary, err := os.MkdirTemp(program.directories.temporary(), "appimage-*")
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, extractTimeout)
	defer cancel()

	extraction := exec.CommandContext(ctx, filepath.Join(directory, name), "--appimage-extract")
	extraction.Dir = temporary

	output, err := extraction.CombinedOutput()
	if err != nil {
		return fmt.Errorf("--appimage-extract: %w: %s", err, lastLine(output))
	}

	root, err := os.OpenRoot(filepath.Join(temporary, "squashfs-root"))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }() // It was only read.

	entries, err := fs.Glob(root.FS(), "*.desktop")
	if err != nil {
		return err
	}

	if len(entries) == 0 {
		return fmt.Errorf("the .desktop file: %w", errNotFound)
	}

	menu := filepath.Join(directory, menuDirectory)

	err = os.Mkdir(menu, directoryMode)
	if err != nil {
		return err
	}

	err = copyFrom(root, entries[0], filepath.Join(menu, entries[0]))
	if err != nil {
		return err
	}

	return copyIcon(root, entries[0], menu)
}

func copyIcon(root *os.Root, entryName, menu string) error {
	files, err := readTree(root)
	if err != nil {
		return err
	}

	text, err := root.ReadFile(entryName)
	if err != nil {
		return err
	}

	icon := files.icon(menuEntry{path: entryName, text: string(text)}.icon())
	if icon == "" {
		return nil
	}

	return copyFrom(root, icon, filepath.Join(menu, path.Base(icon)))
}

// copyFrom reads inside the root, so that a link in the AppImage cannot lead to a file of the user.
func copyFrom(root *os.Root, name, destination string) error {
	text, err := root.ReadFile(name)
	if err != nil {
		return err
	}

	return os.WriteFile(destination, text, privateFile)
}

func lastLine(output []byte) string {
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")

	return lines[len(lines)-1]
}
