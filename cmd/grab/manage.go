package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

var errNoPrevious = errors.New("no earlier version to return to")

// change runs an action on the installed projects while no other grab does.
func (program *program) change(action func(opened *store) error) error {
	lock, err := program.directories.lock()
	if err != nil {
		return err
	}
	defer lock.Close()

	opened, err := openStore(program.directories.stateFile())
	if err != nil {
		return err
	}

	return action(opened)
}

// selected returns the projects that the user named, or all of them.
func (store *store) selected(names []string) ([]*installedProject, error) {
	projects := make([]*installedProject, 0, len(store.projects))

	if len(names) == 0 {
		for index := range store.projects {
			projects = append(projects, &store.projects[index])
		}

		return projects, nil
	}

	seen := map[*installedProject]bool{}

	for _, name := range names {
		project, err := store.find(name)
		if err != nil {
			return nil, err
		}

		if !seen[project] {
			seen[project] = true

			projects = append(projects, project)
		}
	}

	return projects, nil
}

// updates returns a plan for each project that has a newer release, and the failures of the others.
func (program *program) updates(ctx context.Context, projects []*installedProject) ([]*plan, error) {
	found := make([]*plan, len(projects))
	failures := make([]error, len(projects))
	slots := make(chan struct{}, parallelDownloads)

	var group sync.WaitGroup

	for index, project := range projects {
		group.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			found[index], failures[index] = program.updateOf(ctx, project)
		})
	}

	group.Wait()

	plans := make([]*plan, 0, len(found))

	for _, planned := range found {
		if planned != nil {
			plans = append(plans, planned)
		}
	}

	return plans, errors.Join(failures...)
}

func (program *program) updateOf(ctx context.Context, project *installedProject) (*plan, error) {
	latest, err := program.findRelease(ctx, project.repository(), "")
	if err != nil {
		return nil, err
	}

	// An installed prerelease may be newer than the latest release.
	if latest.Version == project.Current.Tag || !latest.Published.After(project.Current.Published) {
		return nil, nil //nolint:nilnil // No plan means that there is nothing to do.
	}

	planned := &plan{release: latest}
	planned.follow(project)

	err = planned.selectAsset(program.architecture)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", project.repository(), latest.Version, err)
	}

	return planned, nil
}

func (program *program) upgrade(ctx context.Context, names []string) error {
	return program.change(func(opened *store) error {
		projects, err := opened.selected(names)
		if err != nil {
			return err
		}

		program.stepf("Looking for new releases...")

		plans, failure := program.updates(ctx, program.unpinned(projects))
		if failure != nil {
			program.printError(failure)
		}

		if len(plans) == 0 && failure == nil {
			_, _ = fmt.Fprintln(program.stdout, " there is nothing to do")

			return nil
		}

		if len(plans) > 0 {
			err = program.carryOut(ctx, opened, plans)
		}

		if err == nil && failure != nil {
			return errSome
		}

		return err
	})
}

func (program *program) unpinned(projects []*installedProject) []*installedProject {
	return slices.DeleteFunc(projects, func(project *installedProject) bool {
		if project.IsPinned {
			program.warnf("%s: pinned at %s", project.Name, project.Current.Tag)
		}

		return project.IsPinned
	})
}

func (program *program) remove(ctx context.Context, names []string) error {
	return program.change(func(opened *store) error {
		projects, err := opened.selected(names)
		if err != nil {
			return err
		}

		program.printRemovals(projects)

		isAccepted, err := program.confirm("Do you want to remove these projects?")
		if err != nil {
			return err
		}

		if !isAccepted {
			return errCanceled
		}

		// The entries move in the list as others leave it.
		removed := make([]installedProject, 0, len(projects))
		for _, project := range projects {
			removed = append(removed, *project)
		}

		for index := range removed {
			_, _ = fmt.Fprintf(program.stdout, "(%d/%d) removing %s\n", index+1, len(removed), removed[index].Name)

			err = program.removeProject(opened, &removed[index])
			if err != nil {
				return err
			}
		}

		program.refreshMenu(ctx)

		return nil
	})
}

func (program *program) removeProject(opened *store, project *installedProject) error {
	err := program.unlink(project, &project.Current, nil)
	if err != nil {
		return err
	}

	directory := program.directories.projectDirectory(project.repository())

	err = removeProtected(directory)
	if err != nil {
		return err
	}

	// This fails when the owner has another project, which stays.
	_ = os.Remove(filepath.Dir(directory))

	return opened.remove(project.repository())
}

// rollback also pins the project, or the next upgrade would undo it.
func (program *program) rollback(ctx context.Context, name string) error {
	return program.change(func(opened *store) error {
		found, err := opened.find(name)
		if err != nil {
			return err
		}

		project := *found
		if project.Previous == nil {
			return fmt.Errorf("%s: %w", project.Name, errNoPrevious)
		}

		wanted := *project.Previous
		replaced := project.Current

		err = program.activate(ctx, &project, &wanted)
		if err != nil {
			return err
		}

		project.Current, project.Previous = wanted, &replaced
		project.IsPinned = true

		err = opened.put(&project)
		if err != nil {
			return errors.Join(err, program.link(&project, &replaced))
		}

		program.stepf("%s returned from %s to %s", project.Name, replaced.Tag, wanted.Tag)
		_, _ = fmt.Fprintf(program.stdout, " it is pinned; grab pin --off %s lets it upgrade again\n", project.Name)

		return nil
	})
}

func (program *program) pin(names []string, isPinned bool) error {
	return program.change(func(opened *store) error {
		projects, err := opened.selected(names)
		if err != nil {
			return err
		}

		for _, project := range projects {
			project.IsPinned = isPinned
		}

		return opened.write()
	})
}
