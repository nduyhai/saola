// Package github fetches GitHub-hosted artifact tarballs by owner/repo/tag.
package github

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

const defaultBaseURL = "https://codeload.github.com"

// codeloadTarballURL builds a codeload tag-tarball URL, used by
// HTTPFetcher's tag-based fetch.
func codeloadTarballURL(base, owner, repo, ref string) string {
	return fmt.Sprintf("%s/%s/%s/tar.gz/refs/tags/%s", base, owner, repo, ref)
}

// codeloadCommitTarballURL builds a codeload tarball URL for a raw commit
// SHA. Unlike a tag or branch ref, a bare commit is not addressed under
// "refs/tags/" or "refs/heads/" — codeload uses a distinct URL shape with
// no such prefix. Used by Provider's codeload fallback path, which fetches
// by the already-resolved immutable commit rather than the mutable tag.
func codeloadCommitTarballURL(base, owner, repo, commit string) string {
	return fmt.Sprintf("%s/%s/%s/tar.gz/%s", base, owner, repo, commit)
}

// Fetcher retrieves the tarball for a repository pinned to a tag.
type Fetcher interface {
	Fetch(ctx context.Context, owner, repo, ref string) (io.ReadCloser, error)
}

// HTTPFetcher fetches tarballs from GitHub's codeload endpoint, the same
// static-archive path GitHub's "Download ZIP" and Go's module proxy use.
// It requires no authentication for public repositories.
type HTTPFetcher struct {
	// Client is the HTTP client used to fetch. If nil, a client with a
	// default timeout is used.
	Client *http.Client
	// BaseURL overrides the codeload base URL. If empty, defaultBaseURL is
	// used. Tests override this to point at an httptest.Server.
	BaseURL string
}

// Fetch streams the tarball for owner/repo at ref. The caller must close the
// returned ReadCloser.
func (f *HTTPFetcher) Fetch(ctx context.Context, owner, repo, ref string) (io.ReadCloser, error) {
	base := f.BaseURL
	if base == "" {
		base = defaultBaseURL
	}
	url := codeloadTarballURL(base, owner, repo, ref)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("fetch %s/%s@%s: %w", owner, repo, ref, err)
	}

	client := f.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s/%s@%s: %w", owner, repo, ref, err)
	}

	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("fetch %s/%s@%s: unexpected status %d", owner, repo, ref, resp.StatusCode)
	}

	return resp.Body, nil
}
