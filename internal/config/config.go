package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

type SpotifyConfig struct {
	ClientID         string `toml:"client_id"`
	Backend          string `toml:"backend,omitempty"`            // "" / "librespot" (default) or "soloist"
	SoloistAPIKey    string `toml:"soloist_api_key,omitempty"`    // optional; falls back to SOLOIST_API_KEY env var
	SoloistPath      string `toml:"soloist_path,omitempty"`       // optional custom path to official soloist binary
	SoloistDevice    string `toml:"soloist_device,omitempty"`     // Spotify Connect device name (default "musicTUI")
	SoloistQuality   string `toml:"soloist_quality,omitempty"`    // "lossless" (default), "very_high", "high", "normal", "low"
	SoloistNoCapture bool   `toml:"soloist_no_capture,omitempty"` // disable Linux PipeWire PCM capture (use direct output)
}

// CookiesBrowserChoices lists the opt-in browser sources supported by yt-dlp
// --cookies-from-browser. Empty string means off (default, anonymous public streams).
var CookiesBrowserChoices = []string{"", "firefox", "chrome", "chromium", "brave", "edge", "vivaldi", "opera", "safari"}

// NormalizeCookiesBrowser trims and validates an optional yt-dlp browser cookie
// specifier (e.g. "firefox", "chrome", or "firefox:default"). Unsafe values
// (leading '-', control chars, null bytes, or unsupported browser names) return "".
func NormalizeCookiesBrowser(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 128 || strings.HasPrefix(s, "-") {
		return ""
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	browser, profile, hasProfile := strings.Cut(s, ":")
	browser = strings.ToLower(strings.TrimSpace(browser))
	valid := false
	for _, b := range CookiesBrowserChoices[1:] {
		if browser == b {
			valid = true
			break
		}
	}
	if !valid && browser != "whale" {
		return ""
	}
	if !hasProfile {
		return browser
	}
	profile = strings.TrimSpace(profile)
	if profile == "" {
		return browser
	}
	return browser + ":" + profile
}

// ImportConfig holds user-supplied OAuth client credentials for the
// embedded library-import feature. No hosted service; the binary
// runs OAuth loopback flows against Google Cloud and Spotify using
// these creds directly.
//
// SpotifyClientID is optional: if empty, we reuse SpotifyConfig.ClientID
// (the playback app). Setting it means the user created a dedicated
// Spotify dev app for imports; recommended for heavy use because
// Spotify rate-limits per app, and a burst of imports can otherwise
// throttle playback for hours. The wizard walks users through the
// trade-off.
type ImportConfig struct {
	GoogleClientID      string `toml:"google_client_id"`
	GoogleClientSecret  string `toml:"google_client_secret"`
	SpotifyClientID     string `toml:"spotify_client_id,omitempty"`
	SpotifyClientSecret string `toml:"spotify_client_secret"`
}

// SpotifyImportClientID returns the effective client_id to use for
// the import flow: the dedicated one from ImportConfig if set,
// otherwise the playback app's.
func (c Config) SpotifyImportClientID() string {
	if c.Import.SpotifyClientID != "" {
		return c.Import.SpotifyClientID
	}
	return c.Spotify.ClientID
}

// Version is the config schema version this build writes. Bump it when an
// older build's stored value has to be interpreted differently, and add the
// step to migrate().
//
//	1: the theme picker and auto-detection (MUS-32).
const Version = 1

type Config struct {
	Equalizer          Gains         `toml:"equalizer"`
	Bypass             bool          `toml:"equalizer_bypass"`
	Version            int           `toml:"config_version"`
	Theme              string        `toml:"theme"`
	VisualizerScene    string        `toml:"visualizer_scene,omitempty"`
	VisualizerResponse string        `toml:"visualizer_response,omitempty"`
	NoVolumeReactive   bool          `toml:"no_volume_reactive,omitempty"`
	VisualIntensity    int           `toml:"visual_intensity"`
	HideTelemetry      bool          `toml:"hide_telemetry"`
	ShowEQ             bool          `toml:"show_eq,omitempty"`
	HideSidePanel      bool          `toml:"hide_side_panel,omitempty"`
	HideSidebar        bool          `toml:"hide_sidebar,omitempty"`
	HiddenSources      string        `toml:"hidden_sources,omitempty"`
	YTDLPCookiesFrom   string        `toml:"yt_dlp_cookies_from,omitempty"`
	TickRateMs         int           `toml:"tick_rate_ms"`
	FrameRate          int           `toml:"frame_rate"`
	Volume             int           `toml:"volume"`
	LyricLines         int64         `toml:"lyrics_line_offset"`
	LyricOffset        int64         `toml:"lyrics_offset_ms"`
	CheckDuplicates    bool          `toml:"check_duplicates"`
	NoAutoEnrichPlex   bool          `toml:"no_auto_enrich_plex,omitempty"`
	Spotify            SpotifyConfig `toml:"spotify"`
	Import             ImportConfig  `toml:"import"`
}

func (c Config) VolumeReactiveEnabled() bool { return !c.NoVolumeReactive }

func (c Config) VisualIntensityPct() int {
	if c.Version == 0 && c.VisualIntensity == 0 {
		return 100
	}
	return min(200, max(0, c.VisualIntensity))
}

func (c Config) TelemetryEnabled() bool { return !c.HideTelemetry }

func (c Config) AutoEnrichPlexEnabled() bool { return !c.NoAutoEnrichPlex }

func (c Config) HiddenSourceList() []string {
	if strings.TrimSpace(c.HiddenSources) == "" {
		return nil
	}
	var out []string
	for _, s := range strings.Split(c.HiddenSources, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (c Config) IsSourceHidden(id string) bool {
	for _, s := range c.HiddenSourceList() {
		if s == id {
			return true
		}
	}
	return false
}

func (c *Config) ToggleSource(id string) bool {
	list := c.HiddenSourceList()
	for i, s := range list {
		if s == id {
			list = append(list[:i], list[i+1:]...)
			c.HiddenSources = strings.Join(list, ",")
			return true // now visible
		}
	}
	list = append(list, id)
	c.HiddenSources = strings.Join(list, ",")
	return false // now hidden
}

func (c *Config) ShowAllSources() {
	c.HiddenSources = ""
}

func Default() Config {
	return Config{
		Version: Version,
		// "auto" matches the palette to the terminal's own background;
		// dark-only theming made the app illegible on light terminals
		// (MUS-32). An explicit theme name in config.toml still wins.
		Theme:           "auto",
		VisualIntensity: 100,
		HideTelemetry:   false,
		TickRateMs:      33,
		FrameRate:       60,
		Volume:          75,
		// Off by default. The "cleanup" it offers unfollows playlists
		// (Spotify's only "delete" operation), which for playlists the
		// user owns results in them disappearing from /me/playlists
		// without any real way to recover via the public API. Users who
		// want this can opt-in via Settings.
		CheckDuplicates: false,
	}
}

// DirEnvVar overrides the config location from the environment, mirroring
// MUSICTUI_ARTWORK. The --config-dir flag takes precedence over it.
const DirEnvVar = "MUSICTUI_CONFIG_DIR"

// dirOverride is set by SetDir. Empty means "use the OS default".
var dirOverride string

// SetDir redirects every config path (config.toml, credentials.json and the
// import token store) at dir. Pass "" to restore the OS default.
//
// This exists so a throwaway profile can be pointed at a temp directory: the
// first-run onboarding wizard only opens when no client_id is configured, so
// exercising it otherwise means moving the real config out of the way by hand.
// Call before Load().
func SetDir(dir string) { dirOverride = dir }

func ConfigDir() (string, error) {
	if dirOverride != "" {
		return dirOverride, nil
	}
	if env := os.Getenv(DirEnvVar); env != "" {
		return env, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "musicTUI"), nil
}

func ConfigPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

func CredentialsPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "credentials.json"), nil
}

func Load() Config {
	cfg := Default()
	path, err := ConfigPath()
	if err != nil {
		return cfg
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	// Read the version the FILE declares, not the default's; an absent
	// config_version means the file predates versioning and needs migrating.
	cfg.Version = 0
	cfg.VisualIntensity = -1
	_ = toml.Unmarshal(data, &cfg)
	cfg = migrate(cfg)
	for i, v := range cfg.Equalizer {
		cfg.Equalizer[i] = min(12, max(-12, v))
	}
	cfg.LyricLines = max(-3, min(3, cfg.LyricLines))
	cfg.LyricOffset = max(-30000, min(30000, cfg.LyricOffset))

	// A config written before the theme key existed (or with it blanked)
	// gets auto-detection, same as a fresh install.
	if cfg.Theme == "" {
		cfg.Theme = "auto"
	}
	if cfg.FrameRate <= 0 {
		cfg.FrameRate = 60
	}
	if cfg.TickRateMs <= 0 {
		cfg.TickRateMs = 33
	}
	if cfg.Volume < 0 || cfg.Volume > 100 {
		cfg.Volume = 75
	}
	if cfg.VisualIntensity < 0 || cfg.VisualIntensity > 200 {
		cfg.VisualIntensity = 100
	}
	return cfg
}

// migrate brings a config written by an older build up to Version.
func migrate(cfg Config) Config {
	// v0 → v1: before the theme picker (MUS-32) nothing in the app could
	// change the theme, so a stored "nord" is the old *default* rather than a
	// decision: and Save() wrote it into every config.toml that has ever
	// existed. Honoring it as an explicit choice would pin every current user
	// to a dark palette and mean auto-detection never runs for exactly the
	// people this ticket is for, so treat it as unset.
	//
	// This can only ever change the look for someone whose terminal reports a
	// light or mid-tone background: on a dark terminal "auto" resolves back to
	// Nord. A theme the user hand-edited to anything other than the old
	// default is a real choice and is left alone, as is any "nord" written by
	// a versioned build: by then the picker existed, so it was chosen.
	if cfg.Version < 1 && cfg.Theme == "nord" {
		cfg.Theme = "auto"
	}
	cfg.Version = Version
	return cfg
}

func Save(cfg Config) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// This file may contain import credentials. A second frontend must
	// never read a truncated file in the middle of a settings change.
	f, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = toml.NewEncoder(f).Encode(cfg); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
