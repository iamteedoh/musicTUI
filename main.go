package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"fmt"
	"image"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"
	"github.com/iamteedoh/musicTUI/internal/config"
	sp "github.com/iamteedoh/musicTUI/internal/spotify"
	"github.com/iamteedoh/musicTUI/internal/termcap"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/iamteedoh/musicTUI/internal/tui"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
	"github.com/muesli/termenv"
)

//go:embed bridge-bin/*
var bridgeFS embed.FS

// Version is injected at build time via -ldflags "-X main.Version=...".
// Falls back to "dev" for local builds.
var Version = "dev"

func findBridge() string {
	// 1. Try extracting the embedded bridge binary
	if path := extractEmbeddedBridge(); path != "" {
		return path
	}

	// 2. Check next to this binary
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidate := filepath.Join(dir, bridgeName())
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}

	// 3. Check PATH
	if path, err := exec.LookPath(bridgeName()); err == nil {
		return path
	}

	return ""
}

func bridgeName() string {
	if runtime.GOOS == "windows" {
		return "player-bridge.exe"
	}
	return "player-bridge"
}

func extractEmbeddedBridge() string {
	name := bridgeName()
	data, err := fs.ReadFile(bridgeFS, "bridge-bin/"+name)
	if err != nil || len(data) == 0 {
		return ""
	}

	// A second player can still be running the previous engine. Version
	// the path so both instances can start or restart their own binary.
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return cacheBridge(filepath.Join(cacheDir, "musicTUI", "bin"), name, data)
}

func cacheBridge(root, name string, data []byte) string {
	digest := sha256.Sum256(data)
	dir := filepath.Join(root, fmt.Sprintf("%x", digest[:12]))
	if os.MkdirAll(dir, 0700) != nil {
		return ""
	}
	dest := filepath.Join(dir, name)
	ready := func() bool {
		info, err := os.Stat(dest)
		return err == nil && info.Mode().IsRegular() && info.Size() == int64(len(data))
	}
	if ready() {
		return dest
	}
	tmp, err := os.CreateTemp(dir, ".extract-*")
	if err != nil {
		return ""
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(data)
	if tmp.Close() != nil || writeErr != nil || os.Chmod(tmp.Name(), 0700) != nil {
		return ""
	}
	if os.Rename(tmp.Name(), dest) != nil && !ready() {
		return ""
	}
	return dest
}

func usage() {
	if playerName == "musicGUI" {
		fmt.Println("musicGUI [--config-dir DIR] [--version]")
		return
	}
	fmt.Println("musicTUI: a terminal music player for Spotify")
	fmt.Println("\nUsage:")
	fmt.Println("  musicTUI                   Launch the player")
	fmt.Println("  musicTUI --version         Print the version and exit")
	fmt.Println("  musicTUI --caps            Report what this terminal supports and exit")
	fmt.Println("  musicTUI --artwork-probe [FILE|URL]")
	fmt.Println("                             Preview a cover or built-in illustration")
	fmt.Println("                             using the selected renderer. Also report")
	fmt.Println("                             terminal responses for kitty graphics.")
	fmt.Println("  musicTUI --config-dir DIR  Use DIR for config, credentials and")
	fmt.Println("                             import tokens instead of the default")
	fmt.Println("  musicTUI --soloist-status  Show optional Spotify Soloist setup & status")
	fmt.Println("  musicTUI --soloist-install Download/update the official Spotify Soloist binary")
	fmt.Println("  musicTUI --soloist-pair    Pair Soloist once via Spotify Connect")
	fmt.Println("\nPoint --config-dir at an empty directory to get a clean first run")
	fmt.Println("(the setup wizard) without touching your real configuration. The")
	fmt.Println("MUSICTUI_CONFIG_DIR environment variable does the same thing.")
	fmt.Println("\nArtwork rendering can be forced with the MUSICTUI_ARTWORK")
	fmt.Println("environment variable: kitty | sixel | iterm2 | mosaic | blocks | braille.")
	fmt.Println("Run `musicTUI --caps` inside a terminal to see what it supports.")
	fmt.Println("\nWhen a specific cover won't render, set MUSICTUI_ARTWORK_DEBUG=1 to")
	fmt.Println("log every artwork decision (renderer choice, transmit sizes, image")
	fmt.Println("ids, fallbacks) to <cache>/musicTUI/artwork-debug.log, or set it to")
	fmt.Println("a file path of your choice. The log records each cover's URL, which")
	fmt.Println("`musicTUI --artwork-probe <URL>` can then replay in the same terminal")
	fmt.Println("to capture the rejection reason the app itself must suppress.")
}

// Use the same palette for the UI and the frame renderer. Bubble Tea's
// detector understands terminfo and tmux, including foot without COLORTERM.
func configureColors() colorprofile.Profile {
	profile := colorprofile.Detect(os.Stdout, os.Environ())
	if termenv.EnvNoColor() {
		profile = min(profile, colorprofile.ASCII)
	}
	switch profile {
	case colorprofile.TrueColor:
		lipgloss.SetColorProfile(termenv.TrueColor)
	case colorprofile.ANSI256:
		lipgloss.SetColorProfile(termenv.ANSI256)
	case colorprofile.ANSI:
		lipgloss.SetColorProfile(termenv.ANSI)
	default:
		lipgloss.SetColorProfile(termenv.Ascii)
	}
	return profile
}

// printCaps reports what the terminal said about itself and which artwork
// renderer that selects. Run it inside the terminal you're diagnosing.
func printCaps() {
	configureColors()
	caps := termcap.Detect()
	detected := components.DetectArtworkStyle(caps)
	style := "blocks (character art)"
	switch detected {
	case components.StyleMosaic:
		style = components.MosaicDescription()
	case components.StyleKitty:
		style = "kitty graphics (real pixels)"
	case components.StyleSixel:
		style = "sixel graphics (real pixels)"
	case components.StyleITerm2:
		style = "iTerm2 inline images (real pixels)"
	case components.StyleBraille:
		style = "braille (character art)"
	}

	// What theme = "auto" would pick here: the probe's background answer,
	// falling back to COLORFGBG, falling back to dark (MUS-32).
	bg := caps.Bg
	if bg == "" {
		bg = "(no reply)"
	}
	auto := theme.Resolve(theme.Auto, caps.Bg)

	fmt.Printf("musicTUI %s: terminal capabilities\n\n", Version)
	fmt.Printf("  TERM           %s\n", os.Getenv("TERM"))
	fmt.Printf("  TERM_PROGRAM   %s\n", os.Getenv("TERM_PROGRAM"))
	fmt.Printf("  kitty graphics %t\n", caps.Kitty)
	fmt.Printf("  sixel graphics %t\n", caps.Sixel)
	fmt.Printf("  cell size      %dx%d px\n", caps.CellW, caps.CellH)
	fmt.Printf("  artwork        %s\n", style)
	fmt.Printf("  colors         %s\n", components.ColorProfileName())
	fmt.Printf("  background     %s\n", bg)
	fmt.Printf("  auto theme     %s (%s)\n", auto.Name, auto.Tier)
	if p := components.ArtworkDebugPath(); p != "" {
		fmt.Printf("  artwork debug  %s\n", p)
	}
	fmt.Printf("\n  raw reply      %s\n", caps.RawEscaped())

	if caps.CellW == 0 || caps.CellH == 0 {
		fmt.Println("\n  No usable cell size: the terminal answered neither CSI 16 t nor an")
		fmt.Println("  exact CSI 14 t / CSI 18 t pair. Sixel is disabled because an image scaled")
		fmt.Println("  against a guessed cell size would spill outside its panel.")
		if detected == components.StyleITerm2 {
			fmt.Println("  The iTerm2 tier is unaffected: its images are sized in cells.")
		}
	}
}

// loadProbeImage resolves the --artwork-probe source: an http(s) URL (a cover
// URL from the artwork debug log), a local image file, or (with no source)
// a generated cover-sized test image that separates "this terminal's kitty
// pipeline is broken" from "this particular cover is rejected".
func loadProbeImage(src string) (image.Image, string, error) {
	if src == "" {
		return components.ProbeTestImage(), "(generated 640×640 test image)", nil
	}
	if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
		res := components.FetchArtwork(src)
		if res.Err != "" {
			return nil, "", fmt.Errorf("fetching %s: %s", src, res.Err)
		}
		return res.Img, src, nil
	}
	f, err := os.Open(src)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, "", fmt.Errorf("decoding %s: %w", src, err)
	}
	return img, src, nil
}

// runArtworkProbe uses the selected renderer. Kitty additionally reports
// protocol errors that must be suppressed while the TUI reads keystrokes.
func runArtworkProbe(src string) {
	configureColors()
	img, label, err := loadProbeImage(src)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	caps := termcap.Detect()
	style := components.DetectArtworkStyle(caps)
	if style != components.StyleKitty {
		previewCover(img, style, caps)
		return
	}
	session, err := termcap.OpenProbeSession()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		fmt.Fprintln(os.Stderr, "The probe talks to the terminal directly; run it interactively, outside tmux.")
		os.Exit(1)
	}
	report := components.ProbeKittyArtwork(label, img, session, caps.CellW, caps.CellH)
	session.Close()

	printProbeReport(termcap.EscapeControls(label), report)
}

// Preview the same drawing or inline image the player would show. Reserve
// the rows first so a probe near the bottom of a shell can scroll normally.
func previewCover(img image.Image, style components.ArtworkStyle, caps termcap.Caps) {
	cols, rows, err := term.GetSize(os.Stdout.Fd())
	if err != nil || cols < 4 || rows < 4 {
		cols, rows = 42, 22
		if style == components.StyleSixel || style == components.StyleITerm2 {
			style = components.StyleMosaic
		}
	}
	art := components.NewArtwork()
	art.SetStyle(style)
	art.SetCellSize(caps.CellW, caps.CellH)
	art.SetBackground(caps.Bg)
	art.SetOrigin(1, 1)
	art.LoadURL("probe")
	art.SetResult(art.Prepare(components.ArtworkResult{Img: img, URL: "probe"}))
	h := min(components.MaxSleeveRows, rows-3)
	w := min(art.SleeveWidth(h), cols-1)
	drawing := art.Sleeve(theme.Resolve(theme.Auto, caps.Bg), w, h, false)
	fmt.Printf("musicTUI · %s · %s\n", style, components.ColorProfileName())
	if work, ok := art.PendingSixel(); ok {
		if payload, err := components.EncodeSixel(work); err == nil && payload != "" {
			fmt.Printf("%s\x1b7\x1b[%dA\r%s\x1b8", strings.Repeat("\n", work.Rows), work.Rows, payload)
			return
		}
		fmt.Println("Inline encoding failed. Showing the drawn preview.")
	}
	fmt.Println(drawing)
}

func printProbeReport(label string, r components.KittyProbeReport) {
	fmt.Printf("musicTUI %s: kitty graphics probe\n\n", Version)
	fmt.Printf("  source        %s\n", label)
	fmt.Printf("  decoded       %dx%d px\n", r.SrcW, r.SrcH)

	if r.EncodeErr != nil {
		fmt.Printf("\n  PNG ENCODE FAILED: %v\n\n", r.EncodeErr)
		fmt.Println("  Nothing was sent to the terminal. The app falls back to block art")
		fmt.Println("  for this cover (the panel shows chunky colored blocks, not pixels).")
		return
	}
	fmt.Printf("  image id      %d\n", r.ID)
	fmt.Printf("  transmitted   %dx%d px\n", r.PixelW, r.PixelH)
	fmt.Printf("  png payload   %d bytes → %d base64 chars in %d chunks\n", r.PNGBytes, r.B64Chars, r.Chunks)
	fmt.Printf("  placement     %dx%d cells (virtual)\n", r.Cols, r.Rows)
	fmt.Printf("  color profile %s\n", components.ColorProfileName())
	if r.WriteErr != nil {
		fmt.Printf("\n  WRITE FAILED: %v\n", r.WriteErr)
		return
	}

	fmt.Printf("\n  transmit      %s\n", replyOrNone(r.TransmitReply))
	fmt.Printf("  placement     %s\n", replyOrNone(r.PlacementReply))
	fmt.Println()

	switch {
	case r.TransmitOK() && r.PlacementOK():
		fmt.Println("  The terminal accepted this cover: it stored the image and bound a")
		fmt.Println("  virtual placement to it. Below is the same placeholder text the app")
		fmt.Println("  prints; the terminal draws the image over those cells itself:")
		fmt.Println()
		fmt.Println(r.PlaceholderGrid())
		fmt.Println()
		fmt.Println("  The cover above: the whole kitty pipeline works for this image, and")
		fmt.Println("  a blank panel in the app is NOT this terminal refusing the picture.")
		fmt.Println("  Literal glyphs (boxes/tofu) above, despite both OKs: the fault is in")
		fmt.Println("  the placeholder text layer, not the image transfer; most likely the")
		fmt.Println("  image id carried in the foreground color, which anything below a")
		fmt.Println("  TrueColor profile quantizes into a different (nonexistent) id.")
		if p := components.ColorProfileName(); p != "TrueColor" {
			fmt.Printf("  NOTE: the color profile here is %s; that alone corrupts the id.\n", p)
		}
		fmt.Printf("\n  Image %d stays in this terminal's memory until you close the window;\n", r.ID)
		fmt.Println("  deleting it here would erase the very grid printed above.")
	case r.TransmitReply == "" && r.PlacementReply == "":
		fmt.Println("  The terminal never answered. It most likely does not implement the")
		fmt.Println("  kitty graphics protocol. Run `musicTUI --caps` to see what it")
		fmt.Println("  advertises and which artwork renderer musicTUI actually picks here.")
	default:
		fmt.Println("  The terminal REJECTED this image; the reply above is the reason")
		fmt.Println("  this cover never renders in the app. The app cannot see or show")
		fmt.Println("  this error: it must suppress graphics responses (q=2), because a")
		fmt.Println("  reply would be parsed as keystrokes.")
	}

	fmt.Printf("\n  raw reply     %s\n", termcap.EscapeControls(r.Raw))
}

func replyOrNone(reply string) string {
	if reply == "" {
		return "(no reply)"
	}
	return reply
}

// parseArgs handles the lightweight CLI flags accepted before the TUI starts.
// It reports whether main should carry on and launch the player.
func parseArgs(args []string) (run bool) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		// `--version` lets a user confirm which build they're running (MUS-20);
		// the same string is shown in the player's title bar.
		case arg == "--version", arg == "-v", arg == "version":
			fmt.Printf("%s %s\n", playerName, Version)
			return false

		case arg == "--help", arg == "-h":
			usage()
			return false

		// Terminals disagree wildly about the graphics and cell-size queries,
		// and artwork problems are almost always a disagreement we can't see.
		// Print exactly what this terminal answered.
		case arg == "--caps":
			printCaps()
			return false

		case arg == "--soloist-status":
			runSoloistStatus()
			return false

		case arg == "--soloist-install":
			runSoloistInstall()
			return false

		case arg == "--soloist-pair":
			runSoloistPair()
			return false

		// Replay the artwork pipeline for one image with responses enabled.
		// The optional source is a cover URL (from the artwork debug log) or
		// a local image file; without one, a generated test image is sent.
		case arg == "--artwork-probe":
			src := ""
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				src = args[i]
			}
			runArtworkProbe(src)
			return false

		case strings.HasPrefix(arg, "--artwork-probe="):
			runArtworkProbe(strings.TrimPrefix(arg, "--artwork-probe="))
			return false

		case arg == "--config-dir":
			if i+1 >= len(args) || args[i+1] == "" {
				fmt.Fprintln(os.Stderr, "Error: --config-dir requires a directory")
				os.Exit(2)
			}
			i++
			config.SetDir(args[i])

		case strings.HasPrefix(arg, "--config-dir="):
			dir := strings.TrimPrefix(arg, "--config-dir=")
			if dir == "" {
				fmt.Fprintln(os.Stderr, "Error: --config-dir requires a directory")
				os.Exit(2)
			}
			config.SetDir(dir)

		default:
			// Never launch on a typo: an unrecognised flag would otherwise
			// silently fall through and write to the real config directory.
			fmt.Fprintf(os.Stderr, "Error: unknown argument %q\n\n", arg)
			usage()
			os.Exit(2)
		}
	}
	return true
}

var launchPlayer = runTerminal
var playerName = "musicTUI"

func main() {
	if !parseArgs(os.Args[1:]) {
		return
	}

	cfg := config.Load()
	bridgePath := findBridge()

	if bridgePath == "" {
		fmt.Fprintln(os.Stderr, "Warning: player-bridge not found. Audio playback disabled.")
	}

	launchPlayer(cfg, bridgePath)
}

func runTerminal(cfg config.Config, bridgePath string) {
	profile := configureColors()
	app := tui.NewApp(cfg, bridgePath, Version)

	// One writer for both the renderer and the out-of-band graphics payloads,
	// so a sixel image can never interleave with (or be overwritten by) the
	// frame that reserves its cells.
	out := tui.NewTermWriter(os.Stdout)
	app.SetOutput(out)

	options := []tea.ProgramOption{
		tea.WithOutput(out),
		// Reporting repeat events also enables releases. No control acts
		// on key-up, so skip the extra Update and redraw entirely.
		tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
			if _, release := msg.(tea.KeyReleaseMsg); release {
				return nil
			}
			return msg
		}),
	}
	if app.UsesKitty() {
		// Lip Gloss already adapts UI colors to the terminal. Do not let
		// the renderer quantize (or strip under NO_COLOR) image IDs.
		profile = colorprofile.TrueColor
	}
	options = append(options, tea.WithColorProfile(profile))
	p := tea.NewProgram(app, options...)
	final, err := p.Run()
	if player, ok := final.(tui.App); ok {
		player.Close()
		if saveErr := player.SaveSession(); saveErr != nil {
			fmt.Fprintln(os.Stderr, "Could not save listening position:", saveErr)
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func soloistOptsFromConfig() sp.SoloistOptions {
	cfg := config.Load()
	return sp.SoloistOptions{
		APIKey:     cfg.Spotify.SoloistAPIKey,
		BinaryPath: cfg.Spotify.SoloistPath,
		DeviceName: cfg.Spotify.SoloistDevice,
		Quality:    cfg.Spotify.SoloistQuality,
		NoCapture:  cfg.Spotify.SoloistNoCapture,
	}
}

func runSoloistStatus() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	st := sp.SoloistStatus(ctx, soloistOptsFromConfig())
	fmt.Printf("musicTUI %s: Spotify Soloist status\n\n", Version)
	fmt.Printf("  Platform supported  %t (%s/%s)\n", st.SupportedPlatform, runtime.GOOS, runtime.GOARCH)
	if st.BinaryErr != nil {
		fmt.Printf("  Binary              not installed (%v)\n", st.BinaryErr)
	} else {
		fmt.Printf("  Binary              %s\n", st.BinaryPath)
		if st.BuildInfo.Raw != "" {
			fmt.Printf("  Version             %s\n", st.BuildInfo.Raw)
		}
		if !st.BuildInfo.ExpiresAt.IsZero() {
			if st.BuildInfo.Expired {
				fmt.Println("  Build lifetime      EXPIRED (run `musicTUI --soloist-install` to update)")
			} else {
				fmt.Printf("  Build lifetime      %d day(s) remaining (expires %s)\n", st.BuildInfo.DaysLeft, st.BuildInfo.ExpiresAt.Format("2006-01-02"))
			}
		}
	}
	if st.APIKeySource == "" {
		fmt.Printf("  API key             missing (get one at %s)\n", sp.SoloistDashboardURL)
	} else {
		fmt.Printf("  API key             configured (%s)\n", st.APIKeySource)
	}
	fmt.Printf("  Connect paired      %t (device %q)\n", st.Paired, st.DeviceName)
	fmt.Printf("  Quality             %s\n", st.Quality)
	fmt.Printf("  Audio mode          %s\n", st.AudioMode)
}

func runSoloistInstall() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fmt.Println("Downloading official Spotify Soloist binary...")
	path, err := sp.InstallSoloist(ctx, func(done, total int64) {
		if total > 0 {
			fmt.Printf("\r  %.1f / %.1f MiB", float64(done)/(1<<20), float64(total)/(1<<20))
		}
	})
	fmt.Println()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Installed Soloist to %s\n", path)
	fmt.Printf("\nNext steps:\n  1. Generate a personal Soloist API key at %s\n", sp.SoloistDashboardURL)
	fmt.Println("  2. Add `soloist_api_key = \"...\"` and `backend = \"soloist\"` under [spotify] in config.toml (or export SOLOIST_API_KEY)")
	fmt.Println("  3. Run `musicTUI --soloist-pair` once and select the device in your Spotify app")
}

func runSoloistPair() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := sp.PairSoloist(ctx, soloistOptsFromConfig(), func(device string) {
		fmt.Printf("Soloist is waiting for Spotify Connect pairing...\n")
		fmt.Printf("Open the Spotify app on the same local network and select device %q.\n", device)
		fmt.Println("Press Ctrl+C to cancel.")
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Paired successfully! You can now stream lossless Spotify through Soloist in musicTUI.")
}
