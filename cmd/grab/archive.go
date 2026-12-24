package main

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

const (
	// The largest amount that one release may unpack, so that a broken archive does not fill the disk.
	largestContentSize = 16 << 30

	directoryMode = 0o755
	programMode   = 0o755
	permissions   = 0o777
	ownerWrite    = 0o600
)

var (
	errOutside     = errors.New("the archive points outside its own folder")
	errMissingTool = errors.New("install the program that opens this file")
)

// unpacker writes the content of an archive inside one folder. os.Root refuses every path that leaves it.
type unpacker struct {
	root      *os.Root
	leftBytes int64
}

// unpack puts the content of a downloaded asset in an empty folder.
func unpack(ctx context.Context, name string, file asset, directory string) error {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }() // Each written file reports its own errors.

	target := &unpacker{root: root, leftBytes: largestContentSize}

	if strings.HasSuffix(strings.ToLower(file.Name), ".zip") {
		return target.unzip(name)
	}

	content, err := openCompressed(ctx, name, file.Name)
	if err != nil {
		return err
	}

	if assetForm(file.Name) == formArchive {
		err = target.untar(content)
	} else {
		err = target.write(programName(file.Name), content, programMode)
	}

	return errors.Join(err, content.Close())
}

// openCompressed reads a file through what its name says it was compressed with.
func openCompressed(ctx context.Context, name, assetName string) (io.ReadCloser, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}

	switch extension := path.Ext(strings.ToLower(assetName)); extension {
	case ".gz", ".tgz":
		reader, err := gzip.NewReader(file)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("open %s: %w", assetName, err), file.Close())
		}

		return withClose(reader, file.Close), nil
	case ".bz2", ".tbz", ".tbz2":
		return withClose(bzip2.NewReader(file), file.Close), nil
	case ".xz", ".txz":
		return openWith(ctx, file, "xz")
	case ".zst", ".tzst":
		return openWith(ctx, file, "zstd")
	default:
		return file, nil
	}
}

type closingReader struct {
	io.Reader

	close func() error
}

func withClose(reader io.Reader, closeFile func() error) *closingReader {
	return &closingReader{Reader: reader, close: closeFile}
}

func (reader *closingReader) Close() error {
	return reader.close()
}

func openWith(ctx context.Context, file *os.File, tool string) (io.ReadCloser, error) {
	command := exec.CommandContext(ctx, tool, "--decompress", "--stdout")
	command.Stdin = file

	output, err := command.StdoutPipe()
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}

	err = command.Start()
	if errors.Is(err, exec.ErrNotFound) {
		err = fmt.Errorf("%w: %s", errMissingTool, tool)
	}

	if err != nil {
		return nil, errors.Join(err, file.Close())
	}

	return withClose(output, func() error {
		// A tar may end before its padding, which the tool still has to write.
		_, copyErr := io.Copy(io.Discard, output)

		return errors.Join(copyErr, command.Wait(), file.Close())
	}), nil
}

func (target *unpacker) untar(content io.Reader) error {
	reader := tar.NewReader(content)

	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return fmt.Errorf("open the archive: %w", err)
		}

		err = target.add(reader, header)
		if err != nil {
			return fmt.Errorf("unpack %s: %w", header.Name, err)
		}
	}
}

func (target *unpacker) add(content io.Reader, header *tar.Header) error {
	switch header.Typeflag {
	case tar.TypeDir:
		return target.root.MkdirAll(path.Clean(header.Name), directoryMode)
	case tar.TypeReg:
		return target.write(header.Name, content, header.FileInfo().Mode())
	case tar.TypeSymlink:
		return target.link(header.Name, header.Linkname)
	case tar.TypeLink:
		err := target.makeParent(header.Name)
		if err != nil {
			return err
		}

		return target.root.Link(path.Clean(header.Linkname), path.Clean(header.Name))
	default:
		return nil
	}
}

func (target *unpacker) unzip(name string) error {
	archive, err := zip.OpenReader(name)
	if err != nil {
		return fmt.Errorf("open the archive: %w", err)
	}
	defer func() { _ = archive.Close() }() // It was only read.

	for _, entry := range archive.File {
		err = target.addZipped(entry)
		if err != nil {
			return fmt.Errorf("unpack %s: %w", entry.Name, err)
		}
	}

	return nil
}

func (target *unpacker) addZipped(entry *zip.File) error {
	if entry.Mode().IsDir() {
		return target.root.MkdirAll(path.Clean(entry.Name), directoryMode)
	}

	content, err := entry.Open()
	if err != nil {
		return err
	}
	defer content.Close()

	if entry.Mode()&fs.ModeSymlink == 0 {
		return target.write(entry.Name, content, entry.Mode())
	}

	destination, err := io.ReadAll(io.LimitReader(content, largestTextFileSize))
	if err != nil {
		return err
	}

	return target.link(entry.Name, string(destination))
}

func (target *unpacker) write(name string, content io.Reader, mode fs.FileMode) error {
	err := target.makeParent(name)
	if err != nil {
		return err
	}

	// The mode leaves out setuid, and the write bits of the group and of others.
	mode = mode&permissions&programMode | ownerWrite

	file, err := target.root.OpenFile(path.Clean(name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}

	size, err := io.Copy(file, io.LimitReader(content, target.leftBytes+1))
	target.leftBytes -= size

	if target.leftBytes < 0 {
		err = errTooLarge
	}

	return errors.Join(err, file.Close())
}

func (target *unpacker) link(name, destination string) error {
	if path.IsAbs(destination) || !filepath.IsLocal(path.Join(path.Dir(path.Clean(name)), destination)) {
		return fmt.Errorf("%w: %s", errOutside, destination)
	}

	err := target.makeParent(name)
	if err != nil {
		return err
	}

	return target.root.Symlink(destination, path.Clean(name))
}

func (target *unpacker) makeParent(name string) error {
	return target.root.MkdirAll(path.Dir(path.Clean(name)), directoryMode)
}
