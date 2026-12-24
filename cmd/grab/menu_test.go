package main

import (
	"strings"
	"testing"
)

const toolEntry = `[Desktop Entry]
Type=Application
TryExec=tool
DBusActivatable=true
Exec=env GDK_BACKEND=x11 /opt/tool/tool %F
Icon=tool
[Desktop Action new]
Exec=tool --new
`

func TestAppInAFolderGetsAMenuEntry(t *testing.T) {
	computer := newComputer(t)
	computer.publish(toolProject, "v1.0", map[string][]byte{toolAsset: tarball(t, map[string]string{
		"tool-1.0/tool":                 fakeELF(t),
		"tool-1.0/helper":               fakeELF(t),
		"tool-1.0/tool.desktop":         toolEntry,
		"tool-1.0/product_logo_48.png":  "small",
		"tool-1.0/product_logo_256.png": "large",
	})})
	computer.run(t, "install", "--yes", toolProject)

	started := `"` + computer.path(".local/bin/tool") + `"`
	text := computer.read(t, ".local/share/applications/tool.desktop")
	expectText(t, text, "Exec=env GDK_BACKEND=x11 "+started+" %F\n", "Exec="+started+" --new\n",
		"X-Grab-Project=someone/tool", "/current/tool-1.0/product_logo_256.png\n")

	if strings.Contains(text, "TryExec") || strings.Contains(text, "DBusActivatable") {
		t.Errorf("the entry still depends on the original paths:\n%s", text)
	}

	if computer.commands(t)["helper"] {
		t.Error("the helper became a command")
	}
}

func TestHiddenEntriesStayOut(t *testing.T) {
	computer := newComputer(t)
	computer.publish(toolProject, "v1.0", map[string][]byte{toolAsset: tarball(t, map[string]string{
		"tool": fakeELF(t), "handler.desktop": "[Desktop Entry]\nExec=tool\nNoDisplay=true\n",
	})})
	computer.run(t, "install", "--yes", toolProject)

	if computer.exists(".local/share/applications/handler.desktop") {
		t.Error("the menu has an entry that it does not show")
	}
}

func TestPathWithSpecialCharacters(t *testing.T) {
	text := desktopFile("[Desktop Entry]\nExec=\"/opt/My Tool/tool\" %U\n", "/home/a b/$1/tool", "")
	expectText(t, text, `Exec="/home/a b/$1/tool" %U`)
}

func FuzzDesktopFile(f *testing.F) {
	f.Add(toolEntry)
	f.Fuzz(func(t *testing.T, text string) {
		started := menuEntry{text: desktopFile(text, "/bin/tool", "/icon.png")}.program()
		if started != "" && started != "/bin/tool" {
			t.Errorf("the entry starts %q", started)
		}
	})
}
