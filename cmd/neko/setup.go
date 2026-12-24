package main

import (
	"crypto/rand"
	_ "embed" // Embeds the first neko.conf.
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	passwordAlphabet = "abcdefghijkmnpqrstuvwxyz23456789"
	passwordGroups   = 4
	passwordGroup    = 4

	privateDirectory = 0o700
	privateFile      = 0o600
)

//go:embed neko.conf
var initialConfig string

func createConfig(path string) (isCreated bool, err error) {
	_, err = os.Stat(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}

	err = os.MkdirAll(filepath.Dir(path), privateDirectory)
	if err != nil {
		return false, err
	}

	content := strings.NewReplacer(
		"{{admin_password}}", newPassword(),
		"{{user_password}}", newPassword(),
	).Replace(initialConfig)

	err = os.WriteFile(path, []byte(content), privateFile)
	if err != nil {
		return false, err
	}

	return true, nil
}

// addMissingPasswords appends to the file instead of rewriting it, so that the user's own layout stays.
func (config *roomConfig) addMissingPasswords(path string) error {
	var lines strings.Builder

	if config.adminPassword == "" {
		config.adminPassword = newPassword()
		_, _ = fmt.Fprintf(&lines, "admin_password %s\n", config.adminPassword)
	}

	if config.userPassword == "" {
		config.userPassword = newPassword()
		_, _ = fmt.Fprintf(&lines, "user_password %s\n", config.userPassword)
	}

	if lines.Len() == 0 {
		return nil
	}

	err := os.Chmod(path, privateFile)
	if err != nil {
		return err
	}

	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, privateFile)
	if err != nil {
		return err
	}

	_, err = file.WriteString("\n" + lines.String())

	return errors.Join(err, file.Close())
}

// The alphabet has 32 characters, so taking each random byte modulo its length is not biased.
func newPassword() string {
	random := make([]byte, passwordGroups*passwordGroup)
	_, _ = rand.Read(random) // It never fails since Go 1.24.

	var password strings.Builder

	for index, value := range random {
		if index > 0 && index%passwordGroup == 0 {
			password.WriteByte('-')
		}

		password.WriteByte(passwordAlphabet[int(value)%len(passwordAlphabet)])
	}

	return password.String()
}
