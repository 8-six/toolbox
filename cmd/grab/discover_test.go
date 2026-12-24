package main

import (
	"os"
	"path/filepath"
	"testing"
)

func (computer *fakeComputer) commands(t *testing.T) map[string]bool {
	t.Helper()

	entries, err := os.ReadDir(computer.path(".local/bin"))
	if err != nil {
		t.Fatal(err)
	}

	names := map[string]bool{}
	for _, entry := range entries {
		names[entry.Name()] = true
	}

	return names
}

func TestFindsTheCommands(t *testing.T) {
	program := fakeELF(t)

	for name, test := range map[string]struct {
		files  map[string]string
		wanted []string
	}{
		"several programs": {
			map[string]string{"d/uv": program, "d/uvx": program, "d/README.md": "#!"},
			[]string{"uv", "uvx"},
		},
		"bin": {
			map[string]string{"d/bin/gh": program, "d/bin/helper": "#!/bin/sh", "d/x": program},
			[]string{"gh", "helper"},
		},
		"app with a helper": {
			map[string]string{"d/tool": program, "d/crashpad": program, "d/libx.so.1": ""},
			[]string{"tool"},
		},
		"platform in the name": {
			map[string]string{"tool-linux-amd64": program},
			[]string{"tool"},
		},
		"script": {
			map[string]string{"d/tool": "#!/bin/sh", "d/install.sh": "#!/bin/sh"},
			[]string{"tool"},
		},
	} {
		computer := newComputer(t)
		computer.publish(toolProject, "v1.0", map[string][]byte{toolAsset: tarball(t, test.files)})
		computer.run(t, "install", "--yes", toolProject)

		commands := computer.commands(t)
		if len(commands) != len(test.wanted) {
			t.Errorf("%s: commands = %v, want %v", name, commands, test.wanted)
		}

		for _, wanted := range test.wanted {
			if !commands[wanted] {
				t.Errorf("%s: %s is not a command", name, wanted)
			}
		}
	}
}

func TestChosenCommandsStayAfterAnUpgrade(t *testing.T) {
	computer := newComputer(t)
	files := map[string][]byte{toolAsset: tarball(t, map[string]string{"tool": fakeELF(t), "other": fakeELF(t)})}
	computer.publish(toolProject, "v1.0", files)
	computer.publish(toolProject, "v1.1", files)
	computer.run(t, "install", "--yes", "--command", "other", toolProject+"@v1.0")
	computer.run(t, "upgrade", "--yes")

	if commands := computer.commands(t); len(commands) != 1 || !commands["other"] {
		t.Errorf("commands = %v", commands)
	}

	output, err := computer.try(t, "install", "--yes", "--command", "ghost", toolProject)
	expectError(t, err, errSome)
	expectText(t, output, "it has other, tool")
}

func TestArchiveWithoutAProgram(t *testing.T) {
	computer := newComputer(t)
	computer.publish(toolProject, "v1.0", map[string][]byte{toolAsset: tarball(t, map[string]string{"README": "text"})})

	output, err := computer.try(t, "install", "--yes", toolProject)
	expectError(t, err, errSome)
	expectText(t, output, "no program for Linux")

	left, err := filepath.Glob(computer.path(".local/share/grab/projects/someone/tool/*"))
	if err != nil || len(left) > 0 {
		t.Errorf("the failed version left %v, %v", left, err)
	}
}

const appImage = `#!/bin/sh
[ "$1" = --appimage-extract ] || exit
mkdir -p squashfs-root/usr/share/icons/256x256
printf '[Desktop Entry]\nName=Tool\nExec=AppRun --no-sandbox %%U\nIcon=tool\n' > squashfs-root/usr/share/tool.desktop
ln -s usr/share/tool.desktop squashfs-root/tool.desktop
echo large > squashfs-root/usr/share/icons/256x256/tool.png
echo small > squashfs-root/tool.png
`

func TestAppImageGetsAMenuEntry(t *testing.T) {
	computer := newComputer(t)
	computer.publish(toolProject, "v1.0", map[string][]byte{"Tool-1.0-x86_64.AppImage": []byte(appImage)})
	computer.run(t, "install", "--yes", toolProject)

	expectText(t, computer.read(t, ".local/share/applications/tool.desktop"),
		`Exec="`+computer.path(".local/bin/tool")+`" --no-sandbox %U`,
		"Icon="+computer.path(".local/share/grab/projects/someone/tool/current/.grab-menu/tool.png"))

	icon := computer.read(t, ".local/share/grab/projects/someone/tool/current/.grab-menu/tool.png")
	if icon != "large\n" {
		t.Errorf("the icon is the %s one", icon)
	}
}

func TestAppImageThatDoesNotUnpack(t *testing.T) {
	computer := newComputer(t)
	computer.publish(toolProject, "v1.0", map[string][]byte{
		"Tool-1.0-x86_64.AppImage": []byte("#!/bin/sh\necho no FUSE >&2\nexit 1\n"),
	})

	expectText(t, computer.run(t, "install", "--yes", toolProject), "gets no menu entry", "no FUSE", "commands: tool")
}

func TestMenuLinkCannotReadFilesOfTheUser(t *testing.T) {
	computer := newComputer(t)
	computer.write(t, "secret.desktop", "[Desktop Entry]\nExec=x\n")
	computer.publish(toolProject, "v1.0", map[string][]byte{"Tool.AppImage": []byte(
		"#!/bin/sh\nmkdir squashfs-root\nln -s " + computer.path("secret.desktop") + " squashfs-root/tool.desktop\n")})

	expectText(t, computer.run(t, "install", "--yes", toolProject), "gets no menu entry")
}
