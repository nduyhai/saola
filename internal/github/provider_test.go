package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nduyhai/saola/internal/provider"
)

func TestProviderImplementsArtifactProvider(t *testing.T) {
	var _ provider.ArtifactProvider = (*Provider)(nil)
}

func TestProviderResolveVersionSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/saola-ai/skill-go/commits/v2.1.0" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(commitResponse{SHA: "abc123commitsha"})
	}))
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL}
	resolved, err := p.ResolveVersion(context.Background(), provider.Coordinates{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"})
	if err != nil {
		t.Fatalf("ResolveVersion() error = %v, want nil", err)
	}
	if resolved.Digest != "abc123commitsha" {
		t.Errorf("Digest = %q, want %q", resolved.Digest, "abc123commitsha")
	}
	if resolved.Package != "github.com/saola-ai/skill-go" || resolved.Version != "v2.1.0" {
		t.Errorf("resolved = %+v, unexpected Package/Version", resolved)
	}
}

func TestProviderResolveVersionNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL}
	_, err := p.ResolveVersion(context.Background(), provider.Coordinates{Package: "github.com/saola-ai/skill-go", Version: "v9.9.9"})
	if err == nil {
		t.Fatal("ResolveVersion() error = nil, want error for 404")
	}
	var rateLimitErr *RateLimitError
	if errors.As(err, &rateLimitErr) {
		t.Errorf("error = %v, want a plain not-found error, not RateLimitError", err)
	}
}

func TestProviderResolveVersionRateLimited(t *testing.T) {
	resetAt := time.Now().Add(30 * time.Minute).Truncate(time.Second)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetAt.Unix(), 10))
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL}
	_, err := p.ResolveVersion(context.Background(), provider.Coordinates{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"})
	if err == nil {
		t.Fatal("ResolveVersion() error = nil, want RateLimitError")
	}
	var rateLimitErr *RateLimitError
	if !errors.As(err, &rateLimitErr) {
		t.Fatalf("error = %v (%T), want *RateLimitError", err, err)
	}
	if !rateLimitErr.ResetAt.Equal(resetAt) {
		t.Errorf("ResetAt = %v, want %v", rateLimitErr.ResetAt, resetAt)
	}
}

func TestProviderFetchManifestSuccess(t *testing.T) {
	body := "name: skill-go\ntype: skill\nversion: v2.1.0\ndependencies:\n  - package: github.com/saola-ai/policy-security\n    version: v1.0.0\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/contents/saola-artifact.yaml") {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL}
	m, err := p.FetchManifest(context.Background(), provider.ResolvedVersion{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0", Digest: "abc123"})
	if err != nil {
		t.Fatalf("FetchManifest() error = %v, want nil", err)
	}
	if m.Name != "skill-go" || m.Type != "skill" || m.Version != "v2.1.0" {
		t.Errorf("manifest = %+v, want Name=skill-go Type=skill Version=v2.1.0", m)
	}
	if len(m.Dependencies) != 1 || m.Dependencies[0].Package != "github.com/saola-ai/policy-security" {
		t.Errorf("Dependencies = %+v, want one dependency on policy-security", m.Dependencies)
	}
}

func TestProviderFetchManifestMissingFileReturnsDefault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL}
	m, err := p.FetchManifest(context.Background(), provider.ResolvedVersion{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0", Digest: "abc123"})
	if err != nil {
		t.Fatalf("FetchManifest() error = %v, want nil for a missing manifest file", err)
	}
	if m.Version != "v2.1.0" {
		t.Errorf("m.Version = %q, want v2.1.0", m.Version)
	}
	if len(m.Dependencies) != 0 {
		t.Errorf("m.Dependencies = %+v, want empty", m.Dependencies)
	}
}

func TestProviderDownloadBundlePrefersMatchingReleaseAsset(t *testing.T) {
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()

	mux.HandleFunc("GET /repos/saola-ai/skill-go/releases/tags/v2.1.0", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(releaseResponse{Assets: []releaseAsset{
			{Name: "checksums.txt", BrowserDownloadURL: "http://unused/checksums.txt"},
			{Name: "skill-go-v2.1.0.tar.gz", BrowserDownloadURL: srv.URL + "/assets/skill-go.tar.gz"},
		}})
	})
	mux.HandleFunc("GET /assets/skill-go.tar.gz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("asset bytes"))
	})

	p := &Provider{APIBaseURL: srv.URL, CodeloadBaseURL: srv.URL}
	rc, err := p.DownloadBundle(context.Background(), provider.ResolvedVersion{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"})
	if err != nil {
		t.Fatalf("DownloadBundle() error = %v, want nil", err)
	}
	defer rc.Close()

	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	if string(got) != "asset bytes" {
		t.Errorf("bundle = %q, want %q", got, "asset bytes")
	}
}

func TestProviderDownloadBundleFallsBackWhenReleaseHasNoMatchingAsset(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/saola-ai/skill-go/releases/tags/v2.1.0", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(releaseResponse{Assets: []releaseAsset{
			{Name: "checksums.txt", BrowserDownloadURL: "http://unused/checksums.txt"},
		}})
	})
	mux.HandleFunc("GET /saola-ai/skill-go/tar.gz/refs/tags/abc123commitsha", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("codeload bytes"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL, CodeloadBaseURL: srv.URL}
	rc, err := p.DownloadBundle(context.Background(), provider.ResolvedVersion{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0", Digest: "abc123commitsha"})
	if err != nil {
		t.Fatalf("DownloadBundle() error = %v, want nil", err)
	}
	defer rc.Close()

	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	if string(got) != "codeload bytes" {
		t.Errorf("bundle = %q, want %q", got, "codeload bytes")
	}
}

func TestProviderDownloadBundleFallsBackWhenNoRelease(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/saola-ai/skill-go/releases/tags/v2.1.0", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("GET /saola-ai/skill-go/tar.gz/refs/tags/abc123commitsha", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("codeload bytes"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL, CodeloadBaseURL: srv.URL}
	rc, err := p.DownloadBundle(context.Background(), provider.ResolvedVersion{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0", Digest: "abc123commitsha"})
	if err != nil {
		t.Fatalf("DownloadBundle() error = %v, want nil", err)
	}
	defer rc.Close()

	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	if string(got) != "codeload bytes" {
		t.Errorf("bundle = %q, want %q", got, "codeload bytes")
	}
}

func TestProviderDownloadBundleUsesResolvedCommitNotTag(t *testing.T) {
	// Regression test: DownloadBundle's codeload fallback must fetch by the
	// resolved immutable commit SHA, not the mutable tag — otherwise a
	// moved/force-replaced tag would silently change what a "resolved"
	// artifact downloads. A route registered only under the tag must NOT
	// be hit; only the digest-keyed route should serve the request.
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/saola-ai/skill-go/releases/tags/v2.1.0", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("GET /saola-ai/skill-go/tar.gz/refs/tags/v2.1.0", func(w http.ResponseWriter, r *http.Request) {
		t.Error("codeload fallback used the mutable tag instead of the resolved commit SHA")
		w.WriteHeader(http.StatusInternalServerError)
	})
	mux.HandleFunc("GET /saola-ai/skill-go/tar.gz/refs/tags/deadbeefcommitsha", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("immutable bytes"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL, CodeloadBaseURL: srv.URL}
	rc, err := p.DownloadBundle(context.Background(), provider.ResolvedVersion{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0", Digest: "deadbeefcommitsha"})
	if err != nil {
		t.Fatalf("DownloadBundle() error = %v, want nil", err)
	}
	defer rc.Close()

	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	if string(got) != "immutable bytes" {
		t.Errorf("bundle = %q, want %q", got, "immutable bytes")
	}
}

func TestProviderProvenanceMirrorsSourceResolution(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/saola-ai/skill-go/releases/tags/v2.1.0", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("GET /saola-ai/skill-go/tar.gz/refs/tags/abc123", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("codeload bytes"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL, CodeloadBaseURL: srv.URL}
	resolved := provider.ResolvedVersion{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0", Digest: "abc123"}
	prov, err := p.Provenance(context.Background(), resolved)
	if err != nil {
		t.Fatalf("Provenance() error = %v, want nil", err)
	}
	wantSource := codeloadTarballURL(srv.URL, "saola-ai", "skill-go", "abc123")
	if prov.SourceURL != wantSource {
		t.Errorf("SourceURL = %q, want %q", prov.SourceURL, wantSource)
	}
	if prov.Provider != "github" {
		t.Errorf("Provider = %q, want %q", prov.Provider, "github")
	}
	if prov.Digest != "abc123" {
		t.Errorf("Digest = %q, want %q", prov.Digest, "abc123")
	}
	if prov.FetchedAt.IsZero() {
		t.Error("FetchedAt is zero, want non-zero")
	}
}

func TestProviderSendsAuthorizationHeader(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(commitResponse{SHA: "abc123"})
	}))
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL, Token: "testtoken123"}
	if _, err := p.ResolveVersion(context.Background(), provider.Coordinates{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"}); err != nil {
		t.Fatalf("ResolveVersion() error = %v, want nil", err)
	}

	if gotAuth != "Bearer testtoken123" {
		t.Errorf("Authorization header = %q, want %q", gotAuth, "Bearer testtoken123")
	}
}

func TestProviderNeverLogsCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	const secret = "supersecrettoken-do-not-leak"
	p := &Provider{APIBaseURL: srv.URL, Token: secret}
	_, err := p.ResolveVersion(context.Background(), provider.Coordinates{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"})
	if err == nil {
		t.Fatal("ResolveVersion() error = nil, want error for 500 response")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("error = %q, leaks the configured token", err.Error())
	}
}

func TestProviderRejectsUnsupportedHost(t *testing.T) {
	p := &Provider{}
	_, err := p.ResolveVersion(context.Background(), provider.Coordinates{Package: "gitlab.com/saola-ai/skill-go", Version: "v2.1.0"})
	if err == nil {
		t.Fatal("ResolveVersion() error = nil, want error for unsupported host")
	}
}

func TestProviderDownloadBundleAndProvenanceRejectUnsupportedHost(t *testing.T) {
	p := &Provider{}
	bad := provider.ResolvedVersion{Package: "gitlab.com/saola-ai/skill-go", Version: "v1.0.0"}

	if _, err := p.DownloadBundle(context.Background(), bad); err == nil {
		t.Error("DownloadBundle() error = nil, want error for unsupported host")
	}
	if _, err := p.Provenance(context.Background(), bad); err == nil {
		t.Error("Provenance() error = nil, want error for unsupported host")
	}
	if _, err := p.FetchManifest(context.Background(), bad); err == nil {
		t.Error("FetchManifest() error = nil, want error for unsupported host")
	}
}

func TestRateLimitErrorMessages(t *testing.T) {
	resetAt := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name string
		err  *RateLimitError
		want string
	}{
		{"reset at", &RateLimitError{ResetAt: resetAt}, "resets at"},
		{"retry after", &RateLimitError{RetryAfter: 2 * time.Minute}, "retry after"},
		{"neither known", &RateLimitError{}, "rate limit exceeded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(tt.err.Error(), tt.want) {
				t.Errorf("Error() = %q, want it to contain %q", tt.err.Error(), tt.want)
			}
		})
	}
}

func TestProviderDefaultsWhenFieldsEmpty(t *testing.T) {
	p := &Provider{}
	if got := p.apiBase(); got != defaultAPIBaseURL {
		t.Errorf("apiBase() = %q, want %q", got, defaultAPIBaseURL)
	}
	if got := p.codeloadBase(); got != defaultBaseURL {
		t.Errorf("codeloadBase() = %q, want %q", got, defaultBaseURL)
	}
	if p.client() == nil {
		t.Error("client() = nil, want a default *http.Client")
	}

	custom := &http.Client{}
	p2 := &Provider{Client: custom}
	if p2.client() != custom {
		t.Error("client() did not return the configured custom client")
	}
}

func TestProviderResolveVersionSecondaryRateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL}
	_, err := p.ResolveVersion(context.Background(), provider.Coordinates{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"})
	var rateLimitErr *RateLimitError
	if !errors.As(err, &rateLimitErr) {
		t.Fatalf("error = %v (%T), want *RateLimitError", err, err)
	}
	if rateLimitErr.RetryAfter != 120*time.Second {
		t.Errorf("RetryAfter = %v, want 120s", rateLimitErr.RetryAfter)
	}
}

func TestProviderFetchManifestUnexpectedStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL}
	_, err := p.FetchManifest(context.Background(), provider.ResolvedVersion{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0", Digest: "abc"})
	if err == nil {
		t.Fatal("FetchManifest() error = nil, want error for 500 response")
	}
}

func TestProviderGetReleaseUnexpectedStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL, CodeloadBaseURL: srv.URL}
	_, err := p.DownloadBundle(context.Background(), provider.ResolvedVersion{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0"})
	if err == nil {
		t.Fatal("DownloadBundle() error = nil, want error when the release lookup itself fails with a server error")
	}
}

func TestProviderDownloadBundleUnexpectedStatus(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/saola-ai/skill-go/releases/tags/v2.1.0", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("GET /saola-ai/skill-go/tar.gz/refs/tags/abc123commitsha", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := &Provider{APIBaseURL: srv.URL, CodeloadBaseURL: srv.URL}
	_, err := p.DownloadBundle(context.Background(), provider.ResolvedVersion{Package: "github.com/saola-ai/skill-go", Version: "v2.1.0", Digest: "abc123commitsha"})
	if err == nil {
		t.Fatal("DownloadBundle() error = nil, want error for 500 response on the fallback download")
	}
}
