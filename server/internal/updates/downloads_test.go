package updates

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

const releaseList = `[
  {"tag_name": "v0.6.0-rc.1", "prerelease": true, "assets": [
    {"name": "Helium_0.6.0-rc.1_x64-setup.exe", "state": "uploaded", "size": 1, "browser_download_url": "https://github.com/o/r/releases/download/v0.6.0-rc.1/Helium_0.6.0-rc.1_x64-setup.exe"}]},
  {"tag_name": "v0.4.0", "published_at": "2026-12-20T15:47:22Z", "assets": [
    {"name": "Helium-0.4.0-android-debug.apk", "state": "uploaded", "size": 6186173, "browser_download_url": "https://github.com/o/r/releases/download/v0.4.0/Helium-0.4.0-android-debug.apk"},
    {"name": "Helium-0.4.0-android.apk", "state": "uploaded", "size": 5000000, "browser_download_url": "https://github.com/o/r/releases/download/v0.4.0/Helium-0.4.0-android.apk"},
    {"name": "Helium_0.4.0_universal.dmg", "state": "uploaded", "size": 5117312, "browser_download_url": "https://github.com/o/r/releases/download/v0.4.0/Helium_0.4.0_universal.dmg"},
    {"name": "Helium_0.4.0_x64-setup.exe", "state": "uploaded", "size": 1600520, "browser_download_url": "https://github.com/o/r/releases/download/v0.4.0/Helium_0.4.0_x64-setup.exe"}]},
  {"tag_name": "v0.10.0", "published_at": "2027-01-02T10:00:00Z", "assets": [
    {"name": "Helium_0.10.0_universal.dmg", "state": "starter", "size": 0, "browser_download_url": "https://github.com/o/r/releases/download/v0.10.0/Helium_0.10.0_universal.dmg"},
    {"name": "Helium_0.10.0_x64-setup.exe", "state": "uploaded", "size": 1700000, "browser_download_url": "https://github.com/o/r/releases/download/v0.10.0/Helium_0.10.0_x64-setup.exe"},
    {"name": "Helium-0.10.0-linux-x86_64.flatpak", "state": "uploaded", "size": 98000000, "browser_download_url": "https://github.com/o/r/releases/download/v0.10.0/Helium-0.10.0-linux-x86_64.flatpak"},
    {"name": "Helium-0.10.0-android.apk", "state": "uploaded", "size": 1, "browser_download_url": "https://evil.example/Helium-0.10.0-android.apk"}]},
  {"tag_name": "v0.9.0", "assets": []},
  {"tag_name": "v0.11.0", "draft": true, "assets": []},
  {"tag_name": "nightly", "assets": []}
]`

func TestFetchDownloads(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/releases" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, releaseList)
	}))
	defer srv.Close()
	c := NewChecker(nil, slog.New(slog.DiscardHandler), Options{Repository: "o/r", Token: "secret", CurrentVersion: "0.4.0", APIBase: srv.URL})

	list, err := c.fetchDownloads(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Every platform gets the newest finished installer: Windows and Linux
	// from 0.10.0 (newer than 0.9.0), the others still from 0.4.0.
	want := []struct{ platform, version, file string }{
		{PlatformWindows, "0.10.0", "Helium_0.10.0_x64-setup.exe"},
		{PlatformMacOS, "0.4.0", "Helium_0.4.0_universal.dmg"},
		{PlatformLinux, "0.10.0", "Helium-0.10.0-linux-x86_64.flatpak"},
		{PlatformAndroid, "0.4.0", "Helium-0.4.0-android.apk"},
	}
	if len(list) != len(want) {
		t.Fatalf("downloads = %+v", list)
	}
	for i, w := range want {
		if d := list[i]; d.Platform != w.platform || d.Version != w.version || d.FileName != w.file || d.TestBuild || d.SizeBytes < 1_000_000 {
			t.Errorf("download %d = %+v, want %+v", i, d, w)
		}
	}

	status = http.StatusNotFound
	if list, err = c.fetchDownloads(context.Background()); err != nil || len(list) != 0 {
		t.Fatalf("missing repository: %v, %v", list, err)
	}
	status = http.StatusForbidden
	if _, err = c.fetchDownloads(context.Background()); err == nil {
		t.Fatal("a refused request must keep the old list")
	}
}

func TestSelectDownloadsTestBuild(t *testing.T) {
	list := selectDownloads("o/r", []ghRelease{{TagName: "v0.4.0", Assets: []ghAsset{
		{Name: "Helium-0.4.0-android-debug.apk", State: "uploaded", Size: 1, URL: "https://github.com/o/r/releases/download/v0.4.0/Helium-0.4.0-android-debug.apk"},
	}}})
	if len(list) != 1 || !list[0].TestBuild {
		t.Fatalf("downloads = %+v", list)
	}
}
