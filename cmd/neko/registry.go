package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	registryTimeout = 5 * time.Second

	manifestTypes = "application/vnd.oci.image.index.v1+json, " +
		"application/vnd.docker.distribution.manifest.list.v2+json"
)

var errRegistry = errors.New("unexpected registry answer")

// hasUpdate compares digests, because the tag 3 moves with each Neko release.
func (program *program) hasUpdate(ctx context.Context, repository string, image *localImage) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, registryTimeout)
	defer cancel()

	token, err := program.registryToken(ctx, repository)
	if err != nil {
		return false, err
	}

	address := program.registryURL + "/v2/" + repository + "/manifests/" + imageTag

	response, err := send(ctx, http.MethodHead, address, http.Header{
		"Accept":        {manifestTypes},
		"Authorization": {"Bearer " + token},
	})
	if err != nil {
		return false, err
	}
	defer response.Body.Close()

	latest := response.Header.Get("Docker-Content-Digest")
	if latest == "" {
		return false, fmt.Errorf("%w: no digest", errRegistry)
	}

	for _, digest := range image.RepoDigests {
		if strings.HasSuffix(digest, "@"+latest) {
			return false, nil
		}
	}

	return true, nil
}

func (program *program) registryToken(ctx context.Context, repository string) (string, error) {
	query := url.Values{"scope": {"repository:" + repository + ":pull"}}

	response, err := send(ctx, http.MethodGet, program.registryURL+"/token?"+query.Encode(), nil)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()

	var answer struct{ Token string }

	err = json.NewDecoder(response.Body).Decode(&answer)
	if err != nil {
		return "", fmt.Errorf("parse the registry token: %w", err)
	}

	return answer.Token, nil
}

// The caller must close the body of the response.
func send(ctx context.Context, method, address string, header http.Header) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, address, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("ask the registry: %w", err)
	}

	if header != nil {
		request.Header = header
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("ask the registry: %w", err)
	}

	if response.StatusCode != http.StatusOK {
		_ = response.Body.Close() // The status already explains the failure.

		return nil, fmt.Errorf("%w: %s", errRegistry, response.Status)
	}

	return response, nil
}
