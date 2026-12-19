package updater

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// Test the native updater even when the Go test runner itself is containerized.
// Managed deployment tests below set their own detected method and hints.
func TestMain(m *testing.M) {
	detectedMethod = "binary"
	os.Unsetenv("NINER_INSTALL_METHOD")
	os.Unsetenv("NINER_COMPOSE_SERVICE")
	os.Exit(m.Run())
}

func TestInstallationGuidance(t *testing.T) {
	original, version := detectedMethod, CurrentVersion
	t.Cleanup(func() { detectedMethod, CurrentVersion = original, version })
	CurrentVersion = "1.0.1"
	for _, tc := range []struct {
		detected, hint, service, method, command string
	}{
		{"binary", "", "", "binary", "niner update"},
		{"source", "", "", "source", "git pull --ff-only"},
		{"binary", "source", "", "source", "git pull --ff-only"},
		{"binary", "docker-compose-build", "", "docker-compose-build", "git pull --ff-only && docker compose up -d --build"},
		{"container", "docker-compose", "", "docker-compose", "docker compose pull && docker compose up -d"},
		{"container", "docker-compose", "router", "docker-compose", "docker compose pull router && docker compose up -d --no-deps router"},
		{"container", "docker-run", "", "docker-run", "docker pull ghcr.io/ilystack/niner:latest"},
		{"container", "docker-build", "", "docker-build", `git pull --ff-only && docker build --build-arg GO_VERSION="$(bash scripts/go-version.sh)" -t niner:local .`},
		{"container", "", "", "container", ""},
		{"container", "binary", "", "container", ""},
		{"container", "source", "", "container", ""},
		{"container", "unknown", "", "container", ""},
	} {
		t.Run(tc.detected+"/"+tc.hint+"/"+tc.service, func(t *testing.T) {
			detectedMethod = tc.detected
			t.Setenv("NINER_INSTALL_METHOD", tc.hint)
			t.Setenv("NINER_COMPOSE_SERVICE", tc.service)
			got := CurrentInstallation()
			if got.Method != tc.method || got.Command != tc.command || got.Label == "" {
				t.Fatalf("unexpected installation: %+v", got)
			}
			if got.CanSelfUpdate != (tc.method == "binary") || got.CanSelfUpdate != (CheckSelfUpdate() == nil) {
				t.Fatalf("mismatched update permissions: %+v", got)
			}
			if !got.CanSelfUpdate && got.Instructions == "" {
				t.Error("managed install missing instructions")
			}
		})
	}
}

func TestDockerRunPullsOfferedChannel(t *testing.T) {
	t.Setenv("NINER_INSTALL_METHOD", "docker-run")
	for version, tag := range map[string]string{"1.1.0": "latest", "1.1.0-exp.1": "exp"} {
		if got := installationForVersion(version).Command; got != "docker pull ghcr.io/ilystack/niner:"+tag {
			t.Errorf("target %s: unexpected command %q", version, got)
		}
	}
}

func TestGoRunExecutable(t *testing.T) {
	if !isGoRun(filepath.Join(t.TempDir(), "go-build1234", "b001", "exe", "niner.exe")) {
		t.Error("did not recognize go run")
	}
	entry := strings.Repeat("ab", 32) + "-d"
	if !isGoRun(filepath.Join("cache", "ab", entry, "niner")) ||
		isGoRun(filepath.Join("bin", "cd", entry, "niner")) {
		t.Error("incorrect Go executable cache detection")
	}
	if isGoRun(filepath.Join("usr", "local", "bin", "niner")) {
		t.Error("ordinary executable classified as a development build")
	}
}

func TestManagedUpdateOnlyChecksVersion(t *testing.T) {
	t.Setenv("NINER_INSTALL_METHOD", "docker-compose-build")
	t.Setenv("AUTO_UPDATE", "true")
	oldInfo, oldTime, oldAPI := cachedInfo, lastCheckTime, githubReleasesAPI
	oldFlag, oldRestart := autoUpdateEnabled, restartSelf
	t.Cleanup(func() {
		cachedInfo, lastCheckTime, githubReleasesAPI = oldInfo, oldTime, oldAPI
		autoUpdateEnabled, restartSelf = oldFlag, oldRestart
	})
	cachedInfo = nil
	restartSelf = func() { t.Fatal("attempted to restart the container") }
	stubRunningBinary(t, []byte("existing binary"))
	SetAutoUpdate(true)
	if GetStatus().AutoUpdateEnabled || GetCachedInfo().Installation.Method != "docker-compose-build" {
		t.Fatal("managed install allowed auto-update or lacked guidance before first check")
	}

	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/version.json" {
			t.Errorf("unexpected request for %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"latestVersion":"99.0.0","releaseNotes":"New features","downloadUrl":"http://%s/asset","installation":{"canSelfUpdate":true,"command":"unexpected"}}`, r.Host)
	}))
	defer server.Close()
	t.Setenv("UPDATE_URL", server.URL+"/version.json")
	githubReleasesAPI = server.URL + "/repos/%s/releases/latest"
	runCheckCycle(context.Background())
	got := GetCachedInfo()
	if !got.HasUpdate || got.ReleaseNotes != "New features" || got.Installation != CurrentInstallation() ||
		got.DownloadURL != "" || got.SHA256 != "" {
		t.Fatalf("managed update metadata: %+v", got)
	}
	if err := PerformSelfUpdate(server.URL+"/asset", strings.Repeat("ab", 32)); err == nil || !strings.Contains(err.Error(), "docker compose") {
		t.Fatalf("expected deployment instructions, got %v", err)
	}
	if requests.Load() != 1 {
		t.Fatalf("expected only the manifest request, got %d", requests.Load())
	}
}
