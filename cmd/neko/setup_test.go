package main

import (
	"os"
	"testing"
)

func TestUpCreatesPrivateConfigWithNewPasswords(t *testing.T) {
	computer := newComputer(t, "")
	path := computer.program.directories.configFile()

	err := os.Remove(path)
	if err != nil {
		t.Fatal(err)
	}

	_, err = computer.program.prepareConfig()
	if err != nil {
		t.Fatal(err)
	}

	config, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	if len(config.adminPassword) != 19 || len(config.userPassword) != 19 || config.adminPassword == config.userPassword {
		t.Errorf("got passwords %q and %q", config.adminPassword, config.userPassword)
	}

	if config.persist || config.guestControl {
		t.Error("a new configuration keeps the profile or lets guests take control")
	}

	details, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if details.Mode().Perm() != 0o600 {
		t.Errorf("got mode %v, want 0600", details.Mode().Perm())
	}
}

func TestUpAddsOnlyTheMissingPassword(t *testing.T) {
	computer := newComputer(t, "")
	path := computer.program.directories.configFile()
	original := "# mine\nadmin_password chosen\nhttp_port " + computer.port
	computer.write(t, path, original)

	err := os.Chmod(path, 0o644)
	if err != nil {
		t.Fatal(err)
	}

	computer.run(t, "up")
	expectMode(t, path, 0o600)

	expectContains(t, computer.read(t, path), original+"\nuser_password ")
	expectContains(t, computer.read(t, computer.program.directories.settings()), `"admin_password":"chosen"`)
}

func TestNewPasswordsDiffer(t *testing.T) {
	seen := map[string]bool{}

	for range 1000 {
		password := newPassword()
		if seen[password] {
			t.Fatalf("got %q twice", password)
		}

		seen[password] = true
	}
}
