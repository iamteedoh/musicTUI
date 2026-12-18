# musicTUI

[![CI](https://github.com/iamteedoh/musicTUI/actions/workflows/ci.yml/badge.svg)](https://github.com/iamteedoh/musicTUI/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-AGPL--3.0-blue)](LICENSE)
[![GitHub Sponsors](https://img.shields.io/badge/GitHub%20Sponsors-%E2%9D%A4-ea4aaa?logo=githubsponsors)](https://github.com/sponsors/iamteedoh)
[![Patreon](https://img.shields.io/badge/Patreon-support-f96854?logo=patreon)](https://patreon.com/iamteedoh)
[![Buy Me a Coffee](https://img.shields.io/badge/Buy%20Me%20a%20Coffee-support-ffdd00?logo=buymeacoffee&logoColor=black)](https://buymeacoffee.com/iamteedoh)

> [!IMPORTANT]
> **Contribution & Maintenance Policy:** This project is solo-maintained on a best-effort basis.
> - **Bug fixes only:** Pull requests are only accepted for bugs that have a **confirmed** GitHub Issue first.
> - **Feature requests:** Share ideas in [GitHub Discussions (Ideas)](https://github.com/iamteedoh/musicTUI/discussions/categories/ideas). Unsolicited feature PRs will be closed without review.
> - **Want custom features?** Forking under the AGPLv3 license is welcomed and encouraged (forks are self-supported).
>
> Please read [CONTRIBUTING.md](CONTRIBUTING.md) before opening an issue or pull request.

> [!NOTE]
> **Implemented & Actively Being Tested (musicTUI & musicGUI):**
> - **musicTUI (Terminal):** Newly implemented 1:1 `musicGUI` parity features (including the 3-column structural grid & spatial navigation, native streaming sources like YouTube Music, SoundCloud, Radio, Podcasts with Episode Notes & offline downloads, iHeartRadio, DJ Automix crossfades, 5 vocal/percussion visualizer modes + Vocal Contour, Audio Telemetry meters, interactive 10-band Equalizer, live `Ctrl+T` Theme Picker, and mouse controls) are working and actively being tested across terminals and platforms.
> - **musicGUI (Linux Desktop):** Exercised on Omarchy/Hyprland and X11 virtual displays; other Linux desktop environments and non-Linux desktop ports remain unverified.
> - **Both Players:** Unofficial public streaming integrations (YouTube Music, SoundCloud, Radio, Podcasts, iHeartRadio), embedded Pandora/TIDAL players, and vocal/percussion visualizer separation + lyrics timing sync are implemented and continue to receive live tuning and testing.

Play Plex, Spotify, Radio, Podcasts, YouTube Music, and SoundCloud from the terminal with **musicTUI** or from the [Linux desktop with **musicGUI**](#musicgui-on-linux). Both players share 1:1 feature parity along with your library connections, listening library, queue, playback position, themes, and 10-band equalizer.

![musicTUI showing Eclipse in Ghostty with the Midnight Neon theme and fictional demo data](docs/musicTUI_gh.png)

![musicGUI: Linux desktop workspace (Midnight Neon theme, demo data)](docs/musicGUI_now_playing.png)

---

## Table of Contents

- [Features](#features)
- [What You Need Before Starting](#what-you-need-before-starting)
- [Installation](#installation)
  - [One-Command Installer (Linux / macOS)](#one-command-installer-linux--macos)
  - [Download (Recommended)](#download-recommended)
  - [Build from Source](#build-from-source)
- [musicGUI on Linux](#musicgui-on-linux)
- [Setting Up Plex](#setting-up-plex)
- [Setting Up Spotify](#setting-up-spotify)
  - [Step 1: Create a Spotify Developer App](#step-1-create-a-spotify-developer-app)
  - [Step 2: Add Your Account to the App](#step-2-add-your-account-to-the-app)
- [First Launch](#first-launch)
- [Getting Around the App](#getting-around-the-app)
  - [The Screen Layout](#the-screen-layout)
  - [Moving Between Panels](#moving-between-panels)
  - [Resume listening](#resume-listening)
- [Playing Music](#playing-music)
  - [Playback Controls](#playback-controls)
  - [The Queue](#the-queue)
  - [Volume](#volume)
  - [Shuffle and Repeat](#shuffle-and-repeat)
- [Liked Songs (Your Library)](#liked-songs-your-library)
- [Searching for Music](#searching-for-music)
  - [How to Search](#how-to-search)
  - [Exploring Results](#exploring-results)
- [Managing Playlists](#managing-playlists)
  - [Viewing Playlists](#viewing-playlists)
  - [Creating a Playlist](#creating-a-playlist)
  - [Editing a Playlist](#editing-a-playlist)
  - [Deleting a Playlist](#deleting-a-playlist)
  - [Adding a Track to a Playlist](#adding-a-track-to-a-playlist)
  - [Removing a Track from a Playlist](#removing-a-track-from-a-playlist)
  - [Moving a Track Between Playlists](#moving-a-track-between-playlists)
  - [Duplicate Playlist Cleanup](#duplicate-playlist-cleanup)
  - [Empty Playlist Cleanup](#empty-playlist-cleanup)
- [Lyrics](#lyrics)
- [Album Artwork](#album-artwork)
- [Audio Visualizer](#audio-visualizer)
- [Settings](#settings)
- [Media Keys (Linux)](#media-keys-linux)
- [Configuration File](#configuration-file)
- [Keyboard Shortcuts Reference](#keyboard-shortcuts-reference)
- [Troubleshooting](#troubleshooting)
- [Building from Source](#building-from-source-detailed)
- [Testing and Smoke Checks](#testing-and-smoke-checks)
- [Importing from YouTube Music](#importing-from-youtube-music)
- [Roadmap](#roadmap)
- [License](#license)

---

## Features

Both **musicTUI** (cross-platform terminal) and **musicGUI** (Linux desktop) share 1:1 feature parity and the same local profile:

- **Plex & Spotify playback:** stream original lossless/lossy files directly from your Plex server (no Spotify account required) and/or connect Spotify Premium to browse Liked Songs, search the catalog, and manage playlists.
- **Native Streaming Studio (Radio, Podcasts, YouTube Music, SoundCloud, iHeartRadio):** search and play public streams through the native audio engine, equalizer, visualizers, and telemetry meters. Browse Podcasts with formatted **Episode Notes**, chapter timestamps, offline downloads, and per-show auto-downloads; use the 3-mode **YouTube Music Import Guide** (Playlist URL, Song links, or Google Takeout CSV); launch **Pandora** and **TIDAL** web players.
- **DJ Automix:** build genre/year/decade mixes from your Plex library with configurable **2 to 12 second equal-power crossfades**.
- **Three-column navigation** groups Player, Library and Streaming in the sidebar. Move between panels with **← / →** or use the mouse. The footer shows the shortcuts for the active panel in the theme's accent color on the terminal background.
- **16 visualizers × 5 response modes + Vocal Contour** — embedded live visualizer right on Now Playing (`b`/`B` to switch scenes) plus borderless fullscreen mode (`v`). Cycle **Blend**, **Vocal focus**, **Rhythm only**, **Beats only**, and **Original** (`Shift+V`), with **Volume-reactive visualizers** (`pactl`/`wpctl` on Linux), **Visual intensity (0 to 200%)**, and theme-synced truecolor bloom.
- **Audio Telemetry & Interactive 10-Band Equalizer:** toggle live stereo `L`/`R` dBFS peak meters, Low/Mid/High bands, Energy sparkline, BPM, queue time left, and session timer (`T`), plus an interactive 10-band graphic EQ (`31 Hz to 16 kHz`, `±12 dB`, presets, bypass, Flat reset) with **`E`**.
- **Accurate Synced Lyrics:** live clock interpolation + `240 ms` display lead matching across TUI and GUI, centered word-timed highlighting, manual scroll + **`Enter`-to-seek**, `100 ms` / line timing offsets, two-line caption overlay in fullscreen visualizer mode, and automatic LRCLIB lookup for YouTube Music & SoundCloud streams.
- **17 Themes & Live Theme Picker (`Ctrl+T`):** `Auto` plus 16 built-in themes (including **Midnight Neon**, **Synthwave**, and **Kanagawa**) with live swatch preview and synchronized visualizer palettes.
- **Album artwork** follows the current track into fullscreen. musicTUI uses native images where available and draws covers with colored Braille dots on text-only terminals.
- **Playback progress** moves in fractions of a character cell. Click the bar in the browser or fullscreen to seek, even while paused.
- **Resume listening, Media Keys & Single Binary:** restores your queue, song, and position paused across restarts and between TUI/GUI; Linux MPRIS media-key support; embedded Rust audio bridge with zero external audio-engine installs.

---

## What You Need Before Starting

1. **A music source:** a Plex server with a music library, Spotify Premium for Spotify streaming, or both.
2. **A computer** running Linux, macOS, or Windows.
3. **A terminal:** the built-in terminal app on your computer works fine.

That's it. No programming experience needed.

---

## Installation

### One-Command Installer (Linux / macOS)

Run the guided installer to install prebuilt releases (or build from a cloned repository automatically, including checking system libraries, `mise`, Go, and Rust):

```bash
# Download and install the latest release (musicGUI + musicTUI on Linux, musicTUI on macOS)
curl -fsSL https://raw.githubusercontent.com/iamteedoh/musicTUI/main/install.sh | bash

# Install musicGUI only (Linux desktop app, launcher entry, and icon)
curl -fsSL https://raw.githubusercontent.com/iamteedoh/musicTUI/main/install.sh | bash -s -- --gui

# Or from a cloned repository (builds from source and installs)
./install.sh
```

Run `./install.sh --help` for all options (`--gui`, `--tui`, `--all`, `--with-extras`, `--uninstall`).

### Download (Recommended)

You can also download release archives directly with no compiling and no setup tools.

1. Go to the [Releases page](https://github.com/iamteedoh/musicTUI/releases/latest).
2. Download the file for your system:
   - **Linux Terminal (Intel/AMD, most PCs)**: `musicTUI-<tag>-linux-amd64.tar.gz`
   - **Linux Terminal (ARM: Raspberry Pi 4/5, ARM servers)**: `musicTUI-<tag>-linux-arm64.tar.gz`
   - **Linux Desktop GUI (Intel/AMD)**: `musicGUI-<tag>-linux-amd64.tar.gz`
   - **Linux Desktop GUI (ARM)**: `musicGUI-<tag>-linux-arm64.tar.gz`
   - **Mac (Apple Silicon / M1-M4)**: `musicTUI-<tag>-darwin-arm64.tar.gz`
   - **Mac (Intel)**: `musicTUI-<tag>-darwin-amd64.tar.gz`
   - **Windows**: `musicTUI-<tag>-windows-amd64.zip`

3. Extract the downloaded file:

   **Linux / Mac:** open a terminal and run:
   ```bash
   tar xzf musicTUI-*.tar.gz
   # For musicGUI on Linux:
   tar xzf musicGUI-*.tar.gz && ./install.sh
   ```

   **Windows:** right-click the `.zip` file and select "Extract All."

4. You will have a single file: `musicTUI` (or `musicTUI.exe` on Windows). The audio engine is embedded inside, so no extra files are needed.

5. (Optional) Move `musicTUI` to a folder in your system PATH so you can run it from anywhere:

   **Linux / Mac**:
   ```bash
   mkdir -p ~/.local/bin
   mv musicTUI ~/.local/bin/
   ```

   **Windows**: Move the file to a folder like `C:\Users\YourName\bin\` and add that folder to your PATH in System Settings.

### Build from Source

If you prefer to build the app yourself, see [Building from Source (Detailed)](#building-from-source-detailed) at the bottom of this document.

---

## musicGUI on Linux

### Quick Install (Recommended)

From a cloned repository, run the guided installer. It checks your Linux desktop libraries, activates or installs Go and Rust (including `mise` on Omarchy), builds the binary with the embedded audio engine, installs the launcher entry and icon, refreshes desktop caches, and checks your `PATH`:

```bash
./install.sh --gui          # install musicGUI only
./install.sh --all          # install both musicGUI and musicTUI
./install.sh --with-extras  # also set up optional streaming helpers (ytmusicapi, ffmpeg, yt-dlp)
```

To install a prebuilt Linux release without compiling from source:

```bash
curl -fsSL https://raw.githubusercontent.com/iamteedoh/musicTUI/main/install.sh | bash -s -- --gui
```

### Manual Source Build

If you prefer manual steps, install a current Go toolchain (see `go.mod`), stable Rust with Cargo, Make, a C compiler, pkg-config, ALSA, GTK 3, and WebKitGTK 4.1 development files:

- **Arch / Omarchy:**
  ```bash
  sudo pacman -S --needed base-devel pkgconf alsa-lib gtk3 webkit2gtk-4.1
  ```
  If you use `mise` (default on Omarchy) and see `No version is set for shim: go`, activate Go and Rust with `mise use -g go@latest rust@latest` (or install via `pacman -S --needed go rust`).
- **Debian / Ubuntu:**
  ```bash
  sudo apt-get update && sudo apt-get install -y build-essential pkg-config libasound2-dev libgtk-3-dev libwebkit2gtk-4.1-dev
  ```
- **Fedora:**
  ```bash
  sudo dnf install -y gcc gcc-c++ make pkgconf-pkg-config alsa-lib-devel gtk3-devel webkit2gtk4.1-devel
  ```

Then build and install:

```bash
make gui             # or go run ./tools/build gui
./dist/musicGUI
make install-gui     # per-user binary, launcher entry, icon, and cache refresh
make build           # matching terminal player in dist/musicTUI
make test-gui        # desktop and shared Go tests
```

After installation, put `~/.local/bin` on your desktop session's PATH and launch
**musicGUI** from the app menu. Both players use the same profile by default.
They load playlists from your connected accounts and restore the queue,
current song and listening position paused. If you were browsing a playlist,
the desktop reopens it at the selected track.

On Linux with a session D-Bus, opening the second player asks the first to save
its current queue and playlist selection. Use matching builds for this feature.
Otherwise quit the first player normally to save before switching. Changes
made after both windows open are independent. Edit the queue in one window at
a time. Both players accept `--config-dir` for separate profiles. Re-run
`./install.sh --gui` (or rebuild from source) to update musicGUI. The built-in
release updater is for the terminal player.

### Desktop & Terminal Listening Tools (1:1 Parity)

![musicGUI: Podcasts with formatted Episode Notes and Queue (demo data)](docs/musicGUI_podcasts.png)

- **Themes & Sidebar Customization**: Choose from **17 theme options** (`Auto` + 16 built-in palettes including **Midnight Neon**, **Synthwave**, and **Kanagawa**). In musicGUI, click or right-click the palette button; in musicTUI, press **`Ctrl+T`** for the live-preview swatch picker. The hero stage, visualizer, and equalizer automatically sync to the active palette. Under **Settings → Sidebar sources**, hide unused services or choose **Show all** without losing saved connections, playlists, or downloads.
- **Audio Telemetry (`T`)**: Toggle live stereo `L`/`R` peak dBFS meters, Low/Mid/High energy bars, energy sparkline history, BPM, queue time left, and session listening time. All meters stay 100% local and send no analytics.
- **Synced Lyrics (`l`)**: Controls stay directly above the scrolling words (`[ ]` ±100 ms, `{ }` ±1 line, `\` reset, `Ctrl+R` reload). Both musicGUI and musicTUI apply a `240 ms` display lead + live clock interpolation while playing while keeping your saved timing offset centered cleanly at `0 ms`. Click any timed line in musicGUI, or scroll and press **`Enter`** in musicTUI, to seek directly to that line.
- **DJ Automix**: Draw up to 50 Plex tracks filtered by genre, release year, decade, or a combination, with configurable equal-power crossfades (**2 to 12 seconds**). Starting a mix replaces the shared queue after confirmation.
- **Radio & Podcasts**: **Radio** searches [Radio Browser](https://www.radio-browser.info/) by station or genre and accepts direct public stream URLs. **Podcasts** accepts public RSS feeds and searches the Apple podcast directory. Clicking an episode opens formatted **Episode Notes** (paragraphs, bullets, and chapter timestamp chips) with explicit Play and Download controls instead of auto-playing. Download individual episodes (`d`) or enable **Auto** per show to save its latest episode on launch and every 30 minutes while running (up to 512 MiB each in the profile's private `listening` directory).
- **Library & Streaming Groups**: **Library** keeps Plex Music, Liked songs, Playlists, Podcasts, and Import together. **Streaming** holds Spotify, Radio, YouTube Music, Pandora, SoundCloud, TIDAL, and iHeartRadio.
- **Optional Stream Helpers**: Install **FFmpeg** for native radio, podcasts, iHeartRadio, and public music streams. For YouTube and SoundCloud, install a current [yt-dlp](https://github.com/yt-dlp/yt-dlp#dependencies) with its JavaScript components and Node.js or Deno. For richer song/album metadata, install [ytmusicapi](https://ytmusicapi.readthedocs.io/) from your distribution or run `make install-ytmusic` with Python 3 and venv (regular YouTube search is the fallback).
- **YouTube Music & 3-Mode Import Guide**: Search by song or artist, paste a track link, or open **Import** (`i` in musicTUI / **Import music** in musicGUI):
  - **Already saved / Playlist URL**: Lists pinned and connected playlists. If a private playlist fails to load, follow the prompt to switch it to **Unlisted** in YouTube Music and retry without re-pasting ([anyone with the link can view an unlisted playlist](https://support.google.com/youtube/answer/3127309?hl=en)).
  - **Song links**: Accepts one track link per line (requires `ytmusicapi`, saves a local track list up to 250 songs).
  - **Takeout CSV**: Reads a playlist’s `-videos.csv` from [Google Takeout](https://takeout.google.com/) (up to 250 songs / 512 KiB) so private playlists can stay private.
- **Streaming Lyrics & Resilient Playback**: **Lyrics** automatically looks up YouTube Music and SoundCloud songs on [LRCLIB](https://lrclib.net/) by title, artist, duration, and album. **SoundCloud** supports searches, public tracks, and set links; **iHeartRadio** searches live stations. All streams route through **Now playing**, the 10-band EQ, visualizers, and telemetry meters. If a stream drops early, playback attempts one automatic reconnect at the stopped timestamp. Press **`x`** (musicTUI) or **End stream** (musicGUI) to return cleanly to your paused Plex/Spotify queue.
- **Terms, Opt-In Browser Cookies & External Players**: By default, streaming sources are strictly anonymous public integrations using `--no-cookies` (no browser cookies or account credentials). If you want to stream **private/signed-in YouTube Music playlists, Music Premium-only tracks, or SoundCloud Go+ tracks** and reduce YouTube bot checks, you can explicitly opt in to browser cookies via **Settings → YT Music / SoundCloud browser cookies (opt-in)** or by setting `yt_dlp_cookies_from = "firefox"` (or `"chrome"`, `"chromium"`, `"brave"`, `"edge"`, `"vivaldi"`, `"opera"`, `"safari"`, or `"browser:profile"`) in `config.toml`.
  > [!WARNING]
  > **Opt-In Browser Cookies Trade-Offs (Off by Default):**
  > - **Local browser access:** `yt-dlp` reads your browser's local cookie store (`--cookies-from-browser`). On Linux with Chromium-based browsers, you may need `python-secretstorage` / an unlocked desktop keyring; on Windows/macOS or while Chromium is open, the cookie SQLite database can occasionally lock and require closing the browser.
  > - **Terms & account risk:** Automated access using personal session cookies sits in a gray area under the [YouTube terms on automated access](https://www.youtube.com/static?template=terms). Heavy or automated requests with personal cookies carry a risk of temporary account throttling or restrictions. Use a secondary profile or leave cookies **Off** (the default) with Google OAuth + Unlisted/Takeout CSV if you prefer zero cookie access.
  **Pandora and TIDAL** open in their own web players (embedded in the Linux desktop window in musicGUI, which requires `gst-plugins-good gst-libav` on Arch or `gstreamer1.0-plugins-good gstreamer1.0-libav` on Debian/Ubuntu, and a browser launcher in musicTUI). Their audio stays outside the native EQ, visualizer, and Automix. [TIDAL lists Linux as unsupported](https://support.tidal.com/hc/en-us/articles/115005872445-System-Requirements).

### Desktop shortcuts and visualizers

- Press **/** to search, **j** or **k** to move, **Enter** to play and **.** for track actions.
- Press **Space** to pause, **q** for the queue and **l** for lyrics. Click a timed line to seek.
- Click the scene name in **Now Playing** to choose from 16 scenes, including **Eclipse**. Press **v** to expand the visualizer, then **h** for Event Horizon, **z** for Eclipse, **b** for Mariposa, **l** for synced captions or **f** to hide the controls. **F11** toggles fullscreen and **Esc** goes back.
- Click the response button beside the scene name or press **Shift+V** to cycle through five modes. The GUI remembers your scene and response across restarts.
  - **Blend** keeps the full mix moving and adds a warm vocal trace over any scene.
  - **Vocal focus** makes the vocal trace larger and dims the backing animation. Between phrases the trace fades away while the beat and spectrum keep moving.
  - **Rhythm only** follows low drum hits, snares and cymbals. Liquid and Oscilloscope trace recent drum hits. Sharp consonants can sometimes register as percussion.
  - **Beats only** pulses with the kick drum and ignores the snare and cymbal signals. Strong bass notes can also trigger a pulse. Liquid and Oscilloscope mirror the kick on both traces.
  - **Original** keeps the full-mix animation without vocal highlights. This was previously called **Vocals off**.

  The player estimates vocals and percussion from the mixed track. The warm trace follows short spoken or rapped syllables as well as sustained singing. Soft or off-center vocals can be missed, and some instruments can still resemble a voice. These settings only change the visualizer. Playback and EQ stay the same.
- **Settings → Volume-reactive visualizers** is on by default. Quieter volume softens motion and brightness across all five modes. Mute stops animation until you unmute. Turn the switch off to restore the original response. The GUI remembers your choice.

  Drag **Visual intensity** to preview your current scene at the same listening volume. **0%** holds a still frame, **100%** is the default and **200%** gives the strongest response. Use the reset arrow to return to 100%. The slider changes only the visuals. Turning the switch off keeps your saved intensity for next time.

  On Linux, the GUI follows the player slider and the default output's volume and mute through `pactl` (PulseAudio or PipeWire's PulseAudio service). With only `wpctl` available it checks the WirePlumber output once a second during playback. Without either tool it follows the player slider alone. This feature never adjusts your system volume.
- Both players use the same ten EQ presets plus Flat. In musicTUI press **`E`** or choose **Equalizer** in the sidebar. Whenever the EQ is visible, **`p`** advances a preset, **`P`** goes back, **`b`** toggles bypass while keeping the curve, and **`R`** resets to Flat. You can also click those labels. The shortcuts work after restarting or pressing **Esc** to leave the faders. Click the graph to focus the faders again. Use **←/→** to choose a band, **↑/↓** to adjust it by 1 dB, or **`0`** to zero it. In musicGUI you can also drag a fader and double-click to zero it.
- Press **?** for shortcuts, **`Ctrl+T`** for themes (TUI), and **`q` / `Ctrl+C`** (TUI) or **`Ctrl+Q`** (GUI) to quit.

The Linux build has been exercised on Omarchy with Hyprland and in an X11
virtual display. Other desktop environments and desktop ports remain unverified.

## Setting Up Plex

1. Press **P** to open Plex. If a library is already open, press **c** to start setup again.
2. Press **Enter** to open Plex sign-in. Approve the four-character code in your browser. You can also visit [plex.tv/link](https://plex.tv/link) on your phone and enter the code from musicTUI. Press **o** to reopen the browser or **Esc** to cancel.
3. When your servers appear, select one with **↑** or **↓** and press **Enter**. The app tries direct HTTPS connections on your local network first.
4. Choose the whole music library or an indexed folder beneath it. Press **Enter** to open it. If Plex hides folder paths, choose the library.
5. Press **/** to filter by title, artist or album. Press **Enter** to finish typing, then **Enter** to play one song or **L** to play the filtered list from that song. **Esc** clears the filter. Press **b** to choose another library.

If the code expires, press **Enter** for a new one. If no libraries appear, check that your server is online, supports secure connections and shares a Music library with your account.

### Manual connection

Press **m** on the Plex sign-in screen. Enter your server's HTTPS base URL without the web app path or query parameters. HTTP sends your token in cleartext, so use it only on a trusted network. Press **Enter**. In Plex Web, open a song's **⋯ → Get Info → View XML** and copy the value after `X-Plex-Token=` from the address bar. Paste the token into the masked field and press **Enter**. **Ctrl+O** opens [Plex's token instructions](https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/).

The app saves the connection and selection in `plex.json` beside `config.toml` after loading a playable library. The selected server token is stored in plaintext with owner-only permissions on Unix. Browser sign-in uses the Plex account token only for server discovery. To keep a manual token out of a new profile, set `MUSICTUI_PLEX_TOKEN` through your environment or secret manager and leave the field blank. A saved token takes priority. To forget the connection, quit the app and remove that profile's `plex.json`. Keep the file private.

Plex playback streams original files through the embedded decoder. FLAC, MP3, AAC/ALAC in M4A, Ogg Vorbis and PCM WAV are supported. There is no server-side transcoding.

### Edit Plex tracks and find album covers

In musicGUI, click the pencil beside a Plex track in the library, a playlist or the queue to edit it without starting playback. For the current song, click **Edit info** in **Now Playing**. In either player, focus a Plex track and press **e**.

Edit the title, artist, featured artist, album, year or track number. Enter the main artist and the optional **Featured artist** separately. For example, `Texas` and `Method Man` save as `Texas feat. Method Man` in the Plex track artist field. This leaves the album artist alone. The editor recognizes existing `feat.`, `ft.` and `featuring` credits. Clear the guest field to remove the credit.

Use **Tab** to move between fields, **Ctrl+U** to clear a field, **Enter** to save or **Esc** to cancel. Saving requires Plex editing permission. With automatic lookup enabled, the player checks iTunes and MusicBrainz for missing album, year and track number. A named guest must appear in the recording credits or title. To correct an earlier match, toggle **Ctrl+R** in the editor or check **Rematch** on desktop before saving. Rematch keeps fields you just changed and leaves previous values in place if it finds no match.

When a cover is missing or the album changes, the player looks for front artwork in the [Cover Art Archive](https://musicbrainz.org/doc/Cover_Art_Archive/API). It uploads a poster only after confirming that the Plex album has one track and no existing artwork. For shared albums, folder-filtered libraries or unavailable uploads, the cover stays local to that track. Automatic album and year corrections also stay local on shared or filtered albums. The private profile stores these associations in `plex_overrides.json` and downloaded images in `plex_covers/`.

If an earlier edit gave a song its own album but left it with a shared Plex poster, musicTUI hides the unrelated poster. Leave the song visible for a second to look up the saved album's front cover. The player caches the result for that track only. It tries once per connection and shows the record illustration if no cover is available. Saving the edit again retries the lookup.

Turn off automatic Plex lookup under **Settings → Library** or set `no_auto_enrich_plex = true` in `config.toml` to skip external metadata and cover lookups, including those for older edits. Manual edits still save to Plex.

## Setting Up Spotify

musicTUI supports **Spotify Premium** with two sign-in options and two playback backends:

- **Bring your own Spotify Developer App (Recommended):** Dedicated rate-limit quota. Automatic 10-result page stitching keeps search working cleanly under Spotify's Feb 2026 Development Mode limits, and HTTP `429 Too Many Requests` responses retry with `Retry-After` backoff.
- **Quick Sign-In (`D` on the welcome screen):** Uses the shared open-source `librespot` Client ID with zero Developer Dashboard setup. Great for trying musicTUI immediately, though heavy traffic across shared clients can hit Spotify `429` rate limits.

### Playback Backends: Built-In `librespot` vs Optional `Spotify Soloist`

| Feature | `librespot` (default) | `soloist` (optional) |
|---|---|---|
| Audio quality | Up to 320 kbps Ogg Vorbis | Up to **24-bit / 44.1 kHz lossless FLAC** |
| External binary | None (embedded Rust bridge) | Official Spotify `soloist` binary (90-day build lifetime) |
| `aes key` refusals | Affected accounts may fail with audio-key errors | Uses Spotify's official playback engine |
| 10-band EQ, visualizers & meters | Linux, macOS, Windows | **Linux via PipeWire capture** (`pactl` + `parec`/`pw-record`); direct OS audio on macOS/Windows |

To enable the optional **Spotify Soloist** backend:
1. Download the official binary: `musicTUI --soloist-install`
2. Generate a personal Soloist API key at **https://developer.spotify.com/dashboard/soloist** and set `soloist_api_key = "..."` under `[spotify]` in `config.toml` (or export `SOLOIST_API_KEY`).
3. Pair once via Spotify Connect on your LAN: `musicTUI --soloist-pair`
4. Switch **Settings → Spotify playback backend** to **Soloist (official lossless)** (or set `backend = "soloist"` under `[spotify]`). Check readiness anytime with `musicTUI --soloist-status`.

> **Note:** Official Soloist builds expire 90 days after Spotify builds them; re-run `musicTUI --soloist-install` whenever `--soloist-status` warns of expiry (your pairing and API key stay intact).

### Step 1: Create a Spotify Developer App (Recommended)

1. Open your web browser and go to: **https://developer.spotify.com/dashboard**
2. Log in with your Spotify account.
3. Click **"Create App"**.
4. Fill in the form:
   - **App name**: `musicTUI` (or any name you like)
   - **App description**: `Terminal music player`
   - **Redirect URIs**: Type `http://127.0.0.1:8888/callback` and click **Add**
   - **Which APIs?**: Check **Web API**
5. Click **Save**.
6. On the app page, you will see your **Client ID** (a long string of letters and numbers). Copy it; you will need it in a moment.

> **Important**: You do NOT need the Client Secret. musicTUI uses a secure method (called PKCE) that does not require it.

### Step 2: Add Your Account to the App

While your app is in "Development mode" (the default), you must add your Spotify account as an authorized user.

1. On your app page in the Spotify Dashboard, click the **"User Management"** tab.
2. Click **"Add User"**.
3. Enter the **email address** linked to your Spotify account.
4. Wait a few minutes for it to take effect.

> Without this step, the app can connect but some features (like viewing playlist tracks) may not work.

### The app walks you through this automatically

You don't actually need to read the steps above in detail. On first launch, musicTUI runs a built-in onboarding wizard that walks you through creating the Spotify developer app, adds your account, and asks you to paste the Client ID. Just launch it:

```
musicTUI
```

The wizard hands you the exact field values to paste, opens the Spotify dashboard in your browser when you press **O**, and saves everything for you at the end. After logging in, your playlists appear in the navigation tabs. That's it.

The steps in Section 1 and Section 2 are there for reference if you want to understand what's happening, or to set up the app manually.

> If you'd rather edit the config file by hand, create the config file for your OS:
> - **macOS**: `~/Library/Application Support/musicTUI/config.toml`
> - **Linux**: `~/.config/musicTUI/config.toml`
> - **Windows**: `%APPDATA%\musicTUI\config.toml`
>
> Then add:
> ```toml
> [spotify]
> client_id = "YOUR_CLIENT_ID"
> ```
> On next launch, musicTUI will skip the wizard and go straight to login.

---

## First Launch

Run `musicTUI` for the installed release or `./dist/musicTUI` for a local build from the repository root. With a fresh profile, press **P** for Plex or **Enter** for Spotify. A saved Plex-only profile reopens its music library.

- Press **Esc** to skip the wizard. You can re-open it later by pressing **Ctrl+L** on the Home screen.
- Press **Ctrl+L** after setup to re-authenticate if your session expires.

---

## Getting Around the App

### The Screen Layout

On wide terminals (`>= 112` columns), **musicTUI** mirrors **musicGUI**'s three-column workspace separated by clean hairline grid dividers:

- **Left column (`MENU`):** Grouped navigation (`PLAYER`, `LIBRARY`, `STREAMING`, plus `Settings` and `Shortcuts`).
- **Center column (`NOW PLAYING` / active view):** Now Playing embeds the live audio visualizer, Audio Telemetry strip (`T`), and optional inline 10-band Equalizer (`E`). Other views fill the center column with your Plex library, Liked Songs, Playlists, DJ Automix, Equalizer, Radio, Podcasts, YouTube Music, SoundCloud, or iHeartRadio.
- **Right column (`QUEUE · LYRICS`):** Album/station cover art over tabbed **Queue** and **Lyrics** panes (`W` hides/shows the panel).
- **Player controls** include search (`/`), connection status, the theme picker (`Ctrl+T`) and `T`/`E`/`W` toggles at the top. The seek bar, playback clock, volume, active panel and shortcuts sit at the bottom.

Whichever pane currently owns your keyboard lights up with a glowing accent top rail (`━━ ● NOW PLAYING ━━`), a highlighted vertical divider (`┃`), and a matching Focus Pill in the bottom bar so you always know where you are and which shortcuts apply.

Medium (`80 to 111` cols) and narrow (`< 80` cols) terminals smoothly collapse to 2-column and single-column layouts with a compact top tab bar.

### Moving Between Panels (Keyboard & Mouse)

Navigation is strictly spatial across the three columns:

- **`←` / `→`:** Move left and right across **`Sidebar ↔ Main View ↔ Queue`** on wide terminals (in `Settings`, `Equalizer`, and `DJ Automix`, `←`/`→` adjust sliders/values and **`Esc`** returns cleanly to the Sidebar).
- **`↑` / `↓`** (or **`k` / `j`**): Browse items in the focused pane. In the Sidebar, press **`Enter`** or **`→`** to open the highlighted view.
- **`Tab` / `Shift+Tab`:** Cycle focus forward or backward through **`Sidebar → Main View → Queue`** from anywhere.
- **`Esc`:** Universal back step (closes search/filter/notes/modals, or steps back from the active view to the Sidebar).
- **Mouse support:** Click any sidebar entry to open it, click the top bar (`⌕ Search`, `◆ Theme`, `T`, `E`, `W`) to trigger quick actions, click the Now Playing `◀ Scene ▶` or response badge to cycle visuals, click `Queue` / `Lyrics` tabs on the right, click the progress bar to seek, click the transport bar to play/pause, and scroll lists/lyrics/episode notes with the wheel.

### Resume listening

Quit with **q** outside a text field or **Ctrl+C**. When you reopen the same profile, the player starts paused with your last browsing selection. Press **Space** to continue from the saved time and jump to the playing song. The highlight returns to its page in the library, playlist or queue. Press **Enter** instead to play the song you were browsing.

musicTUI remembers the Plex filter and its search field, open Plex or Spotify playlists, Liked Songs, the queue and whether inline lyrics were hidden. It finds the playing song by ID even after a shuffle or library refresh. A filter that hides the song clears on resume. If you resume while a list is loading, the player highlights the song when it arrives unless you've moved on to another row or view.

If a playlist entry disappears, musicTUI looks for the song in the available library or queue. Unavailable Plex songs are skipped when rebuilding the queue. If the saved song is gone, choose another.

The local `session.json` file in the configuration directory contains listening history, including the filter text and Spotify queue metadata. It excludes service tokens and Plex media paths. To forget the saved position, close musicTUI and remove that file. Each `--config-dir` has its own history.

---

## Playing Music

### Playback Controls

| Key | What It Does |
|-----|-------------|
| **Space** | Play, pause, or resume the current track or stream |
| **n** / **p** | Skip to the next or previous track. With the EQ visible, use the keyboard's Previous button or hide the EQ with **E** before pressing **p**. |
| **<** / **>** | Seek backward or forward 10 seconds, or click the progress bar in the browser or fullscreen |
| **m** | Mute or unmute audio (outside playlist move & fullscreen visualizer) |
| **Enter** | Play the selected track (in Plex, Liked Songs, Search, Playlist, Queue, or Streaming views) |
| **x** | End active stream (Radio, Podcast, YouTube Music, SoundCloud, iHeart) and return to your paused Plex/Spotify queue |

### The Queue

Press **.** on a song to see its actions. Choose one with **↑** / **↓** and **Enter**, or use the shortcut shown. Hold **Shift** for uppercase shortcuts. Press **?** or **F1** for help.

- **Enter** plays the selected song now. If the song is already coming up, **Enter** and **N** move that entry forward so you hear it once.
- **a** adds one song to the end. **N** puts it next. **A** adds the loaded list. If its first song is already playing at the end of the queue, musicTUI starts adding from the second song.
- **L** plays the list from the selected song. If the queue has songs in it, confirm before replacing them.
- **Space** starts a queue you built, pauses playback or resumes it. **s** shuffles upcoming songs once. The queue shows the new order.

Press **F3** or **Shift+Q** to open the queue. The preview and full queue align track numbers, titles, artists and times in columns. The full queue also shows the source (Plex or Spotify) when there’s room. Narrow previews keep the track number, title and time. Editing the queue leaves your saved playlists intact.

The queue highlight follows the playing song until you move it to browse. The **▶** still marks the song you hear. To return to it, close and reopen the queue.

Press **r** to cycle through **Repeat all**, **Repeat one** and **Off**. When repeat is active, look beside the playback time. Selecting a song with **Enter**, starting a list with **L** or skipping to a different song turns off **Repeat one**. To loop the song you just selected, press **r** until **Repeat one** appears.

| Key | Action |
|-----|--------|
| **↑** / **↓** | Browse without changing playback |
| **Home** / **End** | Jump to the first or last song |
| **Enter** | Play the selected entry |
| **K** / **J** | Move the entry up or down |
| **d** or **Delete** | Remove the entry. Removing the playing song advances to the next song if available |
| **u** | Undo the last removal before making another edit |
| **c** then **y** | Stop and clear the entire queue |
| **c** then **k** | Keep the current song and clear everything else |
| **Esc** | Cancel a prompt or return to browsing |

### Volume

| Key | What It Does |
|-----|-------------|
| **+** or **=** | Volume up (5% at a time) |
| **-** | Volume down (5% at a time) |

The current volume is shown in the bottom status bar.

### Shuffle and Repeat

| Key | What It Does |
|-----|-------------|
| **s** | Shuffle upcoming songs once |
| **r** | Cycle repeat mode: Off → Repeat All → Repeat One → Off |

---

## Liked Songs (Your Library)

Select **Liked Songs** from the navigation tabs to browse your Liked Songs (what the Spotify API calls "saved tracks").

> **Where is the "Liked Songs" playlist?** On spotify.com, Liked Songs is presented as if it were a playlist, but in Spotify's API it isn't one, so it can never appear in the playlists list. Open it from the Liked Songs tab.

- **j** / **k**: Scroll through your tracks
- **Enter**: Play the selected track and keep upcoming songs
- **a**: Add to the queue. **S** saves to a playlist.
- More tracks load automatically as you scroll down

---

## Searching for Music

### How to Search

1. Press **/** outside the Plex browser to jump to the Spotify Search screen, or select **Search** from the navigation tabs.
2. Type your search query (artist name, song title, album name, etc.).
3. Press **Enter** to search.
4. Results appear below, organized by type: Tracks, Artists, Albums, Playlists.

### Exploring Results

Press **Tab** to switch between the search box and the results list.

When browsing results:

| Key | What It Does |
|-----|-------------|
| **j** / **k** | Scroll through results |
| **Enter** on a track | Play it and keep upcoming songs |
| **Enter** on an artist | Shows that artist's albums |
| **Enter** on an album | Shows that album's tracks |
| **a** on a track | Add to the queue |
| **S** on a track | Save to a playlist |
| **Esc** | Go back one level (or exit search) |

You can drill down multiple levels (Search → Artist → Album → Tracks) and press **Esc** to go back through each level.

---

## Managing Playlists

### Viewing Playlists

Press **F2** for Playlists and **t** to switch between Plex and Spotify. Choose a playlist with **↑** / **↓** and **Enter**. Press **Esc** to return to the list.

Plex audio playlists appear automatically after you connect. Press **f** to refresh the list or its songs. Songs outside the selected library or folder are skipped. Smart playlists are read-only. To queue a playlist, open it and press **A**. To start a fresh queue from it, select the first song and press **L**.

Press **S** on a song to save it to a playlist on the same service. For Plex, pick an existing regular playlist or choose **New Plex playlist**, type a name and press **Enter**. This saves the song on your Plex server.

The management instructions below cover Spotify playlists.

> **Why do I see fewer playlists than on spotify.com?** Spotify's API does not expose **Spotify-created playlists** (Discover Weekly, Release Radar, Daily Mixes, Blends, and editorial lists like Today's Top Hits) to third-party apps (removed for development-mode apps in November 2024). musicTUI shows every playlist the API provides: the ones you own or follow from other users. **Liked Songs** isn't a playlist in the API either; it has its own **Liked Songs** entry in the navigation tabs.

### Creating a Playlist

1. Navigate to any playlist in the **Playlists** tab.
2. Press **c**.
3. A popup appears with two fields:
   - **Name:** Type the playlist name (required)
   - **Description:** Press **Tab** to switch to this field (optional)
4. Press **Enter** to create the playlist.
5. Press **Esc** to cancel.

### Editing a Playlist

1. Highlight a playlist in the **Playlists** tab.
2. Press **e**.
3. The popup shows the current name and description. Edit them.
4. Press **Enter** to save changes.

### Deleting a Playlist

1. Highlight a playlist in the **Playlists** tab.
2. Press **d**.
3. A popup asks you to confirm: press **y** to remove it from your library or **n** to cancel.
4. Spotify's API does not truly delete playlists; it unfollows/removes them from your library.

### Adding a Track to a Playlist

You can add tracks from Liked Songs, Search results, or another playlist.

1. Highlight a track.
2. Press **S**.
3. A popup shows all your playlists. Use **j** / **k** to find the one you want.
4. Press **Enter** to add the track to that playlist.

### Removing a Track from a Playlist

1. Open a playlist and navigate to the track you want to remove.
2. Press **d**.
3. A popup asks you to confirm. Press **y** to remove or **n** to cancel.

### Moving a Track Between Playlists

1. Open a playlist and navigate to the track you want to move.
2. Press **m**.
3. A popup shows your other playlists. Select the destination.
4. Press **Enter**. The track is removed from the current playlist and added to the new one.

### Duplicate Playlist Cleanup

If you have multiple playlists with the same name, musicTUI can merge them into one.

- When you open the app, it checks for duplicates (if enabled in Settings).
- A popup lists the duplicates and asks: **"Merge duplicates into one playlist each?"**
- Press **y** to merge. Tracks from all copies are combined (duplicates removed), and the extra playlists are unfollowed/removed from your library.
- Press **n** to skip.

### Empty Playlist Cleanup

After checking for duplicates, musicTUI also checks for empty playlists (0 tracks).

- A popup lists the empty playlists and asks whether to remove them from your library.
- Press **y** to unfollow/remove them all, or **n** to keep them.

---

## Lyrics

Synced lyrics stay on a fixed page as the highlight moves down, using live clock interpolation plus a `240 ms` display lead (matching `musicGUI`) while keeping your saved timing offset centered cleanly at `0 ms`. The word highlight follows embedded word timestamps when available; for line-only lyrics, musicTUI estimates cadence from word length and line spacing.

Press **l** to toggle inline lyrics (switching the right panel to **Lyrics**) or open the full **Lyrics** view from the sidebar. In the **Lyrics** view, scroll lines with **↑ / ↓** or the mouse wheel (which pauses auto-scroll for 3 seconds) and press **Enter** to seek directly to the highlighted line. In fullscreen listening view (**v**), press **l** to toggle the two-line synchronized caption overlay.

If the highlight is late, press **]** to advance it by 100 ms; if it is early, press **[** to delay it by 100 ms. **Backslash (`\`)** resets both timing controls. Use **{** and **}** only for large multi-second line shifts. Both offsets persist as `lyrics_line_offset` and `lyrics_offset_ms` in `config.toml`.

When Plex has timed lyrics, musicTUI uses them first. For missing or untimed Plex/Spotify lyrics (and automatically for YouTube Music and SoundCloud streams), musicTUI queries [LRCLIB](https://lrclib.net/) by title, artist, album, and duration. Set `MUSICTUI_PLEX_LYRICS=local` to keep Plex lookups strictly local. Press **Ctrl+R** while lyrics are visible to reload or retry. See [adding local lyrics to Plex](https://support.plex.tv/articles/215916117-adding-local-lyrics/).

---

## Album Artwork

The library previews the selection while idle. Once you play a song, the cover follows it into Now Playing and the fullscreen visualizer (`v`). Small windows show a thumbnail beside the song details. Press `f` in fullscreen to hide or restore the header. A missing cover gets an illustrated record.

The playback slider follows the song clock in both views. With truecolor, measured cells and a compatible theme, Sixel and Kitty graphics draw a solid round marker that moves between columns. Text-only rendering uses a filled bar with fractional blocks, or a line and dot in monochrome.

**Try it without signing in.** Run these commands in the terminal you want to check. The sample sunset makes it easy to spot stretched circles, lost detail and color banding.

```bash
musicTUI --caps
musicTUI --artwork-probe
MUSICTUI_ARTWORK=braille musicTUI --artwork-probe
```

The first command reports detected graphics, color depth, cell dimensions and the selected renderer. To preview a specific cover, pass a local image path or HTTP(S) URL after `--artwork-probe`. In a source checkout, use `./dist/musicTUI` after [building the app](#building-from-source-detailed).

**Dot art in Alacritty.** Without a native image protocol, musicTUI draws every cover on a regular grid of Braille dots. Each character holds two columns of four dots. A 41 × 17 cover has 82 × 68 dots. The renderer follows edges across character boundaries and uses dark dots on light covers. In 16 colors and monochrome it uses more variation in dot density to show shading.

The dots work with any cover, even without track details. When you select a track, the player also checks isolated lettering against the artist, album and edition. If the shapes match and there’s room, the words appear as terminal text in the cover’s colors. Busy or unfamiliar lettering stays in the dot drawing. This runs locally and leaves the source image intact. The standalone `--artwork-probe` shows the dots without track details.

![Now Playing in Alacritty with a Braille dot sunset cover, Eclipse visualizer, lyrics and playback bar, using demo data](docs/artwork_alacritty.png)

**Native images in Ghostty.** The player uploads the cover once and updates its placement as the layout changes.

![Fullscreen Mariposa visualizer in Ghostty with a native cover and synced lyrics, using demo data](docs/artwork_ghostty.png)

### Choosing a renderer

Automatic selection uses the terminal's replies. In foot, a Sixel reply and a measured cell size enable native images. A drawing stays visible while a Sixel or iTerm2 image is being prepared, and remains if encoding fails. Inside tmux or GNU screen, automatic mode uses the same dot grid as Alacritty.

To try dots in a graphics terminal such as foot, run `MUSICTUI_ARTWORK=braille musicTUI`. If your font shows missing characters, try `MUSICTUI_ARTWORK=blocks musicTUI`. Omit the variable to return to automatic selection.

| Value | Renderer |
| --- | --- |
| `braille` or `dots` | Automatic text fallback. Uses a 2×4 dot grid in truecolor, 256 colors, 16 colors or monochrome. |
| `mosaic` | Previous drawing style. Fits solid shapes and fine strokes to each cell. In Alacritty it can use 2×3 blocks and, with a compatible local font on Linux, 2×4 blocks. |
| `blocks` | Colored quadrants, fractional blocks and shades only. Keeps the full image border. |
| `kitty` | Unicode image placeholders in [kitty](https://sw.kovidgoyal.net/kitty/) and [Ghostty](https://ghostty.org). |
| `sixel` | Native images in terminals such as foot and Konsole. Requires measured cell dimensions. |
| `iterm2` | [iTerm2 inline images](https://iterm2.com/documentation-images.html) sized in cells. |

Only force a native protocol when the terminal supports it. Some terminals accept Kitty image uploads without displaying Unicode placeholders. musicTUI recognizes Konsole and iTerm2 and chooses a compatible renderer.

### Debugging artwork

If a particular album stays blank, run `musicTUI --artwork-probe FILE` with its cover. In a Kitty graphics terminal the probe also reports the original and transmitted pixel dimensions, the upload result, and the placement response. Compare it with `MUSICTUI_ARTWORK=blocks musicTUI --artwork-probe FILE`.

For more detail, run `MUSICTUI_ARTWORK_DEBUG=1 musicTUI`. The artwork log includes renderer decisions and Kitty image sizes, IDs and placements. `MUSICTUI_ARTWORK_DEBUG=1 musicTUI --caps` shows the log path. Keep the log private and remove artwork URLs and credentials before sharing excerpts.

---

## Audio Visualizer

In **Now Playing**, press **b** / **B** or click `◀ Scene ▶` to switch scenes. With the inline EQ open, **b** toggles bypass and **B** still changes scenes. **Shift+V** cycles the 5 response modes, **T** toggles Audio Telemetry, and **E** shows or hides the EQ. Press **v** during playback for fullscreen with cover art, track details, and live captions. Press **f** for the animation alone, **m** / **M** to cycle all 16 terminal scenes, and **Esc** to return.

**Eclipse** is the default Now Playing scene in musicTUI. In either player, press **v**, then **z** to jump to Eclipse. Press **f** for just the animation. Bass expands the dark core, treble lifts the corona, and seven layers of light move across a star field. musicGUI draws the scene on its desktop canvas. musicTUI uses terminal cells and works without a graphics protocol.

**Event Horizon** wraps a glowing disk around a black hole. Press **v**, then **h** in either player. Kicks light the rim, bass moves the lower arc, and mids and vocal pitch shape the upper arc. Snares light up the foreground and treble sparkles in the stars. The disk and nearby particles show low to high frequencies from left to right. Use **Auto** for the original copper and violet colors.

**Visualizer response modes (`Shift+V`)** work across all 16 scenes in both players.
- **Blend:** Full mix with a warm luminous **Vocal Contour** trace layered across the scene.
- **Vocal focus:** Amplifies the vocal trace and dims backing instruments between vocal phrases.
- **Rhythm only:** Reacts to kicks, snares, and cymbals (Oscilloscope & Liquid trace recent drum envelopes).
- **Beats only:** Pulses strictly on low-end kick beats.
- **Original:** Pure full-spectrum animation without vocal/percussion sculpting.

**Volume-reactive visualizers & Visual intensity (`0 to 200%`):** enabled by default under **Settings**, following player volume plus Linux system output volume/mute via `pactl` or `wpctl` without ever modifying your system volume. Theme palettes automatically synchronize the visualizer's truecolor bloom colors.

**Mariposa** opens on the first fullscreen visit if you have no saved scene. The song determines the veins in a pair of luminous wings. Bass opens the wings, high frequencies lift the scales and each band shapes a different point along the edge. The colors come from the album cover, with a teal and violet palette for monochrome or missing covers. Press **b** inside the fullscreen listening view to jump straight back to Mariposa.

| Key in listening view | Scene | What to look for |
| --- | --- | --- |
| **z** | Eclipse | A moving disc of light around a dark core |
| **h** | Event Horizon | A tilted disk bends above and below a black hole |
| **1** | Nebula | Drifting clouds that open around the loudest bands |
| **2** | Loom | Three strands of light weave together as the music changes their width and brightness |
| **3** | Pulsar | An expanding core surrounded by ripples |
| **4** | Hyperdrive | A star tunnel that accelerates with the rhythm |
| **5** | Prism | Nested wireframes with frequency-driven vertices |
| **6** | Liquid | Flowing ribbons that cross and separate |
| **7** | Northern Lights | Three layers of colored curtains |
| **8** | Singularity | A tilted disk of particles orbiting a dark core |
| **9** | Oscilloscope | Left and right waveforms with fading trails |
| **0** | Digital Rain | Streams driven by bass, mids and treble |

Use **m** and **M** to reach **Aurora** for a mirrored spectrum, **Orbit** for a clockwise spectrum or **Prism Columns** for the original solid bars. True-color terminals show a soft glow around the brightest dots.

The analyzer measures 128 logarithmic bands from 20 Hz to 20 kHz using stereo audio from the output device. Longer windows resolve bass while shorter windows catch fast changes in the mids and highs. The oscilloscope draws 512 stereo samples using a shared trigger so differences between channels remain visible. The pulse responds to measured attacks. The BPM estimate waits for several consistent readings and may disappear in irregular passages.

Adjust the visualizer with environment variables when launching musicTUI.

| Variable | Default | What it does |
| --- | --- | --- |
| `MUSICTUI_VIZ_SMOOTHING` | `32` | Motion smoothing (0 to 100). Lower = snappier/twitchier, higher = smoother/floatier. |
| `MUSICTUI_VIZ_GAIN` | `2.0` | Peak height. Higher = taller bars. |
| `MUSICTUI_VIZ_DYNRANGE_DB` | `60` | Contrast. Higher = spikier (low floor); lower = fuller/more body. |
| `MUSICTUI_VIZ_DELAY_MS` | `0` | Sync offset (ms) between the visuals and the audio you hear. **Increase** if the visualizer runs ahead of the beat; **decrease** if it lags behind. |

Example (a taller, snappier visualizer):

```
MUSICTUI_VIZ_GAIN=2.5 MUSICTUI_VIZ_SMOOTHING=12 musicTUI
```

The old 260 ms default compensated for decoder buffering. If you previously set an override, start again at zero. Bluetooth and audio device buffers can still delay what you hear. Increase the delay in small steps up to 2,000 ms if the display leads the sound.

---

## Settings

Open **Settings** from the sidebar (or press **`Ctrl+T`** anywhere for the live-preview Theme Picker). Use **↑ / ↓** to select a row, **← / →** or **Enter** to change it, and **Esc** to return to the sidebar.

| Setting | What It Does |
|---------|-------------|
| **Theme** | Choose **Auto** (matches your terminal background) or any of **16 built-in themes** (including **Midnight Neon**, **Synthwave**, and **Kanagawa**), applied live across the UI, EQ, and visualizer palettes. |
| **Check for duplicate playlists on startup** | When On, checks Spotify for duplicate and empty playlists on launch. |
| **Equalizer preset / Open 10-band EQ / Bypass** | Cycle EQ presets, jump to the interactive 10-band graphic EQ (`E`), or toggle bypass while preserving your curve. |
| **Visualizer scene & response mode** | Pick your default scene (16 options) and response mode (**Blend**, **Vocal focus**, **Rhythm only**, **Beats only**, **Original**). |
| **Volume-reactive visualizers & Visual intensity** | Toggle volume reactivity (`pactl`/`wpctl` + player volume) and scale motion intensity from **0% to 200%**. |
| **Audio telemetry & Side panel** | Toggle the live Audio Telemetry meter strip (`T`) and the right Queue/Lyrics side panel (`W`). |
| **Lyrics timing offset** | Adjust or reset saved millisecond/line offsets. |
| **Sidebar sources & Show all** | Hide or show individual services (`Plex`, `Liked songs`, `Playlists`, `Podcasts`, `Spotify`, `Radio`, `YouTube Music`, `SoundCloud`, `Pandora`, `TIDAL`, `iHeartRadio`) or restore all with **Show all**. |

Settings are saved automatically to `config.toml` and shared between **musicTUI** and **musicGUI**.

---

## Media Keys (Linux)

**musicGUI and musicTUI** register separately with the Linux desktop over MPRIS. Start a song and use your keyboard's media buttons, even while another window has focus. No keyboard setup or special device permissions are needed. The desktop can see the current title, artist, album, duration and playback status.

| Media Key | What It Does |
|-----------|-------------|
| Play/Pause | Toggle playback. Separate Play and Pause buttons request just that state. |
| Next / Previous | Move through the active track list, even with the EQ open. Live radio leaves the saved queue alone. |
| Stop | Stop the song and keep it ready to restart, or end the active stream and return to the paused queue. |

The desktop can also send seek and player-volume commands through MPRIS. Both apps handle buttons sent directly to the focused window. In musicTUI this requires a terminal that forwards media keys through the Kitty keyboard protocol. Direct Fast Forward and Rewind move 10 seconds on seekable tracks. Volume and mute normally belong to the desktop. If forwarded to the player, they adjust its own volume in 5% steps or toggle mute.

If you have `playerctl`, you can list active players and target either one.

```sh
playerctl --list-all
playerctl --player=musicTUI play-pause
playerctl --player=musicGUI next
```

---

## Configuration File

musicTUI stores its configuration at the OS user config directory:

- **macOS**: `~/Library/Application Support/musicTUI/config.toml`
- **Linux**: `~/.config/musicTUI/config.toml`
- **Windows**: `%APPDATA%\musicTUI\config.toml`

Point `--config-dir` (or `MUSICTUI_CONFIG_DIR`) at another directory to use a
separate profile. Its config, saved credentials and import tokens are all kept
there, so aiming it at an empty directory gives you a clean first run (the
setup wizard) without disturbing your real configuration:

```bash
musicTUI --config-dir /tmp/musictui-test
```

Here is a complete example with all available options:

```toml
# Visual theme. "auto" (the default) matches your terminal's background,
# or pin one of the 16 built-in themes:
#   dark:   "midnight_neon", "synthwave", "kanagawa", "nord", "dracula",
#           "catppuccin", "gruvbox", "tokyo_night"
#   medium: "solarized", "everforest", "rose_pine_moon", "monokai_pro"
#   light:  "solarized_light", "catppuccin_latte", "gruvbox_light", "github_light"
# Switch live anytime with Ctrl+T (musicTUI) or the palette menu (musicGUI).
theme = "midnight_neon"

# Default playback volume (0-100)
volume = 75

# Check for duplicate/empty playlists on startup
check_duplicates = true

# Visualizer & workspace preferences (shared across sessions)
visualizer_scene = "Aurora"
visualizer_response = "Blend"   # Blend | Focus | Rhythm | Beats | Off
no_volume_reactive = false
visual_intensity = 100          # 0-200
hide_telemetry = false
show_eq = false
hide_side_panel = false
hidden_sources = ""             # comma-separated source keys to hide

# 10-band equalizer (31Hz..16kHz, -12..+12 dB)
equalizer = [0, 0, 0, 0, 0, 0, 0, 0, 0, 0]
bypass_eq = false

[spotify]
client_id = "your_client_id_here"
```

---

## Keyboard Shortcuts Reference

### Common shortcuts

Hold **Shift** for uppercase letters. While typing, letters go into the text field.

| Key | Action |
|-----|--------|
| **Ctrl+T** | Open live-preview Theme Picker (17 themes with swatches) |
| **z** | Jump to Eclipse in the fullscreen visualizer |
| **h** | Jump to Event Horizon in the fullscreen visualizer |
| **b** / **B** | Cycle scenes on Now Playing. Use **B** with the EQ open. In fullscreen, **b** selects Mariposa. |
| **Shift+V** | Cycle 5 visualizer response modes (`Blend`, `Vocal focus`, `Rhythm only`, `Beats only`, `Original`) |
| **v** | Open or close the fullscreen listening / visualizer view |
| **m** / **M** | Mute/unmute audio (or cycle scenes in fullscreen `v`; move track in Spotify playlist) |
| **1 to 9**, **0**, **f** | Jump to a numbered scene or toggle scene-only mode in fullscreen `v` |
| **E** | Toggle inline 10-band Equalizer on Now Playing, or open Equalizer view |
| **p** / **P** | Next or previous preset whenever the EQ is visible |
| **b** / **R** | Toggle bypass or reset to Flat whenever the EQ is visible |
| **T** | Toggle Audio Telemetry strip (`L`/`R` dBFS, bands, energy sparkline, BPM, timer) |
| **W** | Toggle the right Queue/Lyrics side panel |
| **<** / **>** | Seek backward or forward 10 seconds |
| **x** | End active stream (Radio, Podcast, YouTube Music, SoundCloud, iHeart) and return to music queue |
| **.** | Show actions for the current selection |
| **?** or **F1** | Keyboard shortcuts help |
| **F2** | Playlists |
| **F3** or **Shift+Q** | Open or close the [queue](#the-queue) |
| **Ctrl+C** / **q** | Quit (`q` outside text fields) |
| **P** or **Ctrl+P** | Open Plex Music. Use **Ctrl+P** with the EQ open. |
| **[** / **]** | Delay or advance lyrics by 100 ms |
| **{** / **}** | Delay or advance lyrics by about one line |
| **Backslash (`\`)** | Reset lyric timing |
| **Ctrl+L** | Log in to Spotify / re-open setup wizard |
| **Ctrl+U** | Clear search or Plex input, or install an available update outside text fields |
| **Tab** / **Shift+Tab** | Cycle focus forward / backward (`Sidebar ↔ Main View ↔ Queue`) |
| **/** | Search active source (Plex filter, Spotify search, or Radio/Podcasts/YouTube/SoundCloud/iHeart search) |
| **Space** | Start queue, pause, or resume |
| **n** / **p** | Next / previous track outside the equalizer |
| **+** / **=** / **-** | Volume up / down (5%) |
| **s** / **r** | Shuffle upcoming songs once / cycle repeat mode |
| **l** | Toggle inline lyrics (or 2-line captions in fullscreen `v`) |
| **Ctrl+R** | Reload or retry lyrics |

### Navigation

| Key | Action |
|-----|--------|
| **j** / **Down** | Move down |
| **k** / **Up** | Move up |
| **Enter** | Select / Play / Seek to highlighted lyric line |
| **Esc** / **h** | Go back / return to Sidebar |
| **Left** / **Right** | Move spatially across **`Sidebar ↔ Main View ↔ Queue`** (or adjust sliders in EQ, Settings, Automix) |
| **i** (YouTube Music) | Open the 3-mode YouTube Music Import Guide |
| **1** / **2** / **3** (Podcasts) | Switch between My Shows, Discover, and Downloads |
| **d** (Podcasts) | Download episode for offline listening / remove download |

### Playlist Management

| Key | Action |
|-----|--------|
| **t** | Switch between Plex and Spotify |
| **f** | Refresh Plex playlists or songs |
| **c** / **e** | Create or edit a Spotify playlist |
| **d** | Remove a Spotify playlist from your library |

### Track Actions

| Key | Action |
|-----|--------|
| **Enter** | Play track |
| **a** / **N** | Add to the queue or play next |
| **A** / **L** | Append all loaded tracks or replace the queue and play from here |
| **S** | Save to a playlist on the same service |
| **d** | Remove from a Spotify playlist |
| **m** | Move to another Spotify playlist |

### Popups

| Key | Action |
|-----|--------|
| **y** | Confirm (yes) |
| **n** / **Esc** | Cancel (no) |
| **Tab** | Switch fields (in text input) |
| **Enter** | Submit / Select |

---

## Troubleshooting

### macOS: "Apple could not verify musicTUI is free of malware"
The downloaded binary is not signed by an Apple Developer account, so macOS Gatekeeper blocks it by default. Two ways to bypass:

- **Terminal:** remove the quarantine attribute:
  ```
  xattr -d com.apple.quarantine /path/to/musicTUI
  ```
- **Finder:** right-click the `musicTUI` binary → **Open** → **Open** again in the confirmation dialog. macOS remembers this decision.

### "Not connected: press Ctrl+L to log in"
You need to log in. Press **Ctrl+L** and complete the Spotify login in your browser.

### "Not set up: press Ctrl+L to enter your Spotify Client ID"
You haven't configured a Client ID yet. Press **Ctrl+L**, paste your Client ID into the popup, and press **Enter**. See [Setting Up Spotify](#setting-up-spotify) if you don't have one yet.

### "Session expired: press Ctrl+L to re-authenticate"
Your saved login has expired. Press **Ctrl+L** to log in again. The old credentials are automatically cleaned up.

### "Auth error" or login fails
1. Make sure your Spotify Client ID is correct in your config file.
2. Make sure the redirect URI in your Spotify Dashboard is exactly: `http://127.0.0.1:8888/callback`
3. Make sure your Spotify account email is added under **User Management** in the Spotify Dashboard.

### Playlists show 0 tracks / "Forbidden" error
Your Spotify Developer App needs your account added under **User Management**. See [Step 2 of Setting Up Spotify](#step-2-add-your-account-to-the-app).

### Import fails with `invalid_grant`

Your saved provider login can no longer be refreshed. This usually means
access was revoked, the refresh token expired, or the OAuth app values changed.

On the Import error screen, press **r** to reconnect the affected service in
your browser. If reconnecting still fails, press **c** to re-run import setup
and verify the OAuth client ID, client secret, redirect URI, enabled APIs, and
test-user settings.

### No sound / track stays paused at 0:00
The audio engine is embedded in the binary and extracted automatically on first run. If playback doesn't start, check the bridge log:

- **macOS**: `~/Library/Caches/musicTUI/bridge.log`
- **Linux**: `~/.cache/musicTUI/bridge.log`
- **Windows**: `%LOCALAPPDATA%\musicTUI\bridge.log`

The log captures everything the audio bridge writes to stderr, including librespot auth errors, audio device failures, and so on. Share the last ~30 lines if you report an issue.

Common causes:
- **No Spotify Premium:** third-party clients cannot stream audio on Free accounts. This is a Spotify restriction, not a musicTUI bug.
- **No working audio output device:** librespot will fail to initialize if no default output device is available.
- **Permissions (macOS):** on first launch, macOS may need to grant the binary permission to access audio output.

### Media keys don't work
When several players are open, the desktop chooses which one receives media keys. Select musicTUI or musicGUI in your desktop media controls. On Omarchy, **Shift+Play/Pause** cycles sources. To check Next and Previous, start a list with **L** so the queue has more than one song.

Global playback buttons need a Linux desktop with a D-Bus session and media-key bindings. On other systems, musicTUI can handle media keys forwarded by the terminal. If the terminal or OS intercepts them, use **Space**, **n**, and **p** with the EQ closed.

---

## Building from Source (Detailed)

### Prerequisites

On Linux and macOS, `./install.sh` checks and helps install these automatically. For manual builds:

- **Go**: the version in [`go.mod`](go.mod) or newer ([Download Go](https://go.dev/dl/), or `mise use -g go@latest`)
- **Rust**: stable toolchain ([Install Rust](https://rustup.rs/), or `mise use -g rust@latest`)
- **Linux only**: ALSA development headers (add GTK 3 and WebKitGTK 4.1 for `musicGUI`)
  ```bash
  sudo pacman -S --needed base-devel pkgconf alsa-lib                  # Arch / Omarchy
  sudo apt-get install -y build-essential pkg-config libasound2-dev    # Debian / Ubuntu
  sudo dnf install -y gcc gcc-c++ make pkgconf-pkg-config alsa-lib-devel # Fedora
  ```
- **Windows only**: the Visual Studio C++ build tools. Rust's default Windows
  target links with MSVC's `link.exe`, and `rustup` does **not** install it:
  ```powershell
  winget install --id Microsoft.VisualStudio.2022.BuildTools --override "--wait --quiet --add Microsoft.VisualStudio.Workload.VCTools --includeRecommended"
  ```
  Then open a new terminal. (Alternatively, `rustup default stable-gnu` uses a
  toolchain that needs no Visual Studio.)

### Build Steps

Clone, then run the build. The same command works on Linux, macOS and Windows:

```bash
git clone https://github.com/iamteedoh/musicTUI.git
cd musicTUI

go run ./tools/build          # -> dist/musicTUI (audio engine embedded)
go run ./tools/build test     # go test ./...  +  cargo test
go run ./tools/build clean
```

On Linux and macOS, `make build`, `make test` and `make clean` are equivalent
wrappers. Windows has no `make`, so use `go run ./tools/build` directly.

> **Don't use a bare `go build`.** It compiles the Go code but not the Rust
> audio engine, so the resulting binary starts up with
> `Warning: player-bridge not found. Audio playback disabled.` and reports
> **No audio engine available** when you press play. `go run ./tools/build`
> builds the bridge, embeds it, and stamps the version so `musicTUI --version`
> names the exact commit.

`make install` copies the binary to `~/.local/bin` (Unix only). Release
packaging and cross-platform archives are handled by CI, not this script.

---

## Testing and Smoke Checks

From the repository root:

```bash
go test ./...
cd bridge
cargo test
```

If your environment blocks the default Go build cache, point it at a
writable directory:

```bash
GOCACHE=/tmp/musicTUI-go-build-cache go test ./...
```

For manual verification, use the checklist in
[`docs/SMOKE_TEST.md`](docs/SMOKE_TEST.md).

---

## Importing from YouTube Music

musicTUI can import your YouTube Music playlists into your Spotify library
as new playlists. Existing Spotify playlists are not touched.

Open the **Import** screen from the navigation tabs.

### One-time setup

The import flow runs entirely on your computer, but it needs OAuth
credentials for Google Cloud and Spotify. The in-app setup wizard walks
through creating those apps and saving the values locally.

1. Open **Import**.
2. Press **Enter** on the setup screen.
3. Follow the wizard to create/verify your Google Cloud project, enable
   YouTube Data API v3, configure OAuth, and choose whether to reuse your
   playback Spotify app or create a dedicated import app.
4. Paste the requested client values into the wizard. Do not paste real
   credentials into shared docs, tickets, screenshots, or logs.
5. Press **Enter** to return to Import.

### Running an import

1. Press **Enter** on the Import screen.
2. Your browser opens for YouTube authorization, then Spotify authorization
   if needed.
3. After both services are connected, musicTUI reads your YouTube Music
   library summary.
4. Press **Enter** again to start creating Spotify playlists.

Tokens and import logs are stored locally under the musicTUI config/cache
directories. Do not share token files or logs that contain account-specific
details.

> Note: `page/apple-auth/` is a static helper page from earlier Apple Music
> exploration. Apple Music import is not currently wired into the TUI.

---

## Roadmap

Planned features for future releases:

- **Local Music Playback Support**

---

## Support the Project

musicTUI is free software built in my spare time. If it's useful to you, consider supporting development:

- ❤ [GitHub Sponsors](https://github.com/sponsors/iamteedoh)
- 🧡 [Patreon](https://patreon.com/iamteedoh)
- ☕ [Buy Me a Coffee](https://buymeacoffee.com/iamteedoh)

Stars, bug reports, and ideas in Discussions are just as appreciated!

## License

This project is licensed under the [GNU Affero General Public License v3.0](LICENSE) or later.

---

Made with music in mind.
