package main

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var errBadProject = errors.New("not a GitHub project")

type repository struct {
	owner string
	name  string
}

func (repository repository) String() string {
	return repository.owner + "/" + repository.name
}

func (repository repository) matches(query string) bool {
	return strings.EqualFold(query, repository.name) || strings.EqualFold(query, repository.String())
}

// parseTarget reads owner/name or the address of a project, with an optional version after an @.
func parseTarget(text string) (repository, string, error) {
	pattern := regexp.MustCompile(
		`^(?:(?:https?://)?github\.com/)?([\w-]+)/([\w.-]+?)(?:\.git|/releases/?|/releases/tag/([^@]+?))?/?(?:@(.+))?$`)

	parts := pattern.FindStringSubmatch(text)
	if parts == nil || strings.Trim(parts[2], ".") == "" {
		return repository{}, "", fmt.Errorf("%w: %q, expected owner/name or its address", errBadProject, text)
	}

	version := parts[4]
	if version == "" {
		version = parts[3]
	}

	return repository{owner: parts[1], name: parts[2]}, version, nil
}
