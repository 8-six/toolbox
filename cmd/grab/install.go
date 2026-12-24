package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const parallelDownloads = 4

var (
	errCanceled = errors.New("nothing changed")
	errSome     = errors.New("some projects were not installed")
)

// plan is one project to install, and what became of it.
type plan struct {
	repository       repository
	release          release
	asset            asset
	installed        *installedProject
	isAssetChosen    bool
	skipsAttestation bool
	commands         []string

	file    string
	checked []string
	err     error
}

type installOptions struct {
	assetPattern     string
	commands         []string
	skipsAttestation bool
}

func (program *program) install(ctx context.Context, targets []string, options installOptions) error {
	lock, err := program.directories.lock()
	if err != nil {
		return err
	}
	defer lock.Close()

	opened, err := openStore(program.directories.stateFile())
	if err != nil {
		return err
	}

	program.stepf("Resolving releases...")

	plans := make([]*plan, 0, len(targets))
	seen := map[string]bool{}

	for _, target := range targets {
		planned, err := program.planInstall(ctx, opened, target, options)
		if err != nil {
			return err
		}

		if key := strings.ToLower(planned.repository.String()); !seen[key] {
			seen[key] = true

			plans = append(plans, planned)
		}
	}

	return program.carryOut(ctx, opened, plans)
}

func (program *program) planInstall(
	ctx context.Context, opened *store, target string, options installOptions,
) (*plan, error) {
	project, version, err := parseTarget(target)
	if err != nil {
		return nil, err
	}

	found, err := program.findRelease(ctx, project, version)
	if err != nil {
		return nil, err
	}

	planned := &plan{repository: project, release: found}

	installed, err := opened.find(project.String())
	if err == nil {
		planned.follow(installed)

		if installed.Current.Tag == found.Version {
			program.warnf("%s-%s is up to date -- reinstalling", project.name, found.Version)
		}
	}

	planned.skipsAttestation = planned.skipsAttestation || options.skipsAttestation

	if len(options.commands) > 0 {
		planned.commands = options.commands
	}

	if options.assetPattern != "" {
		planned.isAssetChosen = true
		planned.asset, err = findAsset(found.Assets, options.assetPattern)
	} else {
		err = planned.selectAsset(program.architecture)
	}

	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", project, found.Version, err)
	}

	return planned, nil
}

// follow repeats the choices of the installed version.
func (plan *plan) follow(installed *installedProject) {
	copied := *installed

	plan.repository = copied.repository()
	plan.installed = &copied
	plan.isAssetChosen = copied.IsAssetChosen
	plan.skipsAttestation = copied.SkipsAttestation
	plan.commands = copied.ChosenCommands
}

func (plan *plan) selectAsset(architecture string) error {
	if plan.installed != nil {
		earlier := plan.installed.Current

		same, isFound := sameAsset(plan.release.Assets, plan.release.Version, earlier.Asset, earlier.Tag)
		if isFound {
			plan.asset = same

			return nil
		}

		if plan.isAssetChosen {
			return fmt.Errorf("%w: none is like %s; choose another with grab install --asset; it has %s",
				errNoAsset, earlier.Asset, assetNames(plan.release.Assets))
		}
	}

	var err error

	plan.asset, err = chooseAsset(plan.release.Assets, architecture, plan.repository.name)

	return err
}

// carryOut shows the plans, asks, downloads all of them at the same time, and installs one by one.
func (program *program) carryOut(ctx context.Context, opened *store, plans []*plan) error {
	program.printPlans(plans)

	isAccepted, err := program.confirm("Proceed with installation?")
	if err != nil {
		return err
	}

	if !isAccepted {
		return errCanceled
	}

	program.stepf("Retrieving files...")
	program.downloadAll(ctx, plans)

	if ctx.Err() != nil {
		return ctx.Err()
	}

	program.stepf("Processing changes...")

	hasFailed := false

	for index, planned := range plans {
		if planned.err == nil {
			_, _ = fmt.Fprintf(program.stdout, "(%d/%d) %s %s\n",
				index+1, len(plans), planned.action(), planned.repository.name)
			planned.err = program.apply(ctx, opened, planned)
		}

		// The files may be large, and the next project needs space.
		_ = os.Remove(planned.file)

		if planned.err != nil {
			hasFailed = true

			program.printError(fmt.Errorf("%s: %w", planned.repository, planned.err))
		}
	}

	if hasFailed {
		return errSome
	}

	return nil
}

func (plan *plan) action() string {
	switch {
	case plan.installed == nil:
		return "installing"
	case plan.installed.Current.Tag == plan.release.Version:
		return "reinstalling"
	case plan.release.Published.Before(plan.installed.Current.Published):
		return "downgrading"
	default:
		return "upgrading"
	}
}

func (program *program) downloadAll(ctx context.Context, plans []*plan) {
	bars := program.startProgress(plans)
	slots := make(chan struct{}, parallelDownloads)

	var group sync.WaitGroup

	for index, planned := range plans {
		planned.file = filepath.Join(program.directories.temporary(), strconv.Itoa(index))

		group.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			planned.err = program.download(ctx, planned.asset, planned.file, bars.lines[index])
		})
	}

	group.Wait()
	bars.stop()
}

// apply verifies, unpacks and puts in use one downloaded project.
func (program *program) apply(ctx context.Context, opened *store, plan *plan) error {
	var err error

	plan.checked, err = program.verify(ctx, plan, plan.file)
	if err != nil {
		return err
	}

	if len(plan.checked) == 0 {
		program.warnf("%s publishes nothing to verify %s with", plan.repository.name, plan.asset.Name)
	}

	version, missing, err := program.unpackVersion(ctx, plan)
	if err != nil {
		return err
	}

	err = program.use(ctx, opened, plan, version)
	if err != nil {
		return errors.Join(err, removeProtected(program.versionDirectory(plan.repository, version)))
	}

	program.printInstalled(version, missing)

	return nil
}

func (program *program) versionDirectory(project repository, version *installedVersion) string {
	return filepath.Join(program.directories.projectDirectory(project), version.Directory)
}

func (program *program) unpackVersion(ctx context.Context, plan *plan) (*installedVersion, []string, error) {
	parent := program.directories.projectDirectory(plan.repository)

	err := os.MkdirAll(parent, directoryMode)
	if err != nil {
		return nil, nil, err
	}

	directory, err := os.MkdirTemp(parent, url.PathEscape(plan.release.Version)+"-*")
	if err != nil {
		return nil, nil, err
	}

	var found content

	err = unpack(ctx, plan.file, plan.asset, directory)
	if err == nil {
		found, err = program.discover(ctx, plan, directory)
	}

	if err == nil {
		err = protect(directory)
	}

	if err != nil {
		return nil, nil, errors.Join(err, removeProtected(directory))
	}

	return &installedVersion{
		Tag:       plan.release.Version,
		Published: plan.release.Published,
		Installed: time.Now().Truncate(time.Second),
		Asset:     plan.asset.Name,
		Checked:   plan.checked,
		Directory: filepath.Base(directory),
		Commands:  found.commands,
		Launchers: found.launchers,
	}, found.missing, nil
}

// use puts the new version in use, and keeps the one before it for a rollback.
func (program *program) use(ctx context.Context, opened *store, plan *plan, version *installedVersion) error {
	project := installedProject{Owner: plan.repository.owner, Name: plan.repository.name}
	if plan.installed != nil {
		project = *plan.installed
	}

	err := program.activate(ctx, &project, version)
	if err != nil {
		return err
	}

	unused := project.Previous
	replaced := project.Current

	switch replaced.Tag {
	case "":
	case version.Tag:
		unused = &replaced
	default:
		project.Previous = &replaced
	}

	project.Current = *version
	project.IsAssetChosen = plan.isAssetChosen
	project.SkipsAttestation = plan.skipsAttestation
	project.ChosenCommands = plan.commands

	err = opened.put(&project)
	if err != nil {
		return errors.Join(err, program.link(&project, &replaced))
	}

	if unused != nil {
		err = removeProtected(program.versionDirectory(plan.repository, unused))
		if err != nil {
			program.warnf("an old version stays on the disk: %v", err)
		}
	}

	return nil
}
