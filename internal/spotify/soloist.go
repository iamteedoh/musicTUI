// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: Spotify Soloist binary manager
// ## Date Created: 2026-12-14
// ## Description: Manage, download, inspect, and pair the official optional Spotify Soloist playback binary.

package spotify

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	SoloistDefaultDeviceName = "musicTUI"
	SoloistDefaultQuality    = "lossless"
	SoloistExitExpired       = 10
	SoloistBuildLifetime     = 90 * 24 * time.Hour
	SoloistExpiryWarnWindow  = 7 * 24 * time.Hour
	SoloistDashboardURL      = "https://developer.spotify.com/dashboard/soloist"

	soloistDefaultBaseURL  = "https://soloist-builds.spotifycdn.com"
	soloistMaxArchiveBytes = 256 << 20
	soloistMaxBinaryBytes  = 256 << 20
	soloistCacheSizeMB     = 512
)

var (
	ErrSoloistNotInstalled        = errors.New("Spotify Soloist binary not found; run 'musicTUI --soloist-install'")
	ErrSoloistExpired             = errors.New("Spotify Soloist build expired (90-day limit); run 'musicTUI --soloist-install' to update")
	ErrSoloistNoAPIKey            = errors.New("Spotify Soloist API key missing; set soloist_api_key in [spotify] or SOLOIST_API_KEY env var (" + SoloistDashboardURL + ")")
	ErrSoloistNotPaired           = errors.New("Spotify Soloist is not paired yet; run 'musicTUI --soloist-pair' and select this device in Spotify")
	ErrSoloistUnsupportedPlatform = errors.New("Spotify does not publish a Soloist build for this OS/architecture")
	ErrSoloistBusy                = errors.New("another Soloist process is already using musicTUI's Soloist data directory")
)

var (
	soloistDownloadBaseURL = soloistDefaultBaseURL
	soloistEpochRe         = regexp.MustCompile(`\b(1[7-9]\d{8}|2\d{9})\b`)
	soloistDateRe          = regexp.MustCompile(`\b(20\d{2}-\d{2}-\d{2})\b`)
)

// SoloistOptions configures the optional Spotify Soloist backend.
type SoloistOptions struct {
	APIKey     string
	BinaryPath string
	DeviceName string
	Quality    string
	NoCapture  bool
	DataDir    string
	CacheDir   string
}

// SoloistBuildInfo describes build age and 90-day expiry from `soloist --version`.
type SoloistBuildInfo struct {
	Raw          string
	BuildTime    time.Time
	ExpiresAt    time.Time
	Expired      bool
	ExpiringSoon bool
	DaysLeft     int
}

// SoloistStatusInfo summarizes Soloist readiness without exposing secrets.
type SoloistStatusInfo struct {
	SupportedPlatform bool
	BinaryPath        string
	BinaryErr         error
	BuildInfo         SoloistBuildInfo
	APIKeySource      string
	DataDir           string
	Paired            bool
	DeviceName        string
	Quality           string
	AudioMode         string // "pipewire-capture" or "direct"
}

// ResolveSoloistAPIKey returns the API key from config or SOLOIST_API_KEY.
func ResolveSoloistAPIKey(cfgKey string) (key, source string) {
	if k := strings.TrimSpace(cfgKey); k != "" {
		return k, "config"
	}
	if k := strings.TrimSpace(os.Getenv("SOLOIST_API_KEY")); k != "" {
		return k, "SOLOIST_API_KEY"
	}
	return "", ""
}

// NormalizeSoloistQuality returns a valid quality tier (default "lossless").
func NormalizeSoloistQuality(q string) string {
	switch strings.ToLower(strings.TrimSpace(q)) {
	case "low":
		return "low"
	case "normal":
		return "normal"
	case "high":
		return "high"
	case "very_high", "veryhigh":
		return "very_high"
	default:
		return SoloistDefaultQuality
	}
}

// SoloistDownloadArchive returns the official Spotify archive and executable
// name for goos/goarch.
func SoloistDownloadArchive(goos, goarch string) (archiveName, binaryName string, ok bool) {
	switch goos {
	case "linux":
		switch goarch {
		case "amd64":
			return "soloist_release_x86_64.tar.gz", "soloist", true
		case "arm64":
			return "soloist_release_arm64.tar.gz", "soloist", true
		case "arm":
			return "soloist_release_arm32.tar.gz", "soloist", true
		}
	case "darwin":
		if goarch == "arm64" {
			return "soloist_release_osx_arm64.tar.gz", "soloist", true
		}
	case "windows":
		if goarch == "amd64" {
			return "soloist_release_windows_x86_64.zip", "soloist.exe", true
		}
	}
	return "", "", false
}

// SoloistDownloadURL returns the official Spotify CDN download URL for this host.
func SoloistDownloadURL() (string, error) {
	archive, _, ok := SoloistDownloadArchive(runtime.GOOS, runtime.GOARCH)
	if !ok {
		return "", fmt.Errorf("%w (%s/%s)", ErrSoloistUnsupportedPlatform, runtime.GOOS, runtime.GOARCH)
	}
	return strings.TrimRight(soloistDownloadBaseURL, "/") + "/" + archive, nil
}

// SoloistBaseDir returns the per-user data directory for musicTUI's Soloist files.
func SoloistBaseDir() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "musicTUI", "soloist"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "musicTUI", "soloist"), nil
}

func SoloistManagedBinaryPath() (string, error) {
	base, err := SoloistBaseDir()
	if err != nil {
		return "", err
	}
	name := "soloist"
	if runtime.GOOS == "windows" {
		name = "soloist.exe"
	}
	return filepath.Join(base, name), nil
}

func SoloistDataDir() (string, error) {
	base, err := SoloistBaseDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "data"), nil
}

func SoloistCacheDir() (string, error) {
	base, err := SoloistBaseDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "cache"), nil
}

// ResolveSoloistBinary finds soloist in order: configuredPath, managed path, PATH.
func ResolveSoloistBinary(configuredPath string) (string, error) {
	if p := strings.TrimSpace(configuredPath); p != "" {
		if strings.HasPrefix(p, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				p = filepath.Join(home, p[2:])
			}
		}
		resolved, err := exec.LookPath(p)
		if err != nil {
			return "", fmt.Errorf("configured soloist_path %q is not executable: %w", configuredPath, err)
		}
		return resolved, nil
	}
	if managed, err := SoloistManagedBinaryPath(); err == nil {
		if info, statErr := os.Stat(managed); statErr == nil && !info.IsDir() {
			return managed, nil
		}
	}
	if found, err := exec.LookPath("soloist"); err == nil {
		return found, nil
	}
	return "", ErrSoloistNotInstalled
}

// InstallSoloist downloads and atomically installs the official Spotify Soloist binary.
func InstallSoloist(ctx context.Context, onProgress func(downloaded, total int64)) (string, error) {
	archiveName, binaryName, ok := SoloistDownloadArchive(runtime.GOOS, runtime.GOARCH)
	if !ok {
		return "", fmt.Errorf("%w (%s/%s)", ErrSoloistUnsupportedPlatform, runtime.GOOS, runtime.GOARCH)
	}
	dlURL := strings.TrimRight(soloistDownloadBaseURL, "/") + "/" + archiveName
	destPath, err := SoloistManagedBinaryPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return "", err
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download Soloist: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download Soloist: HTTP %s", resp.Status)
	}

	tmp, err := os.CreateTemp(filepath.Dir(destPath), ".soloist-archive-*")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	var reader io.Reader = io.LimitReader(resp.Body, soloistMaxArchiveBytes+1)
	if onProgress != nil {
		reader = &soloistProgressReader{r: reader, total: resp.ContentLength, onProgress: onProgress}
	}
	written, copyErr := io.Copy(tmp, reader)
	closeErr := tmp.Close()
	if copyErr != nil {
		return "", fmt.Errorf("download Soloist archive: %w", copyErr)
	}
	if closeErr != nil {
		return "", closeErr
	}
	if written > soloistMaxArchiveBytes {
		return "", errors.New("Soloist archive exceeds 256 MiB safety limit")
	}

	var binData []byte
	switch {
	case strings.HasSuffix(archiveName, ".tar.gz"):
		binData, err = extractTarGzBinary(tmpPath, binaryName)
	case strings.HasSuffix(archiveName, ".zip"):
		binData, err = extractZipBinary(tmpPath, binaryName)
	default:
		return "", fmt.Errorf("unsupported archive format %q", archiveName)
	}
	if err != nil {
		return "", fmt.Errorf("extract Soloist binary: %w", err)
	}

	binTmp, err := os.CreateTemp(filepath.Dir(destPath), ".soloist-bin-*")
	if err != nil {
		return "", err
	}
	binTmpPath := binTmp.Name()
	if _, err := binTmp.Write(binData); err != nil {
		binTmp.Close()
		os.Remove(binTmpPath)
		return "", err
	}
	if err := binTmp.Close(); err != nil {
		os.Remove(binTmpPath)
		return "", err
	}
	if err := os.Chmod(binTmpPath, 0o755); err != nil {
		os.Remove(binTmpPath)
		return "", err
	}
	if err := os.Rename(binTmpPath, destPath); err != nil {
		os.Remove(binTmpPath)
		return "", err
	}
	return destPath, nil
}

type soloistProgressReader struct {
	r          io.Reader
	read       int64
	total      int64
	onProgress func(downloaded, total int64)
}

func (p *soloistProgressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.read += int64(n)
		p.onProgress(p.read, p.total)
	}
	return n, err
}

func extractTarGzBinary(archivePath, binaryName string) ([]byte, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg || filepath.Base(hdr.Name) != binaryName {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, soloistMaxBinaryBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > soloistMaxBinaryBytes {
			return nil, errors.New("Soloist binary exceeds safety size limit")
		}
		return data, nil
	}
	return nil, fmt.Errorf("%s not found in archive", binaryName)
}

func extractZipBinary(archivePath, binaryName string) ([]byte, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.EqualFold(filepath.Base(f.Name), binaryName) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(rc, soloistMaxBinaryBytes+1))
		rc.Close()
		if err != nil {
			return nil, err
		}
		if len(data) > soloistMaxBinaryBytes {
			return nil, errors.New("Soloist binary exceeds safety size limit")
		}
		return data, nil
	}
	return nil, fmt.Errorf("%s not found in archive", binaryName)
}

// ParseSoloistVersionOutput parses `soloist --version` into build/expiry metadata.
func ParseSoloistVersionOutput(raw string, now time.Time) SoloistBuildInfo {
	info := SoloistBuildInfo{Raw: strings.TrimSpace(raw)}
	if m := soloistEpochRe.FindStringSubmatch(info.Raw); m != nil {
		if secs, err := strconv.ParseInt(m[1], 10, 64); err == nil {
			if t := time.Unix(secs, 0).UTC(); t.Year() >= 2025 && t.Year() <= 2100 {
				info.BuildTime = t
			}
		}
	}
	if info.BuildTime.IsZero() {
		if m := soloistDateRe.FindStringSubmatch(info.Raw); m != nil {
			if t, err := time.Parse("2006-01-02", m[1]); err == nil {
				info.BuildTime = t.UTC()
			}
		}
	}
	if !info.BuildTime.IsZero() {
		info.ExpiresAt = info.BuildTime.Add(SoloistBuildLifetime)
		rem := info.ExpiresAt.Sub(now)
		if rem <= 0 {
			info.Expired = true
		} else {
			info.DaysLeft = int(rem / (24 * time.Hour))
			info.ExpiringSoon = rem <= SoloistExpiryWarnWindow
		}
	}
	return info
}

// CheckSoloistVersion inspects the installed binary's version and 90-day lifetime.
func CheckSoloistVersion(ctx context.Context, binPath string) (SoloistBuildInfo, error) {
	vctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(vctx, binPath, "--version").CombinedOutput()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == SoloistExitExpired {
			return SoloistBuildInfo{Raw: strings.TrimSpace(string(out)), Expired: true}, ErrSoloistExpired
		}
		return SoloistBuildInfo{}, fmt.Errorf("run soloist --version: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	info := ParseSoloistVersionOutput(string(out), time.Now())
	if info.Expired {
		return info, ErrSoloistExpired
	}
	return info, nil
}

// HasSoloistSession reports whether dataDir holds stored Spotify Connect pairing data.
func HasSoloistSession(dataDir string) bool {
	if dataDir == "" {
		return false
	}
	if entries, err := os.ReadDir(filepath.Join(dataDir, "settings", "Users")); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				return true
			}
		}
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		switch e.Name() {
		case "soloist.pid", "ws.addr", "ws.port", "settings":
			continue
		default:
			if !strings.HasPrefix(e.Name(), ".") {
				return true
			}
		}
	}
	return false
}

// WriteSoloistAudioPrefs configures the requested quality tier (default lossless = 5).
func WriteSoloistAudioPrefs(dataDir, quality string) error {
	val := 5 // lossless
	switch NormalizeSoloistQuality(quality) {
	case "low":
		val = 1
	case "normal":
		val = 2
	case "high":
		val = 3
	case "very_high":
		val = 4
	}
	settingsDir := filepath.Join(dataDir, "settings")
	if err := os.MkdirAll(settingsDir, 0o700); err != nil {
		return err
	}
	prefsPath := filepath.Join(settingsDir, "prefs")
	existing, _ := os.ReadFile(prefsPath)
	lines := strings.Split(string(existing), "\n")
	wantLine := fmt.Sprintf("audio.play_bitrate_enumeration=%d", val)
	found := false
	out := make([]string, 0, len(lines)+1)
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "audio.play_bitrate_enumeration=") {
			out = append(out, wantLine)
			found = true
		} else if l != "" {
			out = append(out, l)
		}
	}
	if !found {
		out = append(out, wantLine)
	}
	return os.WriteFile(prefsPath, []byte(strings.Join(out, "\n")+"\n"), 0o600)
}

// SoloistStatus inspects Soloist setup readiness on this host.
func SoloistStatus(ctx context.Context, opts SoloistOptions) SoloistStatusInfo {
	_, _, supported := SoloistDownloadArchive(runtime.GOOS, runtime.GOARCH)
	device := strings.TrimSpace(opts.DeviceName)
	if device == "" {
		device = SoloistDefaultDeviceName
	}
	dataDir := opts.DataDir
	if dataDir == "" {
		dataDir, _ = SoloistDataDir()
	}
	_, keySrc := ResolveSoloistAPIKey(opts.APIKey)
	audioMode := "direct"
	if !opts.NoCapture && CanPipeWireCapture() {
		audioMode = "pipewire-capture"
	}
	status := SoloistStatusInfo{
		SupportedPlatform: supported,
		APIKeySource:      keySrc,
		DataDir:           dataDir,
		Paired:            HasSoloistSession(dataDir),
		DeviceName:        device,
		Quality:           NormalizeSoloistQuality(opts.Quality),
		AudioMode:         audioMode,
	}
	binPath, err := ResolveSoloistBinary(opts.BinaryPath)
	status.BinaryPath = binPath
	status.BinaryErr = err
	if err == nil {
		if info, vErr := CheckSoloistVersion(ctx, binPath); vErr == nil || errors.Is(vErr, ErrSoloistExpired) {
			status.BuildInfo = info
		}
	}
	return status
}
