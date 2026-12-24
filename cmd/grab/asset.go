package main

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	formArchive form = iota
	formAppImage
	formProgram
	formUnknown
)

const (
	architectureAmd64 = "amd64"
	architectureArm64 = "arm64"
)

var errNoAsset = errors.New("no file of the release fits this computer")

// form is how an asset packs the program, from the one to prefer.
type form int

// platform is what the name of an asset says about where it runs.
type platform struct {
	isLinux      bool
	isOther      bool
	architecture string
	isMusl       bool
	isDebug      bool
}

func assetForm(name string) form {
	name = strings.ToLower(name)

	for _, suffix := range []string{
		".tar.gz", ".tgz", ".tar.xz", ".txz", ".tar.zst", ".tzst", ".tar.bz2", ".tbz", ".tbz2", ".tar", ".zip",
	} {
		if strings.HasSuffix(name, suffix) {
			return formArchive
		}
	}

	if strings.HasSuffix(name, ".appimage") {
		return formAppImage
	}

	// tool-1.2-linux-amd64 has no extension, although it has a dot.
	extension := path.Ext(strings.TrimSuffix(name, path.Ext(compressedProgram(name))))
	if extension == "" || strings.ContainsAny(extension, "-_") || describePlatform(extension).architecture != "" ||
		regexp.MustCompile(`^\.(linux|\d+)$`).MatchString(extension) {
		return formProgram
	}

	return formUnknown
}

// compressedProgram returns the name if it is one compressed file, which only gzip, xz and Zstandard make.
func compressedProgram(name string) string {
	if slices.Contains([]string{".gz", ".xz", ".zst"}, path.Ext(name)) {
		return name
	}

	return ""
}

// platformWords splits a name into the words that may name a platform.
func platformWords(name string) []string {
	name = strings.NewReplacer(
		"x86_64_v", "amd64v", "x86-64-v", "amd64v", "x86_64", architectureAmd64, "x86-64", architectureAmd64,
	).Replace(strings.ToLower(name))

	return regexp.MustCompile(`[^a-z0-9]+`).Split(name, -1)
}

func architectureOf(word string) string {
	word = strings.TrimPrefix(word, "linux")

	switch word {
	case architectureAmd64, "x64", "64bit", "64":
		return architectureAmd64
	case architectureArm64, "aarch64", "armv8":
		return architectureArm64
	default:
	}

	others := regexp.MustCompile(
		`^(x86|i?[3-6]86|ia32|32(bit)?|amd64v\d|arm(32|v\d|hf|el|eabi)?\w?|(powerpc|ppc)\w*|s390x?|` +
			`mips\w*|riscv\w*|loong\w*|sparc\w*)$`)
	if others.MatchString(word) {
		return word
	}

	return ""
}

func describePlatform(name string) platform {
	others := regexp.MustCompile(
		`^(darwin|mac|macos|osx|apple|win|windows|win32|win64|(free|open|net|dragonfly)bsd|dragonfly|android|ios|solaris|` +
			`sunos|illumos|plan9|aix|wasm\w*|wasi|js|src|source|sources|macos\w+|darwin\w+|windows\w+)$`)

	var described platform

	for _, word := range platformWords(name) {
		described.isLinux = described.isLinux || strings.HasPrefix(word, "linux")
		described.isOther = described.isOther || others.MatchString(word)
		described.isMusl = described.isMusl || strings.HasPrefix(word, "musl")
		described.isDebug = described.isDebug || slices.Contains([]string{"debug", "dbg", "debuginfo", "symbols"}, word)

		if architecture := architectureOf(word); architecture != "" {
			described.architecture = architecture
		}
	}

	return described
}

// chooseAsset returns the best file for a computer that runs Linux. A name without a platform is the last resort.
func chooseAsset(assets []asset, architecture, projectName string) (asset, error) {
	fitting := slices.DeleteFunc(slices.Clone(assets), func(candidate asset) bool {
		described := describePlatform(candidate.Name)

		return assetForm(candidate.Name) == formUnknown || described.isOther && !described.isLinux ||
			described.architecture != "" && described.architecture != architecture ||
			assetForm(candidate.Name) == formProgram && !described.isLinux && described.architecture == ""
	})

	if len(fitting) == 0 {
		return asset{}, fmt.Errorf("%w; it has %s", errNoAsset, assetNames(assets))
	}

	return slices.MinFunc(fitting, func(first, second asset) int {
		return cmp.Or(
			slices.Compare(assetRank(first, projectName), assetRank(second, projectName)),
			cmp.Compare(len(first.Name), len(second.Name)),
			strings.Compare(first.Name, second.Name),
		)
	}), nil
}

// assetRank compares one preference after the other. Lower is better.
func assetRank(candidate asset, projectName string) []int {
	described := describePlatform(candidate.Name)
	packed := assetForm(candidate.Name)

	return []int{
		penalty(described.isDebug),
		// An AppImage runs only on Linux, whatever its name says.
		penalty(!described.isLinux && packed != formAppImage),
		penalty(described.architecture == "" && packed != formAppImage),
		int(packed),
		penalty(described.isMusl),
		penalty(!strings.HasPrefix(strings.ToLower(candidate.Name), strings.ToLower(projectName))),
		// A zip often loses which files are programs.
		penalty(strings.HasSuffix(candidate.Name, ".zip")),
	}
}

func penalty(isWorse bool) int {
	if isWorse {
		return 1
	}

	return 0
}

// findAsset returns the asset that a pattern such as *musl* names.
func findAsset(assets []asset, pattern string) (asset, error) {
	for _, candidate := range assets {
		isMatch, err := filepath.Match(pattern, candidate.Name)
		if err != nil {
			return asset{}, fmt.Errorf("--asset %q: %w", pattern, err)
		}

		if !isMatch {
			continue
		}

		if assetForm(candidate.Name) == formUnknown {
			return asset{}, fmt.Errorf("%w: grab does not install files like %s", errNoAsset, candidate.Name)
		}

		return candidate, nil
	}

	return asset{}, fmt.Errorf("%w: none matches %q; it has %s", errNoAsset, pattern, assetNames(assets))
}

func assetNames(assets []asset) string {
	if len(assets) == 0 {
		return "no files"
	}

	names := make([]string, 0, len(assets))
	for _, candidate := range assets {
		names = append(names, candidate.Name)
	}

	return strings.Join(names, ", ")
}

// sameAsset returns the asset that has the name of an earlier one, apart from the version.
func sameAsset(assets []asset, version, earlierName, earlierVersion string) (asset, bool) {
	kind := assetKind(earlierName, earlierVersion)

	for _, candidate := range assets {
		if assetKind(candidate.Name, version) == kind {
			return candidate, true
		}
	}

	return asset{}, false
}

func assetKind(name, version string) string {
	const shortestVersion = 4

	// A version such as v6 would also match the 6 of x86_64.
	if number := strings.TrimLeft(version, "vV"); len(number) >= shortestVersion {
		name = strings.ReplaceAll(name, number, "*")
	}

	return regexp.MustCompile(`\d+(\.\d+)+`).ReplaceAllString(name, "*")
}

// programName turns the name of a file such as Tool-1.2-linux-x86_64.AppImage into the command to type.
func programName(name string) string {
	name = strings.TrimSuffix(name, path.Ext(compressedProgram(name)))
	if strings.EqualFold(path.Ext(name), ".appimage") {
		name = strings.TrimSuffix(name, path.Ext(name))
	}

	end := regexp.MustCompile(
		`(?i)[-_.](v?\d+(\.\d+)+|\d+|latest|nightly|stable|linux|unknown|musl|gnu|static|x86|x64|amd64|arm64|aarch64).*$`)

	return strings.ToLower(strings.ReplaceAll(end.ReplaceAllString(name, ""), " ", "-"))
}
