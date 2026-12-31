package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"husky/internal/server"
)

func TestBundledWebTransferHeaders(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"index.html": "<!doctype html>", "theme.js": strings.Repeat("let t;", 500), "assets/app-1a2b.js": strings.Repeat("let a;", 500)} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv, err := server.New(nil, server.Options{})
	if err != nil {
		t.Fatal(err)
	}
	web, err := bundledWeb(srv, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		path, cache, encoding string
		status                int
	}{
		{"/assets/app-1a2b.js", "public, max-age=31536000, immutable", "gzip", http.StatusOK},
		{"/assets/app-gone.js", "", "", http.StatusNotFound},
		{"/assets/", "", "", http.StatusNotFound},
		{"/theme.js", "no-cache", "gzip", http.StatusOK},
		{"/workspaces/demo", "no-store", "", http.StatusOK},
	} {
		request := httptest.NewRequest(http.MethodGet, test.path, nil)
		request.Header.Set("Accept-Encoding", "gzip")
		response := httptest.NewRecorder()
		web.ServeHTTP(response, request)
		header := response.Header()
		if response.Code != test.status || header.Get("Cache-Control") != test.cache || header.Get("Content-Encoding") != test.encoding ||
			header.Get("Content-Security-Policy") == "" {
			t.Errorf("%s: status=%d headers=%v", test.path, response.Code, header)
		}
	}
}
