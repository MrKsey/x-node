package main

import (
	"net/http"
	"net/http/httptest"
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
	installed, target, outdated := yggUpdateState()
	if target != yggUpdateVersion {
		t.Fatalf("target = %q, want %q", target, yggUpdateVersion)
	}
	if installed == "" && outdated {
		t.Fatal("a missing yggdrasil binary was reported as outdated")
	}
}

// TestWebUpdateCarriesYggdrasilState checks the Update card payload: the
// Yggdrasil fields are local and must be filled from the installed binary even
// when the cached GitHub answer was taken earlier.
func TestWebUpdateCarriesYggdrasilState(t *testing.T) {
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
