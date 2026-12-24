package main

import (
	"strings"
	"testing"
)

func TestTargetsThatPeoplePaste(t *testing.T) {
	for text, wanted := range map[string][2]string{
		"BurntSushi/ripgrep":                                       {"BurntSushi/ripgrep", ""},
		"BurntSushi/ripgrep@15.1.0":                                {"BurntSushi/ripgrep", "15.1.0"},
		"https://github.com/neovim/neovim":                         {"neovim/neovim", ""},
		"https://github.com/neovim/neovim/":                        {"neovim/neovim", ""},
		"github.com/neovim/neovim.git":                             {"neovim/neovim", ""},
		"https://github.com/neovim/neovim/releases":                {"neovim/neovim", ""},
		"https://github.com/neovim/neovim/releases/tag/v0.11.0":    {"neovim/neovim", "v0.11.0"},
		"https://github.com/imputnet/helium-linux@0.23.4.1":        {"imputnet/helium-linux", "0.23.4.1"},
		"biomejs/biome@@biomejs/biome@2.0.0":                       {"biomejs/biome", "@biomejs/biome@2.0.0"},
		"https://github.com/nodejs/node.js/releases/tag/v1.0-rc.1": {"nodejs/node.js", "v1.0-rc.1"},
	} {
		project, version, err := parseTarget(text)
		if err != nil || project.String() != wanted[0] || version != wanted[1] {
			t.Errorf("%s = %s, %q, %v", text, project, version, err)
		}
	}
}

func TestTargetsThatAreNotProjects(t *testing.T) {
	for _, text := range []string{
		"", "ripgrep", "a/..", "a/.", "../a", "https://gitlab.com/a/b", "a/b/c", "a/b?x=1", "a b/c",
	} {
		_, _, err := parseTarget(text)
		expectError(t, err, errBadProject)
	}
}

func FuzzTarget(f *testing.F) {
	f.Add("https://github.com/a/b.git/releases/tag/v1@v2")
	f.Fuzz(func(t *testing.T, text string) {
		project, _, err := parseTarget(text)
		if err == nil && (strings.ContainsAny(project.owner+project.name, "/?#%") || strings.Trim(project.name, ".") == "") {
			t.Errorf("%q gives the project %q", text, project)
		}
	})
}
