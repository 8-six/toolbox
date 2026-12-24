package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
)

const columnGap = 2

// projectReport is what --json prints.
type projectReport struct {
	Project   string    `json:"project"`
	Name      string    `json:"name"`
	Version   string    `json:"version"`
	Previous  string    `json:"previous,omitempty"`
	Latest    string    `json:"latest,omitempty"`
	IsPinned  bool      `json:"pinned"`
	Asset     string    `json:"asset"`
	Checked   []string  `json:"checked"`
	Commands  []string  `json:"commands"`
	Launchers []string  `json:"launchers"`
	Directory string    `json:"directory"`
	Installed time.Time `json:"installed"`
}

func (program *program) reportOf(project *installedProject) projectReport {
	report := projectReport{
		Project:   project.repository().String(),
		Name:      project.Name,
		Version:   project.Current.Tag,
		IsPinned:  project.IsPinned,
		Asset:     project.Current.Asset,
		Checked:   project.Current.Checked,
		Commands:  make([]string, 0, len(project.Current.Commands)),
		Launchers: make([]string, 0, len(project.Current.Launchers)),
		Directory: program.versionDirectory(project.repository(), &project.Current),
		Installed: project.Current.Installed,
	}

	if project.Previous != nil {
		report.Previous = project.Previous.Tag
	}

	for _, entry := range project.Current.Commands {
		report.Commands = append(report.Commands, filepath.Join(program.directories.binaries, entry.Name))
	}

	for _, entry := range project.Current.Launchers {
		report.Launchers = append(report.Launchers, program.launcherFile(entry))
	}

	return report
}

func (program *program) printJSON(value any) error {
	encoder := json.NewEncoder(program.stdout)
	encoder.SetIndent("", "  ")

	return encoder.Encode(value)
}

func (program *program) list() error {
	opened, err := openStore(program.directories.stateFile())
	if err != nil {
		return err
	}

	reports := make([]projectReport, 0, len(opened.projects))
	for index := range opened.projects {
		reports = append(reports, program.reportOf(&opened.projects[index]))
	}

	if program.isJSON {
		return program.printJSON(reports)
	}

	for _, report := range reports {
		program.printVersion(report.Name, report.Version, "", report.IsPinned)
	}

	return nil
}

func (program *program) printVersion(name, version, latest string, isPinned bool) {
	line := program.paint(bold, name) + " " + program.paint(green, version)

	if latest != "" {
		line += " -> " + program.paint(green, latest)
	}

	if isPinned {
		line += " [pinned]"
	}

	_, _ = fmt.Fprintln(program.stdout, line)
}

func (program *program) outdated(ctx context.Context) error {
	opened, err := openStore(program.directories.stateFile())
	if err != nil {
		return err
	}

	projects, err := opened.selected(nil)
	if err != nil {
		return err
	}

	plans, failure := program.updates(ctx, projects)
	reports := make([]projectReport, 0, len(plans))

	for _, planned := range plans {
		report := program.reportOf(planned.installed)
		report.Latest = planned.release.Version
		reports = append(reports, report)
	}

	if program.isJSON {
		err = program.printJSON(reports)
		if err != nil {
			return err
		}

		return failure
	}

	for _, report := range reports {
		program.printVersion(report.Name, report.Version, report.Latest, report.IsPinned)
	}

	return failure
}

func (program *program) info(names []string) error {
	opened, err := openStore(program.directories.stateFile())
	if err != nil {
		return err
	}

	projects, err := opened.selected(names)
	if err != nil {
		return err
	}

	reports := make([]projectReport, 0, len(projects))
	for _, project := range projects {
		reports = append(reports, program.reportOf(project))
	}

	if program.isJSON {
		return program.printJSON(reports)
	}

	for index, report := range reports {
		if index > 0 {
			_, _ = fmt.Fprintln(program.stdout)
		}

		program.printReport(report)
	}

	return nil
}

func (program *program) printReport(report projectReport) {
	pinned := "No"
	if report.IsPinned {
		pinned = "Yes"
	}

	for _, field := range [][2]string{
		{"Name", report.Name},
		{"Version", report.Version},
		{"Previous", report.Previous},
		{"URL", "https://github.com/" + report.Project},
		{"File", report.Asset},
		{"Verified", strings.Join(report.Checked, "  ")},
		{"Commands", strings.Join(report.Commands, "  ")},
		{"Menu Entries", strings.Join(report.Launchers, "  ")},
		{"Folder", report.Directory},
		{"Install Date", report.Installed.Format(time.DateTime)},
		{"Pinned", pinned},
	} {
		value := field[1]
		if value == "" {
			value = "None"
		}

		_, _ = fmt.Fprintf(program.stdout, "%s %s\n", program.paint(bold, fmt.Sprintf("%-15s :", field[0])), value)
	}
}

func (program *program) printPlans(plans []*plan) {
	var (
		totalBytes int64
		table      strings.Builder
	)

	writer := tabwriter.NewWriter(&table, 0, 0, columnGap, ' ', 0)

	_, _ = fmt.Fprintf(writer, "Project (%d)\tOld Version\tNew Version\tDownload Size\tFile\n", len(plans))

	for _, planned := range plans {
		old := ""
		if planned.installed != nil {
			old = planned.installed.Current.Tag
		}

		totalBytes += planned.asset.SizeBytes

		_, _ = fmt.Fprintf(writer, "%s\t%s\t%s\t%s\t%s\n",
			planned.repository, old, planned.release.Version, mebibytes(planned.asset.SizeBytes), planned.asset.Name)
	}

	_ = writer.Flush() // A strings.Builder does not fail.

	heading, rows, _ := strings.Cut(table.String(), "\n")

	_, _ = fmt.Fprintf(program.stdout, "\n%s\n\n%s\n%s  %s\n\n",
		program.paint(bold, heading), rows, program.paint(bold, "Total Download Size:"), mebibytes(totalBytes))
}

func (program *program) printRemovals(projects []*installedProject) {
	names := make([]string, 0, len(projects))
	for _, project := range projects {
		names = append(names, project.Name+"-"+project.Current.Tag)
	}

	_, _ = fmt.Fprintf(program.stdout, "\n%s %s\n\n",
		program.paint(bold, fmt.Sprintf("Projects (%d)", len(names))), strings.Join(names, "  "))
}

func (program *program) printInstalled(version *installedVersion, missing []string) {
	names := make([]string, 0, len(version.Commands))
	for _, entry := range version.Commands {
		names = append(names, entry.Name)
	}

	_, _ = fmt.Fprintf(program.stdout, "      commands: %s\n", strings.Join(names, ", "))

	if len(version.Checked) > 0 {
		_, _ = fmt.Fprintf(program.stdout, "      verified: %s\n", strings.Join(version.Checked, ", "))
	}

	if !slices.Contains(filepath.SplitList(os.Getenv("PATH")), program.directories.binaries) {
		program.warnf("%s is not in PATH, so the shell does not find these commands", program.directories.binaries)
	}

	if len(missing) > 0 {
		program.warnf("this system lacks %s; install the package that has it", strings.Join(missing, ", "))
	}
}
