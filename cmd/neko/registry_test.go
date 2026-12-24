package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestStatusFindsUpdate(t *testing.T) {
	computer := newComputer(t, "")

	old := `[{"Id":"old","RepoDigests":["x@sha256:old"],"Labels":{"org.opencontainers.image.version":"3.1.0"}}]`
	computer.write(t, filepath.Join(computer.state, "image"), old)
	computer.write(t, filepath.Join(computer.state, "image-old"), old)
	computer.run(t, "up")
	expectContains(t, computer.run(t, "status"), "(3.1.0, ", "Update: available, run neko update")

	computer.run(t, "update")
	expectContains(t, computer.run(t, "status"), "(3.1.0, ", "Update: downloaded, run neko up")

	computer.run(t, "up")
	expectContains(t, computer.run(t, "status"), "(3.2.0, released 2026-10-15)", "GPU: off", "Update: none")
}

func TestStatusWorksWithoutRegistry(t *testing.T) {
	tests := map[string]http.HandlerFunc{
		"refused": func(writer http.ResponseWriter, _ *http.Request) {
			writer.WriteHeader(http.StatusForbidden)
		},
		"no digest": func(writer http.ResponseWriter, _ *http.Request) {
			_, _ = writer.Write([]byte(`{"token":"anonymous"}`))
		},
		"not a registry": func(writer http.ResponseWriter, _ *http.Request) {
			_, _ = writer.Write([]byte("<html>"))
		},
	}

	for name, handler := range tests {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(handler)
			t.Cleanup(server.Close)

			computer := newComputer(t, "")
			computer.program.registryURL = server.URL
			computer.run(t, "up")

			expectContains(t, computer.run(t, "status"), "http://localhost:"+computer.port, "Update: unknown, ")
		})
	}
}
