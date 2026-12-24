package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	attestationTimeout = time.Minute

	checkedDigest      = "digest"
	checkedChecksums   = "checksums"
	checkedAttestation = "attestation"
)

var (
	errMismatch    = errors.New("the downloaded file is not the one of the release")
	errAttestation = errors.New("GitHub CLI could not confirm who built the file")
)

type fileHashes struct {
	sha256 string
	sha512 string
}

func hashFile(name string) (fileHashes, error) {
	file, err := os.Open(name)
	if err != nil {
		return fileHashes{}, err
	}
	defer file.Close()

	short, long := sha256.New(), sha512.New()

	_, err = io.Copy(io.MultiWriter(short, long), file)
	if err != nil {
		return fileHashes{}, fmt.Errorf("read %s: %w", name, err)
	}

	return fileHashes{sha256: hex.EncodeToString(short.Sum(nil)), sha512: hex.EncodeToString(long.Sum(nil))}, nil
}

func (hashes fileHashes) contains(checksum string) bool {
	return strings.EqualFold(checksum, hashes.sha256) || strings.EqualFold(checksum, hashes.sha512)
}

// verify checks a downloaded file against everything the release has for it, and returns what that was.
func (program *program) verify(ctx context.Context, plan *plan, name string) ([]string, error) {
	hashes, err := hashFile(name)
	if err != nil {
		return nil, err
	}

	checked := []string{}

	if digest, isKnown := strings.CutPrefix(plan.asset.Digest, "sha256:"); isKnown {
		if !hashes.contains(digest) {
			return nil, fmt.Errorf("%w: GitHub has another digest for %s", errMismatch, plan.asset.Name)
		}

		checked = append(checked, checkedDigest)
	}

	checksum, err := program.publishedChecksum(ctx, plan)
	if err != nil {
		return nil, err
	}

	if checksum != "" {
		if !hashes.contains(checksum) {
			return nil, fmt.Errorf("%w: the project publishes another checksum for %s", errMismatch, plan.asset.Name)
		}

		checked = append(checked, checkedChecksums)
	}

	isAttested, err := program.checkAttestation(ctx, plan, name, hashes)
	if err != nil {
		return nil, err
	}

	if isAttested {
		checked = append(checked, checkedAttestation)
	}

	return checked, nil
}

// publishedChecksum returns the checksum that the project itself wrote for the asset, or nothing.
func (program *program) publishedChecksum(ctx context.Context, plan *plan) (string, error) {
	for _, candidate := range checksumFiles(plan.release.Assets, plan.asset.Name) {
		content, err := program.readAsset(ctx, candidate)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", candidate.Name, err)
		}

		isOwn := strings.HasPrefix(candidate.Name, plan.asset.Name+".")

		if checksum := findChecksum(content, plan.asset.Name, isOwn); checksum != "" {
			return checksum, nil
		}
	}

	return "", nil
}

// checksumFiles returns the assets that may have the checksum of another one, its own first.
func checksumFiles(assets []asset, name string) []asset {
	shared := regexp.MustCompile(`(?i)(sha-?(256|512)|check_?sums?|shasums?)`)
	other := regexp.MustCompile(`(?i)\.(sig|asc|pem|minisig|cert|crt|bundle|sigstore|json)$`)

	var own, common []asset

	for _, candidate := range assets {
		switch extension := strings.TrimPrefix(candidate.Name, name); {
		case other.MatchString(candidate.Name) || candidate.SizeBytes > largestTextFileSize:
		case extension != candidate.Name && shared.MatchString(extension):
			own = append(own, candidate)
		case shared.MatchString(candidate.Name) && !isChecksumOfOther(assets, candidate.Name):
			common = append(common, candidate)
		default:
		}
	}

	return slices.Concat(own, common)
}

func isChecksumOfOther(assets []asset, name string) bool {
	return slices.ContainsFunc(assets, func(other asset) bool {
		return other.Name != name && other.Name == strings.TrimSuffix(name, path.Ext(name))
	})
}

// findChecksum reads the formats of sha256sum and of its --tag option. A file about a single asset may have only the
// checksum.
func findChecksum(content []byte, name string, isOwn bool) string {
	tagged := regexp.MustCompile(`^SHA(?:256|512) \((.+)\) = ([0-9a-fA-F]+)$`)
	scanner := bufio.NewScanner(bytes.NewReader(content))

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		checksum, file, _ := strings.Cut(line, " ")

		if parts := tagged.FindStringSubmatch(line); parts != nil {
			file, checksum = parts[1], parts[2]
		}

		file = path.Base(strings.TrimLeft(file, " *"))

		if isChecksum(checksum) && (file == name || isOwn && file == ".") {
			return checksum
		}
	}

	return ""
}

func isChecksum(text string) bool {
	content, err := hex.DecodeString(text)

	return err == nil && (len(content) == sha256.Size || len(content) == sha512.Size)
}

// checkAttestation asks GitHub CLI to prove that a workflow of the project built the file.
func (program *program) checkAttestation(
	ctx context.Context, plan *plan, name string, hashes fileHashes,
) (bool, error) {
	if plan.skipsAttestation || !program.hasAttestation(ctx, plan.repository, hashes) {
		return false, nil
	}

	_, err := exec.LookPath("gh")
	if err != nil || program.token == "" {
		program.warnf("%s has an attestation; to check it, install GitHub CLI and run gh auth login", plan.repository)

		return false, nil
	}

	ctx, cancel := context.WithTimeout(ctx, attestationTimeout)
	defer cancel()

	output, err := exec.CommandContext(
		ctx, "gh", "attestation", "verify", name, "--repo", plan.repository.String(),
	).CombinedOutput()
	if err != nil {
		return false, fmt.Errorf(
			"%w: %s\nIf the project builds it in another repository, install it with --skip-attestation",
			errAttestation, strings.TrimSpace(string(output)))
	}

	return true, nil
}
