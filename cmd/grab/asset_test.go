package main

import (
	"strings"
	"testing"
)

// These are the names in real releases.
func TestChoosesTheFileForThisComputer(t *testing.T) {
	for wanted, others := range map[string]string{
		"ripgrep-15.1.0-x86_64-unknown-linux-musl.tar.gz": "ripgrep-15.1.0-aarch64-apple-darwin.tar.gz " +
			"ripgrep-15.1.0-aarch64-unknown-linux-gnu.tar.gz ripgrep-15.1.0-i686-unknown-linux-gnu.tar.gz " +
			"ripgrep-15.1.0-x86_64-pc-windows-msvc.zip ripgrep-15.1.0-x86_64-unknown-linux-musl.tar.gz.sha256 " +
			"ripgrep_15.1.0-1_amd64.deb",
		"jq-linux-amd64": "jq-1.7.1.tar.gz jq-1.7.1.zip jq-linux-arm64 jq-linux-armhf jq-linux-i386 jq-linux64.sig " +
			"jq-linux-ppc64el jq-linux-riscv64 jq-macos-amd64 jq-windows-amd64.exe sha256sum.txt",
		"helium-0.23.4.1-x86_64_linux.tar.xz": "helium-0.23.4.1-arm64_linux.tar.xz helium-0.23.4.1-arm64.AppImage " +
			"helium-0.23.4.1-x86_64.AppImage helium-0.23.4.1-x86_64.AppImage.zsync " +
			"helium-0.23.4.1-x86_64_linux.tar.xz.asc helium-bin_0.23.4.1-1_amd64.deb",
		"bun-linux-x64.zip": "bun-darwin-x64.zip bun-linux-aarch64.zip bun-linux-x64-baseline.zip bun-linux-x64-musl.zip " +
			"bun-linux-x64-profile.zip bun-windows-x64.zip SHASUMS256.txt",
		"eza_x86_64-unknown-linux-gnu.tar.gz": "eza_x86_64-unknown-linux-gnu.zip eza_x86_64-unknown-linux-musl.tar.gz " +
			"eza.exe_x86_64-pc-windows-gnu.tar.gz completions-0.23.tar.gz",
		"zed-linux-x86_64.tar.gz": "zed-linux-aarch64.tar.gz Zed-x86_64.dmg zed-remote-server-linux-x86_64.gz " +
			"zed-remote-server-macos-x86_64.gz",
		"nvim-linux-x86_64.tar.gz": "nvim-linux-x86_64.appimage nvim-linux-x86_64.appimage.zsync nvim-linux-arm64.tar.gz " +
			"nvim-macos-x86_64.tar.gz nvim-win64.zip",
		"Obsidian-1.8.9.AppImage": "Obsidian-1.8.9-arm64.AppImage obsidian-1.8.9-arm64.tar.gz obsidian_1.8.9_amd64.deb " +
			"Obsidian-1.8.9.dmg Obsidian-1.8.9.exe",
		"tool-linux-x86_64.tar.gz": "tool-linux-x86_64_v3.tar.gz tool-linux-x86-64-v4.tar.gz tool-linux-x86.tar.gz " +
			"tool-linux-armv7.tar.gz tool-linuxarm64.tar.gz tool-linux-loong64.tar.gz tool-freebsd-amd64.tar.gz",
	} {
		var assets []asset
		for name := range strings.FieldsSeq(others + " " + wanted) {
			assets = append(assets, asset{Name: name})
		}

		chosen, err := chooseAsset(assets, architectureAmd64, "eza")
		if err != nil || chosen.Name != wanted {
			t.Errorf("chose %q, want %s: %v", chosen.Name, wanted, err)
		}
	}
}

func TestReleaseWithoutAFileForLinux(t *testing.T) {
	computer := newComputer(t)
	computer.publish(toolProject, "v1", map[string][]byte{"tool-darwin-arm64.tar.gz": nil, "tool_amd64.deb": nil})

	_, err := computer.try(t, "install", "--yes", toolProject)
	expectError(t, err, errNoAsset)
	expectText(t, err.Error(), "tool-darwin-arm64.tar.gz")
}

func TestUpgradeKeepsTheChosenAsset(t *testing.T) {
	computer := newComputer(t)
	files := func(version string) map[string][]byte {
		content := tarball(t, map[string]string{"tool": fakeELF(t)})

		return map[string][]byte{
			"tool-" + version + "-linux-amd64.tar.gz":      content,
			"tool-" + version + "-linux-amd64-musl.tar.gz": content,
		}
	}

	computer.publish(toolProject, "v1.0", files("1.0"))
	computer.run(t, "install", "--yes", "--asset", "*musl*", toolProject)
	computer.publish(toolProject, "v1.1", files("1.1"))
	computer.run(t, "upgrade", "--yes")
	expectText(t, computer.run(t, "info", "tool"), "tool-1.1-linux-amd64-musl.tar.gz")

	computer.publishTool(t, "1.2")

	output, err := computer.try(t, "upgrade", "--yes")
	expectError(t, err, errSome)
	expectText(t, output, "none is like tool-1.1-linux-amd64-musl.tar.gz")
	computer.expectVersion(t, "v1.1")
}

func TestAssetPatternThatNothingMatches(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")

	for _, pattern := range []string{"*musl*", "["} {
		_, err := computer.try(t, "install", "--yes", "--asset", pattern, toolProject)
		if err == nil {
			t.Errorf("--asset %s installs something", pattern)
		}
	}
}

func TestProgramNames(t *testing.T) {
	for file, wanted := range map[string]string{
		"jq-linux-amd64": "jq", "nvim-linux-x86_64.appimage": "nvim", "Obsidian-1.8.9.AppImage": "obsidian",
		"zed-remote-server-linux-x86_64.gz": "zed-remote-server", "yq_linux_amd64": "yq", "rg": "rg", "7zz": "7zz",
		"uv": "uv", "python3.13": "python3", "docker-compose-linux-x86_64": "docker-compose", "k9s": "k9s",
	} {
		if name := programName(file); name != wanted {
			t.Errorf("programName(%s) = %s, want %s", file, name, wanted)
		}
	}
}
