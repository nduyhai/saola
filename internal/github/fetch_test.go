package github

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPFetcherFetchSuccess(t *testing.T) {
	const body = "fake tarball bytes"
	var gotPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	f := &HTTPFetcher{BaseURL: srv.URL}
	rc, err := f.Fetch(context.Background(), "saola-ai", "skill-go", "v2.1.0")
	if err != nil {
		t.Fatalf("Fetch() error = %v, want nil", err)
	}
	defer rc.Close()

	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	if string(got) != body {
		t.Errorf("body = %q, want %q", got, body)
	}

	wantPath := "/saola-ai/skill-go/tar.gz/refs/tags/v2.1.0"
	if gotPath != wantPath {
		t.Errorf("request path = %q, want %q", gotPath, wantPath)
	}
}

func TestHTTPFetcherFetchNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	f := &HTTPFetcher{BaseURL: srv.URL}
	_, err := f.Fetch(context.Background(), "saola-ai", "does-not-exist", "v0.0.0")
	if err == nil {
		t.Fatal("Fetch() error = nil, want error for 404 response")
	}

	msg := err.Error()
	for _, want := range []string{"saola-ai", "does-not-exist", "v0.0.0"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error = %q, want it to mention %q", msg, want)
		}
	}
}

func TestHTTPFetcherFetchNetworkError(t *testing.T) {
	f := &HTTPFetcher{BaseURL: "http://127.0.0.1:0"}
	_, err := f.Fetch(context.Background(), "saola-ai", "skill-go", "v2.1.0")
	if err == nil {
		t.Fatal("Fetch() error = nil, want error for unreachable server")
	}
}
