package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

func TestArchivesCannotLeaveTheirFolder(t *testing.T) {
	for name, headers := range map[string][]tar.Header{
		"parent path":   {{Name: "../../../../stolen", Mode: programMode, Size: 1}},
		"absolute path": {{Name: "/stolen", Mode: programMode, Size: 1}},
		"absolute link": {{Name: "out", Typeflag: tar.TypeSymlink, Linkname: "/tmp"}},
		"parent link":   {{Name: "a/out", Typeflag: tar.TypeSymlink, Linkname: "../../out"}},
		"hard link":     {{Name: "out", Typeflag: tar.TypeLink, Linkname: "../../../../installed.json"}},
	} {
		computer := newComputer(t)
		computer.publish(toolProject, "v1.0", map[string][]byte{
			toolAsset: tarballOf(t, headers, map[string]string{headers[0].Name: strings.Repeat("x", int(headers[0].Size))}),
		})

		output, err := computer.try(t, "install", "--yes", toolProject)
		expectError(t, err, errSome)
		expectText(t, output, "unpack ")

		if computer.exists("stolen") {
			t.Errorf("%s: the archive wrote outside", name)
		}
	}
}

func TestLinksInsideTheArchive(t *testing.T) {
	computer := newComputer(t)
	program := fakeELF(t)
	computer.publish(toolProject, "v1.0", map[string][]byte{toolAsset: tarballOf(t, []tar.Header{
		{Name: "tool-1.0/lib/tool", Mode: 0o4777, Size: int64(len(program))},
		{Name: "tool-1.0/bin/tool", Typeflag: tar.TypeSymlink, Linkname: "../lib/tool"},
	}, map[string]string{"tool-1.0/lib/tool": program})})
	computer.run(t, "install", "--yes", toolProject)

	if !computer.exists(".local/bin/tool") {
		t.Error("the command leads nowhere")
	}
}

func TestOtherCompressions(t *testing.T) {
	plain := tarball(t, map[string]string{"tool": fakeELF(t)})

	for extension, compressor := range map[string][]string{
		".tar.xz": {"xz"}, ".tar.zst": {"zstd"}, ".tar.bz2": {"bzip2"}, ".tar": {"cat"},
	} {
		_, err := exec.LookPath(compressor[0])
		if err != nil {
			t.Logf("without %s, %s is not tested", compressor[0], extension)

			continue
		}

		command := exec.CommandContext(t.Context(), "sh", "-c", "gzip -d | "+compressor[0])
		command.Stdin = bytes.NewReader(plain)

		content, err := command.Output()
		if err != nil {
			t.Fatal(err)
		}

		computer := newComputer(t)
		computer.publish(toolProject, "v1.0", map[string][]byte{"tool-linux-amd64" + extension: content})
		computer.run(t, "install", "--yes", toolProject)
		computer.expectVersion(t, "v1.0")
	}
}

func TestZipWithoutModes(t *testing.T) {
	var content bytes.Buffer

	writer := zip.NewWriter(&content)

	file, err := writer.Create("tool")
	if err != nil {
		t.Fatal(err)
	}

	_, err = file.Write([]byte(fakeELF(t)))
	if err != nil {
		t.Fatal(err)
	}

	err = writer.Close()
	if err != nil {
		t.Fatal(err)
	}

	computer := newComputer(t)
	computer.publish(toolProject, "v1.0", map[string][]byte{"tool-linux-amd64.zip": content.Bytes()})
	computer.run(t, "install", "--yes", toolProject)

	_, err = exec.LookPath("tool")
	if err != nil {
		t.Error(err)
	}
}

func TestDamagedArchive(t *testing.T) {
	for _, extension := range []string{".tar.gz", ".tar.xz", ".zip", ".tar"} {
		computer := newComputer(t)
		computer.publish(toolProject, "v1.0", map[string][]byte{"tool-linux-amd64" + extension: []byte("not an archive")})

		_, err := computer.try(t, "install", "--yes", toolProject)
		expectError(t, err, errSome)
	}
}

func TestLooseAndCompressedPrograms(t *testing.T) {
	program := []byte(fakeELF(t))

	compress := exec.CommandContext(t.Context(), "gzip")
	compress.Stdin = bytes.NewReader(program)

	compressed, err := compress.Output()
	if err != nil {
		t.Fatal(err)
	}

	for name, content := range map[string][]byte{"tool-linux-amd64": program, "tool-linux-amd64.gz": compressed} {
		computer := newComputer(t)
		computer.publish(toolProject, "v1.0", map[string][]byte{name: content})
		computer.run(t, "install", "--yes", toolProject)
		computer.expectVersion(t, "v1.0")
	}
}
