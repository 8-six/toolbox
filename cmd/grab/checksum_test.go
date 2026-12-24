package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

const otherChecksum = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func publishWithChecksum(t *testing.T, computer *fakeComputer, name, format string) {
	t.Helper()

	content := tarball(t, map[string]string{"tool": fakeELF(t)})
	digest := sha256.Sum256(content)
	text := strings.ReplaceAll(format, "SUM", hex.EncodeToString(digest[:]))
	computer.publish(toolProject, "v1.0", map[string][]byte{toolAsset: content, name: []byte(text)})
}

func TestVerifiesEveryFormatOfChecksums(t *testing.T) {
	for _, file := range [][2]string{
		{"checksums.txt", otherChecksum + "  other.tar.gz\nSUM  " + toolAsset + "\n"},
		{"SHA256SUMS", "SUM *" + toolAsset + "\n"},
		{"SHA256SUMS", "SUM  ./dist/" + toolAsset + "\n"},
		{toolAsset + ".sha256", "SUM\n"},
		{toolAsset + ".sha256", "SUM  " + toolAsset},
		{"sha256.txt", "SHA256 (" + toolAsset + ") = SUM\n"},
	} {
		computer := newComputer(t)
		publishWithChecksum(t, computer, file[0], file[1])
		expectText(t, computer.run(t, "install", "--yes", toolProject), "verified: digest, checksums")
	}
}

func TestWrongChecksumStops(t *testing.T) {
	computer := newComputer(t)
	publishWithChecksum(t, computer, "checksums.txt", otherChecksum+"  "+toolAsset+"\n")

	output, err := computer.try(t, "install", "--yes", toolProject)
	expectError(t, err, errSome)
	expectText(t, output, "the project publishes another checksum")

	if computer.exists(".local/bin/tool") {
		t.Error("the command exists")
	}
}

func TestWrongDigestStops(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	computer.releases[toolProject][0].Assets[0].Digest = "sha256:" + otherChecksum

	output, err := computer.try(t, "install", "--yes", toolProject)
	expectError(t, err, errSome)
	expectText(t, output, "GitHub has another digest")
}

func TestWarnsWhenNothingCanBeVerified(t *testing.T) {
	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	computer.releases[toolProject][0].Assets[0].Digest = ""

	expectText(t, computer.run(t, "install", "--yes", toolProject), "publishes nothing to verify")
	expectText(t, computer.run(t, "info", "tool"), "Verified        : None")
}

func TestAttestation(t *testing.T) {
	const signedIn = "#!/bin/sh\n[ \"$1 $2\" = 'auth token' ] && echo secret && exit\n"

	computer := newComputer(t)
	computer.publishTool(t, "1.0")
	computer.attested[toolProject] = true

	expectText(t, computer.run(t, "install", "--yes", toolProject), "has an attestation; to check it")

	computer.write(t, "tools/gh", signedIn+"echo 'wrong builder'; exit 1\n")

	output, err := computer.try(t, "install", "--yes", toolProject)
	expectError(t, err, errSome)
	expectText(t, output, "wrong builder", "--skip-attestation")

	computer.write(t, "tools/gh", signedIn+"[ \"$2 $4 $5\" = 'verify --repo someone/tool' ]\n")
	expectText(t, computer.run(t, "install", "--yes", toolProject), "verified: digest, attestation")

	computer.write(t, "tools/gh", signedIn+"exit 1\n")
	computer.run(t, "install", "--yes", "--skip-attestation", toolProject)
	computer.publishTool(t, "1.1")
	computer.run(t, "upgrade", "--yes")
	computer.expectVersion(t, "v1.1")
}

func FuzzChecksum(f *testing.F) {
	f.Add([]byte(otherChecksum+"  tool"), true)
	f.Add([]byte("SHA256 (tool) = "+otherChecksum), false)
	f.Fuzz(func(t *testing.T, content []byte, isOwn bool) {
		checksum := findChecksum(content, "tool", isOwn)
		if checksum != "" && !isChecksum(checksum) {
			t.Errorf("%q gives %q", content, checksum)
		}
	})
}
