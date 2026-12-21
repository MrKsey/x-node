package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestYggVersionOlder(t *testing.T) {
	cases := []struct {
		current string
		want    bool
	}{
		{"0.5.15", true},
		{"0.5.14", true},
		{"0.4.9", true},
		{"v0.5.15", true},
		{"0.5.16", false},
		{"0.5.17", false},
		{"0.6.0", false},
		{"", false},
		{"unknown", false},
	}
	for _, tc := range cases {
		if got := yggVersionOlder(tc.current, yggUpdateVersion); got != tc.want {
			t.Errorf("yggVersionOlder(%q, %q) = %v, want %v", tc.current, yggUpdateVersion, got, tc.want)
		}
	}
}

func TestYggDebArchAndURL(t *testing.T) {
	arch := yggDebArch()
	switch runtime.GOARCH {
	case "amd64", "arm64":
		if arch != runtime.GOARCH {
			t.Fatalf("yggDebArch() = %q on %s", arch, runtime.GOARCH)
		}
	case "arm":
		if arch != "armhf" {
			t.Fatalf("yggDebArch() = %q on arm, want armhf", arch)
		}
	default:
		if arch != "" {
			t.Fatalf("yggDebArch() = %q on %s, want an empty arch", arch, runtime.GOARCH)
		}
	}
	want := "https://github.com/yggdrasil-network/yggdrasil-go/releases/download/v" + yggUpdateVersion + "/yggdrasil-" + yggUpdateVersion + "-arm64.deb"
	if got := yggDebURL(yggUpdateVersion, "arm64"); got != want {
		t.Fatalf("yggDebURL = %q, want %q", got, want)
	}
}

func TestYggUpdateStateReportsTheExpectedRelease(t *testing.T) {
	old := yggIncompatiblePath
	yggIncompatiblePath = filepath.Join(t.TempDir(), "ygg-incompatible.json")
	defer func() { yggIncompatiblePath = old }()
	installed, target, outdated, blocked := yggUpdateState()
	if target != yggUpdateVersion {
		t.Fatalf("target = %q, want %q", target, yggUpdateVersion)
	}
	if installed == "" && outdated {
		t.Fatal("a missing yggdrasil binary was reported as outdated")
	}
	if blocked != "" {
		t.Fatalf("blocked = %q without a recorded probe failure", blocked)
	}
}

func TestYggIncompatibleStateRoundTrip(t *testing.T) {
	old := yggIncompatiblePath
	yggIncompatiblePath = filepath.Join(t.TempDir(), "ygg-incompatible.json")
	defer func() { yggIncompatiblePath = old }()

	if got := yggReadIncompatible(yggUpdateVersion); got != "" {
		t.Fatalf("a missing record returned %q", got)
	}
	yggRecordIncompatible(yggUpdateVersion, "illegal instruction")
	if got := yggReadIncompatible(yggUpdateVersion); got != "illegal instruction" {
		t.Fatalf("recorded reason = %q", got)
	}
	// A record for another release is stale: the next release is probed again.
	if got := yggReadIncompatible("0.5.17"); got != "" {
		t.Fatalf("a record of %s applied to another release: %q", yggUpdateVersion, got)
	}
	yggClearIncompatible()
	if got := yggReadIncompatible(yggUpdateVersion); got != "" {
		t.Fatalf("the record survived clear: %q", got)
	}
}

func TestYggProbeDebRejectsGarbage(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("dpkg-deb is only used on Linux")
	}
	if _, err := exec.LookPath("dpkg-deb"); err != nil {
		t.Skip("dpkg-deb is not installed")
	}
	path := filepath.Join(t.TempDir(), "bad.deb")
	if err := os.WriteFile(path, []byte("not a deb"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := yggProbeDeb(context.Background(), path); err == nil {
		t.Fatal("a broken package passed the pre-flight probe")
	}
}

func TestParseYggVersion(t *testing.T) {
	name, version := parseYggVersion([]byte("2026/12/21 11:00:00 Build name: yggdrasil\n2026/12/21 11:00:00 Build version: 0.5.16\n"))
	if name != "yggdrasil" || version != "0.5.16" {
		t.Fatalf("parseYggVersion = %q, %q", name, version)
	}
}

// TestWebUpdateCarriesYggdrasilState checks the Update card payload: the
// Yggdrasil fields are local and must be filled from the installed binary even
// when the cached GitHub answer was taken earlier.
func TestWebUpdateCarriesYggdrasilState(t *testing.T) {
	old := yggIncompatiblePath
	yggIncompatiblePath = filepath.Join(t.TempDir(), "ygg-incompatible.json")
	defer func() { yggIncompatiblePath = old }()
	server, _ := newTestWebServer(t)
	server.updateMu.Lock()
	server.updateCache = &updateInfo{Current: daemonVersion, Latest: daemonVersion}
	server.updateCheckedAt = time.Now()
	server.updateMu.Unlock()
	ts := httptest.NewServer(server)
	defer ts.Close()
	client := testClient(t)
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/test/web/api/login",
		map[string]string{"username": "admin", "password": "correct horse battery staple"}, true); code != http.StatusOK {
		t.Fatalf("login failed")
	}
	code, payload := doJSON(t, client, http.MethodGet, ts.URL+"/test/web/api/update", nil, false)
	if code != http.StatusOK {
		t.Fatalf("GET update = %d %v", code, payload)
	}
	if payload["yggTarget"] != yggUpdateVersion {
		t.Fatalf("yggTarget = %v, want %q", payload["yggTarget"], yggUpdateVersion)
	}
}

// TestWebUpdateReportsBlockedYggdrasil checks that a recorded pre-flight
// failure reaches the card: the daemon cannot install the package itself and
// must explain why the upgrade is not offered instead of failing on every try.
func TestWebUpdateReportsBlockedYggdrasil(t *testing.T) {
	old := yggIncompatiblePath
	yggIncompatiblePath = filepath.Join(t.TempDir(), "ygg-incompatible.json")
	defer func() { yggIncompatiblePath = old }()
	server, _ := newTestWebServer(t)
	server.updateMu.Lock()
	server.updateCache = &updateInfo{Current: daemonVersion, Latest: daemonVersion}
	server.updateCheckedAt = time.Now()
	server.updateMu.Unlock()
	ts := httptest.NewServer(server)
	defer ts.Close()
	client := testClient(t)
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/test/web/api/login",
		map[string]string{"username": "admin", "password": "correct horse battery staple"}, true); code != http.StatusOK {
		t.Fatalf("login failed")
	}
	// Without a working yggdrasil on the test machine there is nothing to
	// report as outdated, so the record alone must not surface.
	yggRecordIncompatible(yggUpdateVersion, "illegal instruction")
	code, payload := doJSON(t, client, http.MethodGet, ts.URL+"/test/web/api/update", nil, false)
	if code != http.StatusOK {
		t.Fatalf("GET update = %d %v", code, payload)
	}
	if payload["yggOutdated"] == true && payload["yggBlocked"] != "illegal instruction" {
		t.Fatalf("yggBlocked = %v, want the recorded reason", payload["yggBlocked"])
	}
}

func TestWebUpdateYggRefusesWithoutHelper(t *testing.T) {
	if runtime.GOOS == "linux" && requestHelperInstalled() {
		t.Skip("a real root helper is running on this machine")
	}
	server, _ := newTestWebServer(t)
	ts := httptest.NewServer(server)
	defer ts.Close()
	client := testClient(t)
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/test/web/api/login",
		map[string]string{"username": "admin", "password": "correct horse battery staple"}, true); code != http.StatusOK {
		t.Fatalf("login failed")
	}
	code, payload := doJSON(t, client, http.MethodPost, ts.URL+"/test/web/api/update/ygg", nil, true)
	if code != http.StatusConflict || payload["error"] != "helper_missing" {
		t.Fatalf("POST update/ygg = %d %v, want 409 helper_missing", code, payload)
	}
}
