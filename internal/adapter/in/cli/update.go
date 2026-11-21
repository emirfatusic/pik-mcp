package cli

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/version"
)

const (
	defaultGitHubAPIBase = "https://api.github.com"
	defaultGitHubRepo    = "mustafaGlobal/pik-mcp"
	maxBinaryExtractSize = 256 << 20 // 256 MiB safety bound
)

// UpdateCmd checks GitHub Releases for a newer version of olx and optionally
// downloads, SHA-256 verifies, and atomically replaces the running binary.
type UpdateCmd struct {
	Check bool `name:"check" help:"Check whether a newer release is available without modifying the binary."`
	JSON  bool `name:"json" help:"Output update status as JSON."`
}

type updateDocument struct {
	SchemaVersion   int    `json:"schema_version"`
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version,omitempty"`
	UpdateAvailable bool   `json:"update_available"`
	Updated         bool   `json:"updated"`
	ReleaseURL      string `json:"release_url,omitempty"`
	ManagedBy       string `json:"managed_by,omitempty"`
	UpgradeHint     string `json:"upgrade_hint,omitempty"`
	BinaryPath      string `json:"binary_path,omitempty"`
}

type githubRelease struct {
	TagName string        `json:"tag_name"`
	HTMLURL string        `json:"html_url"`
	Assets  []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type updateEnv struct {
	apiBaseURL     string
	repo           string
	httpClient     *http.Client
	currentVersion func() string
	executablePath func() (string, error)
	goos           string
	goarch         string
	githubToken    func() string
}

func defaultUpdateEnv() updateEnv {
	return updateEnv{
		apiBaseURL: defaultGitHubAPIBase,
		repo:       defaultGitHubRepo,
		httpClient: &http.Client{Timeout: 60 * time.Second},
		currentVersion: func() string {
			v, _, _ := version.Info()
			return v
		},
		executablePath: os.Executable,
		goos:           runtime.GOOS,
		goarch:         runtime.GOARCH,
		githubToken: func() string {
			if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
				return tok
			}
			return strings.TrimSpace(os.Getenv("GH_TOKEN"))
		},
	}
}

func (c *UpdateCmd) Run(ctx context.Context, out io.Writer) error {
	return runUpdate(ctx, *c, defaultUpdateEnv(), out)
}

func runUpdate(ctx context.Context, cfg UpdateCmd, env updateEnv, out io.Writer) error {
	current := env.currentVersion()

	execPath, execErr := env.executablePath()
	resolvedPath := execPath
	if execErr == nil && execPath != "" {
		if rp, err := filepath.EvalSymlinks(execPath); err == nil {
			resolvedPath = rp
		}
	}

	// 1. Detect package-manager ownership before doing any network or disk work.
	manager, hint := detectPackageManager(execPath)
	if manager == "" && resolvedPath != execPath {
		manager, hint = detectPackageManager(resolvedPath)
	}
	if manager != "" && !cfg.Check {
		doc := updateDocument{
			SchemaVersion:  1,
			CurrentVersion: current,
			ManagedBy:      manager,
			UpgradeHint:    hint,
			BinaryPath:     resolvedPath,
		}
		if cfg.JSON {
			return writeUpdateJSON(out, doc)
		}
		_, err := fmt.Fprintln(out, hint)
		return err
	}

	// 2. When replacing the binary, verify target directory writability early
	// before downloading release archives.
	if !cfg.Check {
		if execErr != nil || resolvedPath == "" {
			return fmt.Errorf("cannot determine current executable path: %w", execErr)
		}
		if err := checkWritableDir(resolvedPath); err != nil {
			return err
		}
	}

	// 3. Query GitHub Releases API for the latest release.
	rel, err := fetchLatestRelease(ctx, env)
	if err != nil {
		return err
	}

	// 4. Compare semver.
	cmp, err := compareSemver(current, rel.TagName)
	if err != nil {
		return err
	}
	updateAvailable := cmp < 0

	doc := updateDocument{
		SchemaVersion:   1,
		CurrentVersion:  current,
		LatestVersion:   rel.TagName,
		UpdateAvailable: updateAvailable,
		ReleaseURL:      rel.HTMLURL,
		ManagedBy:       manager,
		UpgradeHint:     hint,
		BinaryPath:      resolvedPath,
	}

	if !updateAvailable || cfg.Check {
		if cfg.JSON {
			return writeUpdateJSON(out, doc)
		}
		if !updateAvailable {
			_, err := fmt.Fprintf(out, "olx %s is already up to date (latest: %s).\n", current, rel.TagName)
			return err
		}
		if hint != "" {
			_, err := fmt.Fprintf(out, "Update available: %s -> %s (%s)\n%s\n", current, rel.TagName, rel.HTMLURL, hint)
			return err
		}
		_, err := fmt.Fprintf(out, "Update available: %s -> %s (%s)\nRun `pik update` to install.\n", current, rel.TagName, rel.HTMLURL)
		return err
	}

	// 5. Locate matching release archive and checksums.txt.
	archiveAsset, checksumAsset, err := selectReleaseAssets(rel, env.goos, env.goarch)
	if err != nil {
		return err
	}

	// 6. Download into a temp directory on the same filesystem as the target binary.
	tmpDir, err := os.MkdirTemp(filepath.Dir(resolvedPath), ".olx-update-*")
	if err != nil {
		return fmt.Errorf("permission denied writing to %s: %w", resolvedPath, err)
	}
	defer os.RemoveAll(tmpDir)

	checksumPath := filepath.Join(tmpDir, "checksums.txt")
	if err := downloadFile(ctx, env, checksumAsset.BrowserDownloadURL, checksumPath); err != nil {
		return fmt.Errorf("download checksums.txt: %w", err)
	}
	checksumData, err := os.ReadFile(checksumPath)
	if err != nil {
		return fmt.Errorf("read checksums.txt: %w", err)
	}

	archivePath := filepath.Join(tmpDir, archiveAsset.Name)
	if err := downloadFile(ctx, env, archiveAsset.BrowserDownloadURL, archivePath); err != nil {
		return fmt.Errorf("download %s: %w", archiveAsset.Name, err)
	}

	// 7. Mandatory SHA-256 verification before extracting anything.
	if err := verifyArchiveChecksum(archivePath, archiveAsset.Name, checksumData); err != nil {
		return err
	}

	// 8. Extract binary, set executable permissions, and atomically swap.
	binName := "pik"
	if env.goos == "windows" {
		binName = "pik.exe"
	}
	extractedPath := filepath.Join(tmpDir, binName)
	if err := extractBinary(archivePath, binName, extractedPath); err != nil {
		return fmt.Errorf("extract %s from %s: %w", binName, archiveAsset.Name, err)
	}
	if err := os.Chmod(extractedPath, 0o755); err != nil {
		return fmt.Errorf("chmod extracted binary: %w", err)
	}

	if err := atomicReplace(extractedPath, resolvedPath, env.goos); err != nil {
		return fmt.Errorf("replace binary %s: %w", resolvedPath, err)
	}

	doc.Updated = true
	if cfg.JSON {
		return writeUpdateJSON(out, doc)
	}
	_, err = fmt.Fprintf(out, "Updated olx from %s to %s (%s).\n", current, rel.TagName, resolvedPath)
	return err
}

func writeUpdateJSON(out io.Writer, doc updateDocument) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

// detectPackageManager inspects the executable path to determine whether olx
// was installed by Homebrew, Scoop, or a system package manager (AUR/pacman).
func detectPackageManager(execPath string) (manager, hint string) {
	if execPath == "" {
		return "", ""
	}
	norm := strings.ReplaceAll(execPath, "\\", "/")
	lower := strings.ToLower(norm)

	if strings.Contains(lower, "/cellar/") || strings.Contains(lower, "/caskroom/") || strings.Contains(lower, "/homebrew/") {
		return "homebrew", "Installed via Homebrew; run: brew upgrade olx"
	}
	if strings.Contains(lower, "/scoop/apps/") {
		return "scoop", "Installed via Scoop; run: scoop update olx"
	}
	if norm == "/usr/bin/pik" {
		return "system", "Installed via system package manager; upgrade with pacman/yay"
	}
	return "", ""
}

func checkWritableDir(targetPath string) error {
	dir := filepath.Dir(targetPath)
	f, err := os.CreateTemp(dir, ".olx-update-probe-*")
	if err != nil {
		return fmt.Errorf("permission denied writing to %s: %w", targetPath, err)
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

type semver struct {
	major int
	minor int
	patch int
	pre   string
}

func parseSemver(raw string) (semver, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if s == "" {
		return semver{}, false
	}
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	pat, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || maj < 0 || min < 0 || pat < 0 {
		return semver{}, false
	}
	return semver{major: maj, minor: min, patch: pat, pre: pre}, true
}

// compareSemver returns -1 if current < latest, 0 if equal, and +1 if current > latest.
// Development or non-semver current builds (e.g. "dev") are treated as older than any valid release.
func compareSemver(current, latest string) (int, error) {
	l, ok := parseSemver(latest)
	if !ok {
		return 0, fmt.Errorf("invalid latest release version %q", latest)
	}
	c, ok := parseSemver(current)
	if !ok {
		return -1, nil
	}
	if c.major != l.major {
		if c.major < l.major {
			return -1, nil
		}
		return 1, nil
	}
	if c.minor != l.minor {
		if c.minor < l.minor {
			return -1, nil
		}
		return 1, nil
	}
	if c.patch != l.patch {
		if c.patch < l.patch {
			return -1, nil
		}
		return 1, nil
	}
	// Release without prerelease suffix is newer than one with a prerelease suffix.
	if c.pre == l.pre {
		return 0, nil
	}
	if c.pre == "" {
		return 1, nil
	}
	if l.pre == "" {
		return -1, nil
	}
	if c.pre < l.pre {
		return -1, nil
	}
	return 1, nil
}

func fetchLatestRelease(ctx context.Context, env updateEnv) (githubRelease, error) {
	url := strings.TrimRight(env.apiBaseURL, "/") + "/repos/" + env.repo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return githubRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "pik-mcp/"+env.currentVersion())
	if tok := env.githubToken(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	resp, err := env.httpClient.Do(req)
	if err != nil {
		return githubRelease{}, fmt.Errorf("fetch latest release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return githubRelease{}, fmt.Errorf("GitHub API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return githubRelease{}, fmt.Errorf("decode GitHub release response: %w", err)
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return githubRelease{}, errors.New("GitHub release response missing tag_name")
	}
	return rel, nil
}

func selectReleaseAssets(rel githubRelease, goos, goarch string) (archive githubAsset, checksum githubAsset, err error) {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	tag := rel.TagName
	verNoV := strings.TrimPrefix(tag, "v")
	wantNames := map[string]bool{
		fmt.Sprintf("pik_%s_%s_%s%s", tag, goos, goarch, ext):    true,
		fmt.Sprintf("pik_%s_%s_%s%s", verNoV, goos, goarch, ext): true,
	}

	var foundArchive, foundChecksum bool
	for _, a := range rel.Assets {
		if wantNames[a.Name] {
			archive = a
			foundArchive = true
		}
		if a.Name == "checksums.txt" {
			checksum = a
			foundChecksum = true
		}
	}
	if !foundArchive {
		return githubAsset{}, githubAsset{}, fmt.Errorf("release %s does not contain an archive for %s/%s", rel.TagName, goos, goarch)
	}
	if !foundChecksum {
		return githubAsset{}, githubAsset{}, fmt.Errorf("release %s is missing checksums.txt; refusing unverified update", rel.TagName)
	}
	return archive, checksum, nil
}

func downloadFile(ctx context.Context, env updateEnv, rawURL, destPath string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "pik-mcp/"+env.currentVersion())
	if tok := env.githubToken(); tok != "" && strings.HasPrefix(rawURL, env.apiBaseURL) {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	resp, err := env.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d downloading %s", resp.StatusCode, rawURL)
	}

	f, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer f.Close()

	if _, err := io.Copy(f, resp.Body); err != nil {
		return err
	}
	return f.Close()
}

func verifyArchiveChecksum(archivePath, assetName string, checksumData []byte) error {
	expected := ""
	for _, line := range strings.Split(string(checksumData), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		sum := fields[0]
		name := strings.TrimPrefix(fields[1], "*")
		name = strings.TrimPrefix(name, "./")
		if name == assetName {
			expected = sum
			break
		}
	}
	if expected == "" {
		return fmt.Errorf("checksums.txt does not contain an entry for %s", assetName)
	}

	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actual, expected) {
		return fmt.Errorf("SHA-256 checksum mismatch for %s: got %s, want %s", assetName, actual, expected)
	}
	return nil
}

func extractBinary(archivePath, binName, destPath string) error {
	if strings.HasSuffix(archivePath, ".zip") {
		return extractBinaryFromZip(archivePath, binName, destPath)
	}
	return extractBinaryFromTarGz(archivePath, binName, destPath)
}

func extractBinaryFromTarGz(archivePath, binName, destPath string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if filepath.Base(hdr.Name) != binName {
			continue
		}
		return writeLimitedFile(destPath, tr)
	}
	return fmt.Errorf("binary %q not found in archive", binName)
}

func extractBinaryFromZip(archivePath, binName, destPath string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()

	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		if filepath.Base(zf.Name) != binName {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		err = writeLimitedFile(destPath, rc)
		_ = rc.Close()
		return err
	}
	return fmt.Errorf("binary %q not found in zip archive", binName)
}

func writeLimitedFile(destPath string, r io.Reader) error {
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	defer out.Close()

	n, err := io.Copy(out, io.LimitReader(r, maxBinaryExtractSize+1))
	if err != nil {
		return err
	}
	if n > maxBinaryExtractSize {
		return fmt.Errorf("extracted binary exceeds maximum allowed size (%d bytes)", maxBinaryExtractSize)
	}
	return out.Close()
}

func atomicReplace(newBinPath, targetPath, goos string) error {
	if goos == "windows" {
		backupPath := targetPath + ".old"
		_ = os.Remove(backupPath)
		if err := os.Rename(targetPath, backupPath); err != nil {
			return err
		}
		if err := os.Rename(newBinPath, targetPath); err != nil {
			_ = os.Rename(backupPath, targetPath)
			return err
		}
		return nil
	}
	return os.Rename(newBinPath, targetPath)
}
