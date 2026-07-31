package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/saola-ai/saola/internal/provider"
	"gopkg.in/yaml.v3"
)

const (
	defaultAPIBaseURL    = "https://api.github.com"
	artifactManifestPath = "saola-artifact.yaml"
)

// Provider is a real ArtifactProvider backed by the GitHub REST API,
// GitHub Releases, and codeload tarballs. It supports public repositories
// only. Token is optional; if set, it is sent as a Bearer token on every
// request and is never included in any error message or log output.
type Provider struct {
	// Client is the HTTP client used for every request. If nil, a client
	// with a default timeout is used.
	Client *http.Client
	// Token is an optional GitHub token, sent as "Authorization: Bearer
	// <token>". Never logged or included in error messages.
	Token string
	// APIBaseURL overrides the GitHub REST API base URL. If empty,
	// defaultAPIBaseURL is used. Tests override this to point at an
	// httptest.Server.
	APIBaseURL string
	// CodeloadBaseURL overrides the codeload fallback base URL. If empty,
	// defaultBaseURL (from fetch.go) is used.
	CodeloadBaseURL string
}

var _ provider.ArtifactProvider = (*Provider)(nil)

func (p *Provider) client() *http.Client {
	if p.Client != nil {
		return p.Client
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func (p *Provider) apiBase() string {
	if p.APIBaseURL != "" {
		return p.APIBaseURL
	}
	return defaultAPIBaseURL
}

func (p *Provider) codeloadBase() string {
	if p.CodeloadBaseURL != "" {
		return p.CodeloadBaseURL
	}
	return defaultBaseURL
}

// RateLimitError indicates a GitHub API rate limit was hit — either the
// primary limit (ResetAt tells you when it clears) or a secondary limit
// (RetryAfter tells you how long to wait).
type RateLimitError struct {
	ResetAt    time.Time
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	switch {
	case !e.ResetAt.IsZero():
		return fmt.Sprintf("github: rate limit exceeded, resets at %s", e.ResetAt.Format(time.RFC3339))
	case e.RetryAfter > 0:
		return fmt.Sprintf("github: rate limit exceeded, retry after %s", e.RetryAfter)
	default:
		return "github: rate limit exceeded"
	}
}

// splitPackage parses a Go-module-style package path ("host/owner/repo")
// into the owner/repo pair the API needs, rejecting any host other than
// github.com.
func splitPackage(pkg string) (owner, repo string, err error) {
	parts := strings.Split(pkg, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", fmt.Errorf("invalid package %q, want \"host/owner/repo\"", pkg)
	}
	if parts[0] != "github.com" {
		return "", "", fmt.Errorf("unsupported provider host %q in package %q", parts[0], pkg)
	}
	return parts[1], parts[2], nil
}

// doRequest issues an authenticated GET request. Callers must close
// resp.Body when err is nil. accept overrides the default GitHub API
// Accept header when non-empty (used for raw-content and asset requests).
func (p *Provider) doRequest(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if accept == "" {
		accept = "application/vnd.github+json"
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if p.Token != "" {
		req.Header.Set("Authorization", "Bearer "+p.Token)
	}

	resp, err := p.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("github request failed: %w", err)
	}
	return resp, nil
}

// checkRateLimit inspects resp for a rate-limit response and returns a
// *RateLimitError if so, or nil otherwise.
func checkRateLimit(resp *http.Response) error {
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusTooManyRequests {
		return nil
	}

	if remaining := resp.Header.Get("X-RateLimit-Remaining"); remaining == "0" {
		var resetAt time.Time
		if resetStr := resp.Header.Get("X-RateLimit-Reset"); resetStr != "" {
			if unixSec, err := strconv.ParseInt(resetStr, 10, 64); err == nil {
				resetAt = time.Unix(unixSec, 0)
			}
		}
		return &RateLimitError{ResetAt: resetAt}
	}

	if retryAfter := resp.Header.Get("Retry-After"); retryAfter != "" {
		if secs, err := strconv.Atoi(retryAfter); err == nil {
			return &RateLimitError{RetryAfter: time.Duration(secs) * time.Second}
		}
	}

	return nil
}

type commitResponse struct {
	SHA string `json:"sha"`
}

// ResolveVersion resolves coords.Version (a tag or any git ref) to its
// immutable commit SHA via the GitHub commits API, which transparently
// resolves both lightweight and annotated tags — no manual git-object
// traversal needed.
func (p *Provider) ResolveVersion(ctx context.Context, coords provider.Coordinates) (provider.ResolvedVersion, error) {
	owner, repo, err := splitPackage(coords.Package)
	if err != nil {
		return provider.ResolvedVersion{}, err
	}

	url := fmt.Sprintf("%s/repos/%s/%s/commits/%s", p.apiBase(), owner, repo, coords.Version)
	resp, err := p.doRequest(ctx, url, "")
	if err != nil {
		return provider.ResolvedVersion{}, fmt.Errorf("resolve %s@%s: %w", coords.Package, coords.Version, err)
	}
	defer resp.Body.Close()

	if rlErr := checkRateLimit(resp); rlErr != nil {
		return provider.ResolvedVersion{}, rlErr
	}
	if resp.StatusCode != http.StatusOK {
		return provider.ResolvedVersion{}, fmt.Errorf("resolve %s@%s: unexpected status %d", coords.Package, coords.Version, resp.StatusCode)
	}

	var commit commitResponse
	if err := json.NewDecoder(resp.Body).Decode(&commit); err != nil {
		return provider.ResolvedVersion{}, fmt.Errorf("resolve %s@%s: decode response: %w", coords.Package, coords.Version, err)
	}

	return provider.ResolvedVersion{
		Package:    coords.Package,
		Version:    coords.Version,
		Digest:     commit.SHA,
		ResolvedAt: time.Now(),
	}, nil
}

// FetchManifest fetches the artifact's own well-known manifest file at the
// resolved commit. If the file does not exist — true for virtually every
// ordinary repository today, since this is a new, Saola-specific
// convention — that is not an error: it returns a default manifest
// declaring no further dependencies, so resolution still succeeds.
func (p *Provider) FetchManifest(ctx context.Context, resolved provider.ResolvedVersion) (provider.ArtifactManifest, error) {
	owner, repo, err := splitPackage(resolved.Package)
	if err != nil {
		return provider.ArtifactManifest{}, err
	}

	url := fmt.Sprintf("%s/repos/%s/%s/contents/%s?ref=%s", p.apiBase(), owner, repo, artifactManifestPath, resolved.Digest)
	resp, err := p.doRequest(ctx, url, "application/vnd.github.raw+json")
	if err != nil {
		return provider.ArtifactManifest{}, fmt.Errorf("fetch manifest %s@%s: %w", resolved.Package, resolved.Version, err)
	}
	defer resp.Body.Close()

	if rlErr := checkRateLimit(resp); rlErr != nil {
		return provider.ArtifactManifest{}, rlErr
	}
	if resp.StatusCode == http.StatusNotFound {
		return provider.ArtifactManifest{Version: resolved.Version}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return provider.ArtifactManifest{}, fmt.Errorf("fetch manifest %s@%s: unexpected status %d", resolved.Package, resolved.Version, resp.StatusCode)
	}

	var m provider.ArtifactManifest
	if err := yaml.NewDecoder(resp.Body).Decode(&m); err != nil {
		return provider.ArtifactManifest{}, fmt.Errorf("fetch manifest %s@%s: decode response: %w", resolved.Package, resolved.Version, err)
	}
	return m, nil
}

type releaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type releaseResponse struct {
	Assets []releaseAsset `json:"assets"`
}

// getRelease looks up the GitHub Release tagged tag. A nil release (with a
// nil error) means no release exists for that tag — the caller falls back
// to codeload, this is not itself an error condition.
func (p *Provider) getRelease(ctx context.Context, owner, repo, tag string) (*releaseResponse, error) {
	url := fmt.Sprintf("%s/repos/%s/%s/releases/tags/%s", p.apiBase(), owner, repo, tag)
	resp, err := p.doRequest(ctx, url, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if rlErr := checkRateLimit(resp); rlErr != nil {
		return nil, rlErr
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get release %s/%s@%s: unexpected status %d", owner, repo, tag, resp.StatusCode)
	}

	var release releaseResponse
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return nil, fmt.Errorf("get release %s/%s@%s: decode response: %w", owner, repo, tag, err)
	}
	return &release, nil
}

// resolveSourceURL decides which URL DownloadBundle/Provenance should use:
// a release asset matching .tar.gz/.tgz if tag has a release with one,
// otherwise the codeload tarball for digest — the resolved, immutable
// commit SHA, not tag. Using the mutable tag here would mean a moved or
// force-replaced tag could silently change what a "resolved" artifact
// downloads, even though digest is documented as immutable. The GitHub
// Releases API itself is keyed by the human-readable tag, so the release
// lookup step still uses tag; only the codeload fallback URL uses digest.
// codeload accepts a full commit SHA in the exact same URL shape as a tag.
func (p *Provider) resolveSourceURL(ctx context.Context, owner, repo, tag, digest string) (string, error) {
	release, err := p.getRelease(ctx, owner, repo, tag)
	if err != nil {
		return "", err
	}
	if release != nil {
		for _, a := range release.Assets {
			if strings.HasSuffix(a.Name, ".tar.gz") || strings.HasSuffix(a.Name, ".tgz") {
				return a.BrowserDownloadURL, nil
			}
		}
	}
	return codeloadCommitTarballURL(p.codeloadBase(), owner, repo, digest), nil
}

// DownloadBundle downloads the artifact's bundle, preferring a matching
// GitHub Release asset over the codeload tarball fetched by the resolved
// immutable commit SHA.
func (p *Provider) DownloadBundle(ctx context.Context, resolved provider.ResolvedVersion) (io.ReadCloser, error) {
	owner, repo, err := splitPackage(resolved.Package)
	if err != nil {
		return nil, err
	}

	url, err := p.resolveSourceURL(ctx, owner, repo, resolved.Version, resolved.Digest)
	if err != nil {
		return nil, fmt.Errorf("download %s@%s: %w", resolved.Package, resolved.Version, err)
	}

	resp, err := p.doRequest(ctx, url, "*/*")
	if err != nil {
		return nil, fmt.Errorf("download %s@%s: %w", resolved.Package, resolved.Version, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("download %s@%s: unexpected status %d", resolved.Package, resolved.Version, resp.StatusCode)
	}
	return resp.Body, nil
}

// Provenance reports where an artifact would be downloaded from — a
// release asset or the codeload tarball, mirroring DownloadBundle's own
// source resolution.
func (p *Provider) Provenance(ctx context.Context, resolved provider.ResolvedVersion) (provider.Provenance, error) {
	owner, repo, err := splitPackage(resolved.Package)
	if err != nil {
		return provider.Provenance{}, err
	}

	url, err := p.resolveSourceURL(ctx, owner, repo, resolved.Version, resolved.Digest)
	if err != nil {
		return provider.Provenance{}, fmt.Errorf("provenance %s@%s: %w", resolved.Package, resolved.Version, err)
	}

	return provider.Provenance{
		Provider:  "github",
		SourceURL: url,
		Digest:    resolved.Digest,
		FetchedAt: time.Now(),
	}, nil
}
