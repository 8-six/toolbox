package main

import (
	"cmp"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// launcher is a .desktop file of a project, with the paths inside the folder of the version.
type launcher struct {
	Path    string `json:"path"`
	Icon    string `json:"icon"`
	Command string `json:"command"`
}

type menuEntry struct {
	path string
	text string
}

func execPattern() *regexp.Regexp {
	return regexp.MustCompile(`(?m)^(Exec=(?:env\s+)?(?:[A-Za-z_]\w*=\S*\s+)*)("[^"]+"|\S+)`)
}

// program returns the command that the entry starts.
func (entry menuEntry) program() string {
	parts := execPattern().FindStringSubmatch(entry.text)
	if parts == nil {
		return ""
	}

	return strings.Trim(parts[2], `"`)
}

func (entry menuEntry) icon() string {
	parts := regexp.MustCompile(`(?m)^Icon=(.+)$`).FindStringSubmatch(entry.text)
	if parts == nil {
		return ""
	}

	return strings.TrimSpace(parts[1])
}

// menuEntries leaves out the entries that the menu would not show.
func (files *tree) menuEntries() []menuEntry {
	var entries []menuEntry

	for _, name := range files.files {
		if path.Ext(name) != ".desktop" {
			continue
		}

		text, err := files.root.ReadFile(name)
		entry := menuEntry{path: name, text: string(text)}

		if err != nil || entry.program() == "" ||
			regexp.MustCompile(`(?mi)^(NoDisplay|Hidden)=true`).MatchString(entry.text) {
			continue
		}

		isKnown := slices.ContainsFunc(entries, func(other menuEntry) bool {
			return path.Base(other.path) == path.Base(name)
		})
		if !isKnown {
			entries = append(entries, entry)
		}
	}

	return entries
}

func (files *tree) launcherOf(entry menuEntry, commands []command) launcher {
	started := commands[0].Name

	for _, candidate := range commands {
		if path.Base(candidate.Path) == path.Base(entry.program()) {
			started = candidate.Name
		}
	}

	return launcher{Path: entry.path, Icon: files.icon(entry.icon()), Command: started}
}

// icon returns the best file for the name in a .desktop file, which seldom says where the file is.
func (files *tree) icon(name string) string {
	var named, similar []string

	base := strings.TrimSuffix(strings.TrimSuffix(path.Base(name), ".png"), ".svg")

	for _, file := range files.files {
		extension := path.Ext(file)
		if extension != ".png" && extension != ".svg" {
			continue
		}

		if stem := strings.TrimSuffix(path.Base(file), extension); stem == base {
			named = append(named, file)
		} else if regexp.MustCompile(`(?i)^(product_)?(logo|icon)([-_]?\d+)?$`).MatchString(stem) {
			similar = append(similar, file)
		}
	}

	for _, icons := range [][]string{named, similar} {
		if len(icons) > 0 {
			return slices.MaxFunc(icons, func(first, second string) int {
				return cmp.Or(cmp.Compare(iconSize(first), iconSize(second)), strings.Compare(first, second))
			})
		}
	}

	return ""
}

// iconSize reads the size from a path such as icons/256x256/tool.png. An SVG fits every size.
func iconSize(name string) int {
	const largestIcon = 1024

	if path.Ext(name) == ".svg" {
		return largestIcon + 1
	}

	largest := 0

	for _, digits := range regexp.MustCompile(`\d+`).FindAllString(name, -1) {
		number, err := strconv.Atoi(digits)
		if err == nil && number <= largestIcon {
			largest = max(largest, number)
		}
	}

	return largest
}

// desktopFile points an entry to the installed command and icon.
func desktopFile(text, program, icon string) string {
	// Only a quoted path may have spaces, and a dollar would start a variable of the replacement.
	quoted := strings.ReplaceAll(strconv.Quote(program), "$", "$$")
	text = execPattern().ReplaceAllString(text, "${1}"+quoted)
	text = regexp.MustCompile(`(?m)^(TryExec|DBusActivatable|Path)=.*\n?`).ReplaceAllString(text, "")

	if icon != "" {
		text = regexp.MustCompile(`(?m)^Icon=.*$`).ReplaceAllLiteralString(text, "Icon="+icon)
	}

	return text
}

func (program *program) launcherFile(entry launcher) string {
	return filepath.Join(program.directories.applications, path.Base(entry.Path))
}
