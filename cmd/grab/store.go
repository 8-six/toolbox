package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const privateFile = 0o600

var (
	errBusy         = errors.New("another grab is running")
	errNotInstalled = errors.New("not installed")
	errAmbiguous    = errors.New("more than one project has this name")
)

type directories struct {
	data         string
	applications string
	binaries     string
}

func findDirectories() (directories, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return directories{}, err
	}

	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = filepath.Join(home, ".local", "share")
	}

	return directories{
		data:         filepath.Join(data, "grab"),
		applications: filepath.Join(data, "applications"),
		binaries:     filepath.Join(home, ".local", "bin"),
	}, nil
}

func (directories directories) stateFile() string {
	return filepath.Join(directories.data, "installed.json")
}

func (directories directories) temporary() string {
	return filepath.Join(directories.data, "temporary")
}

func (directories directories) projectDirectory(project repository) string {
	return filepath.Join(directories.data, "projects", strings.ToLower(project.owner), strings.ToLower(project.name))
}

// installedProject is one entry of installed.json.
type installedProject struct {
	Owner            string            `json:"owner"`
	Name             string            `json:"name"`
	IsPinned         bool              `json:"pinned"`
	IsAssetChosen    bool              `json:"asset_chosen"`
	SkipsAttestation bool              `json:"skips_attestation"`
	ChosenCommands   []string          `json:"chosen_commands"`
	Current          installedVersion  `json:"current"`
	Previous         *installedVersion `json:"previous"`
}

type installedVersion struct {
	Tag       string     `json:"version"`
	Published time.Time  `json:"published"`
	Installed time.Time  `json:"installed"`
	Asset     string     `json:"asset"`
	Checked   []string   `json:"checked"`
	Directory string     `json:"directory"`
	Commands  []command  `json:"commands"`
	Launchers []launcher `json:"launchers"`
}

// command is a program in the folder of a version, and the name to type.
type command struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func (project *installedProject) repository() repository {
	return repository{owner: project.Owner, name: project.Name}
}

type store struct {
	path     string
	projects []installedProject
}

func openStore(path string) (*store, error) {
	opened := &store{path: path}

	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return opened, nil
	}

	if err != nil {
		return nil, err
	}

	err = json.Unmarshal(content, &opened.projects)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	return opened, nil
}

// lock keeps a second grab from changing the same files. The kernel releases it when this process ends.
func (directories directories) lock() (*os.File, error) {
	err := os.MkdirAll(directories.data, directoryMode)
	if err != nil {
		return nil, err
	}

	file, err := os.OpenFile(filepath.Join(directories.data, "lock"), os.O_CREATE|os.O_RDWR, privateFile)
	if err != nil {
		return nil, err
	}

	err = unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if err != nil {
		return nil, errors.Join(errBusy, file.Close())
	}

	// An interrupted grab may have left its files here.
	err = os.RemoveAll(directories.temporary())
	if err == nil {
		err = os.Mkdir(directories.temporary(), directoryMode)
	}

	if err != nil {
		return nil, errors.Join(err, file.Close())
	}

	return file, nil
}

// find also accepts a command, because the project of helium is called helium-linux.
func (store *store) find(query string) (*installedProject, error) {
	var byName, byCommand []*installedProject

	for index := range store.projects {
		project := &store.projects[index]

		if project.repository().matches(query) {
			byName = append(byName, project)
		} else if project.Current.hasCommand(query) {
			byCommand = append(byCommand, project)
		}
	}

	found := slices.Concat(byName, byCommand)

	switch {
	case len(found) == 0:
		return nil, fmt.Errorf("%s: %w", query, errNotInstalled)
	case len(byName) > 1:
		return nil, fmt.Errorf("%w: use %s or %s", errAmbiguous, found[0].repository(), found[1].repository())
	default:
		return found[0], nil
	}
}

// put saves a project in the place of its older entry.
func (store *store) put(project *installedProject) error {
	store.drop(project.repository())
	store.projects = append(store.projects, *project)

	slices.SortFunc(store.projects, func(first, second installedProject) int {
		return strings.Compare(
			strings.ToLower(first.Name+"/"+first.Owner), strings.ToLower(second.Name+"/"+second.Owner))
	})

	return store.write()
}

func (store *store) remove(project repository) error {
	store.drop(project)

	return store.write()
}

func (store *store) drop(project repository) {
	store.projects = slices.DeleteFunc(slices.Clone(store.projects), func(other installedProject) bool {
		return other.repository().matches(project.String())
	})
}

func (store *store) write() error {
	content, err := json.MarshalIndent(store.projects, "", "  ")
	if err != nil {
		return err
	}

	return replaceFile(store.path, append(content, '\n'), privateFile)
}

// replaceFile leaves the old content or the new one if grab is interrupted.
func replaceFile(path string, content []byte, mode fs.FileMode) error {
	temporary := path + ".grab-new"

	err := os.WriteFile(temporary, content, mode)
	if err != nil {
		return err
	}

	return os.Rename(temporary, path)
}
