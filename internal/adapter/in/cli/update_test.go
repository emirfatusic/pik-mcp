package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mustafaGlobal/pik-mcp/internal/version"
)

func TestVersionCommands(t *testing.T) {
	origVer, origCommit, origDate := version.Version, version.Commit, version.Date
	t.Cleanup(func() {
		version.Version, version.Commit, version.Date = origVer, origCommit, origDate
	})
	version.Version = "v1.5.0"
	version.Commit = "deadbee"
	version.Date = "2026-11-21T15:00:00Z"

	gw := &fakeGateway{}

	t.Run("pik version", func(t *testing.T) {
		var out bytes.Buffer
		if code := Run(context.Background(), []string{"pik", "version"}, gw, &out); code != 0 {
			t.Fatalf("exited %d: %s", code, out.String())
		}
		got := strings.TrimSpace(out.String())
		want := "pik v1.5.0 (commit deadbee, built 2026-11-21T15:00:00Z)"
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("pik --version", func(t *testing.T) {
		var out bytes.Buffer
		if code := Run(context.Background(), []string{"pik", "--version"}, gw, &out); code != 0 {
			t.Fatalf("exited %d: %s", code, out.String())
		}
		if !strings.Contains(out.String(), "v1.5.0") {
			t.Fatalf("expected version in output, got %q", out.String())
		}
	})

	t.Run("pik version --json", func(t *testing.T) {
		var out bytes.Buffer
		if code := Run(context.Background(), []string{"pik", "version", "--json"}, gw, &out); code != 0 {
			t.Fatalf("exited %d: %s", code, out.String())
		}
		var doc versionDocument
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatalf("invalid json: %v\n%s", err, out.String())
		}
		if doc.SchemaVersion != 1 || doc.Version != "v1.5.0" || doc.Commit != "deadbee" || doc.Date != "2026-11-21T15:00:00Z" {
			t.Fatalf("unexpected doc: %+v", doc)
		}
		if doc.OS != runtime.GOOS || doc.Arch != runtime.GOARCH {
			t.Fatalf("unexpected platform: %s/%s", doc.OS, doc.Arch)
		}
	})
}

func TestCompareSemver(t *testing.T) {
	tests := []struct {
		name    string
		current string
		latest  string
		want    int
		wantErr bool
	}{
		{"minor multi-digit", "v1.2.0", "v1.10.0", -1, false},
		{"equal", "v1.10.0", "v1.10.0", 0, false},
		{"equal without v", "1.10.0", "v1.10.0", 0, false},
		{"current newer", "v2.0.0", "v1.9.9", 1, false},
		{"patch bump", "v1.2.3", "v1.2.4", -1, false},
		{"prerelease older than release", "v1.2.0-rc.1", "v1.2.0", -1, false},
		{"release newer than prerelease", "v1.2.0", "v1.2.0-rc.1", 1, false},
		{"dev build always older", "dev", "v0.1.0", -1, false},
		{"empty current treated as dev", "", "v1.0.0", -1, false},
		{"invalid latest errors", "v1.0.0", "not-a-version", 0, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := compareSemver(tc.current, tc.latest)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("compareSemver(%q, %q) = %d, want %d", tc.current, tc.latest, got, tc.want)
			}
		})
	}
}

func TestDetectPackageManager(t *testing.T) {
	tests := []struct {
		path        string
		wantManager string
		wantSubstr  string
	}{
		{"/opt/homebrew/Cellar/pik/1.2.0/bin/pik", "homebrew", "brew upgrade pik"},
		{"/usr/local/Caskroom/pik/1.2.0/pik", "homebrew", "brew upgrade pik"},
		{"/home/linuxbrew/.linuxbrew/Homebrew/bin/pik", "homebrew", "brew upgrade pik"},
		{"/usr/bin/pik", "system", "pacman/yay"},
		{`C:\Users\mustafa\scoop\apps\pik\current\pik.exe`, "scoop", "scoop update pik"},
		{"/usr/local/bin/pik", "", ""},
		{"/home/mustafa/go/bin/pik", "", ""},
	}

	for _, tc := range tests {
		mgr, hint := detectPackageManager(tc.path)
		if mgr != tc.wantManager {
			t.Errorf("detectPackageManager(%q) manager = %q, want %q", tc.path, mgr, tc.wantManager)
		}
		if tc.wantSubstr != "" && !strings.Contains(hint, tc.wantSubstr) {
			t.Errorf("detectPackageManager(%q) hint = %q, want substring %q", tc.path, hint, tc.wantSubstr)
		}
	}
}

func buildTestTarGz(t *testing.T, binName string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	hdr := &tar.Header{
		Name: binName,
		Mode: 0o755,
		Size: int64(len(content)),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildTestZip(t *testing.T, binName string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(binName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestUpdateAtomicReplaceAndChecksumPass(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "pik")
	if err := os.WriteFile(binPath, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	newPayload := []byte("#!/bin/sh\necho new-binary-v1.10.0\n")
	archiveBytes := buildTestTarGz(t, "pik", newPayload)
	archiveName := "pik_v1.10.0_linux_amd64.tar.gz"
	checksumLine := fmt.Sprintf("%s  %s\n", sha256Hex(archiveBytes), archiveName)

	var gotAuth string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/mustafaGlobal/pik-mcp/releases/latest":
			gotAuth = r.Header.Get("Authorization")
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v1.10.0",
				HTMLURL: "https://github.com/mustafaGlobal/pik-mcp/releases/tag/v1.10.0",
				Assets: []githubAsset{
					{Name: archiveName, BrowserDownloadURL: srv.URL + "/download/" + archiveName},
					{Name: "checksums.txt", BrowserDownloadURL: srv.URL + "/download/checksums.txt"},
				},
			})
		case "/download/" + archiveName:
			_, _ = w.Write(archiveBytes)
		case "/download/checksums.txt":
			_, _ = w.Write([]byte(checksumLine))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	env := updateEnv{
		apiBaseURL:     srv.URL,
		repo:           defaultGitHubRepo,
		httpClient:     srv.Client(),
		currentVersion: func() string { return "v1.2.0" },
		executablePath: func() (string, error) { return binPath, nil },
		goos:           "linux",
		goarch:         "amd64",
		githubToken:    func() string { return "test-token" },
	}

	var out bytes.Buffer
	if err := runUpdate(context.Background(), UpdateCmd{}, env, &out); err != nil {
		t.Fatalf("runUpdate failed: %v", err)
	}

	if gotAuth != "Bearer test-token" {
		t.Errorf("Authorization header = %q, want Bearer test-token", gotAuth)
	}

	gotBytes, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotBytes, newPayload) {
		t.Fatalf("binary content = %q, want %q", gotBytes, newPayload)
	}
	info, err := os.Stat(binPath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("replaced binary is not executable: mode %v", info.Mode())
	}
}

func TestUpdateZipWindowsAtomicReplace(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "pik.exe")
	if err := os.WriteFile(binPath, []byte("old-exe"), 0o755); err != nil {
		t.Fatal(err)
	}

	newPayload := []byte("new-exe-v2.0.0")
	archiveBytes := buildTestZip(t, "pik.exe", newPayload)
	archiveName := "pik_v2.0.0_windows_amd64.zip"
	checksumLine := fmt.Sprintf("%s  %s\n", sha256Hex(archiveBytes), archiveName)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/mustafaGlobal/pik-mcp/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v2.0.0",
				HTMLURL: "https://github.com/mustafaGlobal/pik-mcp/releases/tag/v2.0.0",
				Assets: []githubAsset{
					{Name: archiveName, BrowserDownloadURL: srv.URL + "/download/" + archiveName},
					{Name: "checksums.txt", BrowserDownloadURL: srv.URL + "/download/checksums.txt"},
				},
			})
		case "/download/" + archiveName:
			_, _ = w.Write(archiveBytes)
		case "/download/checksums.txt":
			_, _ = w.Write([]byte(checksumLine))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	env := updateEnv{
		apiBaseURL:     srv.URL,
		repo:           defaultGitHubRepo,
		httpClient:     srv.Client(),
		currentVersion: func() string { return "dev" },
		executablePath: func() (string, error) { return binPath, nil },
		goos:           "windows",
		goarch:         "amd64",
		githubToken:    func() string { return "" },
	}

	var out bytes.Buffer
	if err := runUpdate(context.Background(), UpdateCmd{JSON: true}, env, &out); err != nil {
		t.Fatalf("runUpdate failed: %v", err)
	}

	var doc updateDocument
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out.String())
	}
	if !doc.Updated || doc.LatestVersion != "v2.0.0" {
		t.Fatalf("unexpected update doc: %+v", doc)
	}

	gotBytes, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotBytes, newPayload) {
		t.Fatalf("binary content = %q, want %q", gotBytes, newPayload)
	}
}

func TestUpdateChecksumMismatchAborts(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "pik")
	origPayload := []byte("original-binary")
	if err := os.WriteFile(binPath, origPayload, 0o755); err != nil {
		t.Fatal(err)
	}

	archiveBytes := buildTestTarGz(t, "pik", []byte("tampered-binary"))
	archiveName := "pik_v1.3.0_linux_amd64.tar.gz"
	badChecksum := strings.Repeat("0", 64) + "  " + archiveName + "\n"

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/mustafaGlobal/pik-mcp/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v1.3.0",
				Assets: []githubAsset{
					{Name: archiveName, BrowserDownloadURL: srv.URL + "/download/" + archiveName},
					{Name: "checksums.txt", BrowserDownloadURL: srv.URL + "/download/checksums.txt"},
				},
			})
		case "/download/" + archiveName:
			_, _ = w.Write(archiveBytes)
		case "/download/checksums.txt":
			_, _ = w.Write([]byte(badChecksum))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	env := updateEnv{
		apiBaseURL:     srv.URL,
		repo:           defaultGitHubRepo,
		httpClient:     srv.Client(),
		currentVersion: func() string { return "v1.2.0" },
		executablePath: func() (string, error) { return binPath, nil },
		goos:           "linux",
		goarch:         "amd64",
		githubToken:    func() string { return "" },
	}

	var out bytes.Buffer
	err := runUpdate(context.Background(), UpdateCmd{}, env, &out)
	if err == nil || !strings.Contains(err.Error(), "SHA-256 checksum mismatch") {
		t.Fatalf("expected checksum mismatch error, got: %v", err)
	}

	// Original binary must remain untouched.
	gotBytes, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotBytes, origPayload) {
		t.Fatalf("original binary was modified on checksum failure")
	}
}

func TestUpdateCheckOnlyAndPackageManagerSkip(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(githubRelease{
			TagName: "v1.5.0",
			HTMLURL: "https://github.com/mustafaGlobal/pik-mcp/releases/tag/v1.5.0",
		})
	}))
	defer srv.Close()

	t.Run("package manager skips network and prints hint", func(t *testing.T) {
		env := updateEnv{
			apiBaseURL:     srv.URL,
			repo:           defaultGitHubRepo,
			httpClient:     srv.Client(),
			currentVersion: func() string { return "v1.2.0" },
			executablePath: func() (string, error) { return "/opt/homebrew/Cellar/pik/1.2.0/bin/pik", nil },
			goos:           "darwin",
			goarch:         "arm64",
			githubToken:    func() string { return "" },
		}
		var out bytes.Buffer
		if err := runUpdate(context.Background(), UpdateCmd{}, env, &out); err != nil {
			t.Fatalf("runUpdate failed: %v", err)
		}
		if !strings.Contains(out.String(), "brew upgrade pik") {
			t.Fatalf("expected Homebrew hint, got %q", out.String())
		}
		if hits.Load() != 0 {
			t.Fatalf("expected 0 HTTP requests for package-manager skip, got %d", hits.Load())
		}
	})

	t.Run("check mode reports update without modifying binary", func(t *testing.T) {
		env := updateEnv{
			apiBaseURL:     srv.URL,
			repo:           defaultGitHubRepo,
			httpClient:     srv.Client(),
			currentVersion: func() string { return "v1.2.0" },
			executablePath: func() (string, error) { return "/usr/local/bin/pik", nil },
			goos:           "linux",
			goarch:         "amd64",
			githubToken:    func() string { return "" },
		}
		var out bytes.Buffer
		if err := runUpdate(context.Background(), UpdateCmd{Check: true, JSON: true}, env, &out); err != nil {
			t.Fatalf("runUpdate --check failed: %v", err)
		}
		var doc updateDocument
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		if !doc.UpdateAvailable || doc.Updated || doc.LatestVersion != "v1.5.0" {
			t.Fatalf("unexpected doc: %+v", doc)
		}
	})
}

func TestUpdateReadOnlyDirFailsEarly(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("chmod read-only dir test requires non-root Unix")
	}

	roDir := t.TempDir()
	binPath := filepath.Join(roDir, "pik")
	if err := os.WriteFile(binPath, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(roDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(roDir, 0o755) })

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	env := updateEnv{
		apiBaseURL:     srv.URL,
		repo:           defaultGitHubRepo,
		httpClient:     srv.Client(),
		currentVersion: func() string { return "v1.0.0" },
		executablePath: func() (string, error) { return binPath, nil },
		goos:           "linux",
		goarch:         "amd64",
		githubToken:    func() string { return "" },
	}

	var out bytes.Buffer
	err := runUpdate(context.Background(), UpdateCmd{}, env, &out)
	if err == nil || !strings.Contains(err.Error(), "permission denied writing to") {
		t.Fatalf("expected early permission denied error, got: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP requests on read-only target dir, got %d", hits.Load())
	}
}
