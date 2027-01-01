package updates

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ArgonHC/Helium/server/internal/settings"
)

// Platforms with an installer (assets built by .github/workflows/apps.yml).
const (
	PlatformWindows = "windows"
	PlatformMacOS   = "macos"
	PlatformLinux   = "linux"
	PlatformAndroid = "android"
)

var platforms = []string{PlatformWindows, PlatformMacOS, PlatformLinux, PlatformAndroid}

// Download is an installer of the Helium apps attached to a GitHub release.
type Download struct {
	Platform  string `json:"platform"`
	Version   string `json:"version"`
	FileName  string `json:"file_name"`
	SizeBytes int64  `json:"size_bytes"`
	URL       string `json:"url"`
	// TestBuild marks an Android build without a release signature: a later
	// signed version cannot be installed over it.
	TestBuild   bool      `json:"test_build"`
	PublishedAt time.Time `json:"published_at"`
}

// Downloads is the public list of installers.
type Downloads struct {
	ReleasesURL string     `json:"releases_url"`
	Downloads   []Download `json:"downloads"`
}

// Downloads returns the newest known installer of every platform without
// contacting GitHub. The list is refreshed by Check; it is empty until the
// first check and while update checks have never run.
func (c *Checker) Downloads(ctx context.Context) Downloads {
	out := Downloads{ReleasesURL: fmt.Sprintf("https://github.com/%s/releases", c.repo), Downloads: []Download{}}
	raw, err := c.settings.Raw(ctx, settings.UpdatesDownloads)
	if err != nil || raw == nil {
		return out
	}
	var list []Download
	if json.Unmarshal(raw, &list) == nil {
		// The repository may have been changed since the list was stored.
		for _, d := range list {
			if strings.HasPrefix(d.URL, assetPrefix(c.repo)) {
				out.Downloads = append(out.Downloads, d)
			}
		}
	}
	return out
}

func (c *Checker) refreshDownloads(ctx context.Context) error {
	list, err := c.fetchDownloads(ctx)
	if err != nil {
		return err
	}
	return c.settings.SetInternal(ctx, settings.UpdatesDownloads, list)
}

// fetchDownloads looks through the recent releases instead of only the
// latest one: a new release has no installers until its builds are done, and
// the build of one platform can fail. The apps load the web app from the
// server, so an older app works as well.
func (c *Checker) fetchDownloads(ctx context.Context) ([]Download, error) {
	req, err := c.newRequest(ctx, "/releases?per_page=30")
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("github request failed: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return []Download{}, nil
	default:
		return nil, fmt.Errorf("github returned %s", resp.Status)
	}
	var releases []ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&releases); err != nil {
		return nil, fmt.Errorf("invalid release list JSON: %w", err)
	}
	return selectDownloads(c.repo, releases), nil
}

func assetPrefix(repo string) string {
	return fmt.Sprintf("https://github.com/%s/releases/download/", repo)
}

// selectDownloads picks the installer of the newest stable release that has
// one, separately for every platform.
func selectDownloads(repo string, releases []ghRelease) []Download {
	stable := make([]ghRelease, 0, len(releases))
	for _, r := range releases {
		if v, ok := parse(r.TagName); ok && !r.Draft && !r.Prerelease && len(v.pre) == 0 {
			stable = append(stable, r)
		}
	}
	slices.SortStableFunc(stable, func(a, b ghRelease) int {
		n, _ := Compare(b.TagName, a.TagName)
		return n
	})
	out := []Download{}
	for _, platform := range platforms {
		for _, r := range stable {
			if d, ok := releaseDownload(repo, r, platform); ok {
				out = append(out, d)
				break
			}
		}
	}
	return out
}

func releaseDownload(repo string, r ghRelease, platform string) (Download, bool) {
	var found Download
	for _, a := range r.Assets {
		if a.State != "uploaded" || assetPlatform(a.Name) != platform || !strings.HasPrefix(a.URL, assetPrefix(repo)) {
			continue
		}
		d := Download{
			Platform: platform, Version: strings.TrimPrefix(r.TagName, "v"), FileName: a.Name, SizeBytes: a.Size, URL: a.URL,
			TestBuild: strings.HasSuffix(a.Name, "-debug.apk"), PublishedAt: r.PublishedAt,
		}
		// A signed build wins over a test build of the same release.
		if found.URL == "" || (found.TestBuild && !d.TestBuild) {
			found = d
		}
	}
	return found, found.URL != ""
}

func assetPlatform(name string) string {
	switch {
	case strings.HasSuffix(name, "-setup.exe"):
		return PlatformWindows
	case strings.HasSuffix(name, ".dmg"):
		return PlatformMacOS
	case strings.HasSuffix(name, ".flatpak"):
		return PlatformLinux
	case strings.HasSuffix(name, ".apk"):
		return PlatformAndroid
	}
	return ""
}
