# musicTUI

[![CI](https://github.com/iamteedoh/musicTUI/actions/workflows/ci.yml/badge.svg)](https://github.com/iamteedoh/musicTUI/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-AGPL--3.0-blue)](LICENSE)
[![GitHub Sponsors](https://img.shields.io/badge/GitHub%20Sponsors-%E2%9D%A4-ea4aaa?logo=githubsponsors)](https://github.com/sponsors/iamteedoh)
[![Patreon](https://img.shields.io/badge/Patreon-support-f96854?logo=patreon)](https://patreon.com/iamteedoh)
[![Buy Me a Coffee](https://img.shields.io/badge/Buy%20Me%20a%20Coffee-support-ffdd00?logo=buymeacoffee&logoColor=black)](https://buymeacoffee.com/iamteedoh)

> [!IMPORTANT]
> **Contribution & Maintenance Policy:** This project is solo-maintained on a best-effort basis.
> - **Bug fixes only:** Pull requests are only accepted for bugs that have a **confirmed** GitHub Issue first.
> - **Feature requests:** Share ideas in [GitHub Discussions (Ideas)](https://github.com/iamteedoh/musicTUI/discussions/categories/ideas) — unsolicited feature PRs will be closed without review.
> - **Want custom features?** Forking under the AGPLv3 license is welcomed and encouraged (forks are self-supported).
>
> Please read [CONTRIBUTING.md](CONTRIBUTING.md) before opening an issue or pull request.

Play Plex and Spotify from the terminal with **musicTUI** or from the [Linux desktop with **musicGUI**](#musicgui-on-linux). Both players share your library connections, queue, listening position and equalizer.

![musicTUI — Mariposa visualizer in Ghostty with a demo track](docs/musicTUI_gh.png)

---

## Table of Contents

- [Features](#features)
- [What You Need Before Starting](#what-you-need-before-starting)
- [Installation](#installation)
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

- **Plex playback** — connect directly to your server, choose a music library or folder, and filter by track, artist or album. No Spotify account required.
- **Spotify playback** — stream your library, search the Spotify catalog, and control playback entirely from the terminal (Premium required for audio).
- **Resume listening** — return to your selected track and playlist, then press **Space** to continue from your last playback position.
- **Listening view** — press **v** for a borderless player, **m** to cycle through 14 visualizers and **f** to fill the terminal with the scene.
- **Live lyrics** — follow centered lines, timed words when supplied, and adjust the saved timing in 100 ms steps.
- **Album artwork** — the current cover rendered right in your terminal. **Pixel-perfect** in [kitty](https://sw.kovidgoyal.net/kitty/), [Ghostty](https://ghostty.org), **iTerm2**, and sixel terminals (Windows Terminal, Konsole, WezTerm, …); high-detail character art everywhere else. See [Album Artwork](#album-artwork).
- **Full library & playlist management** — browse, search, and create / edit / delete / reorder playlists, move tracks between them, and clean up duplicate or empty playlists.
- **Library import** — bring your playlists and liked songs over from **YouTube Music** and **Apple Music**.
- **Media-key support** (Linux / D-Bus) plus a fast, fully keyboard-driven UI.
- **Single self-contained binary** — the audio engine is embedded; nothing else to install.

---

## What You Need Before Starting

1. **A music source** — a Plex server with a music library, Spotify Premium for Spotify streaming, or both.
2. **A computer** running Linux, macOS, or Windows.
3. **A terminal** — The built-in terminal app on your computer works fine.

That's it. No programming experience needed.

---

## Installation

### Download (Recommended)

This is the easiest way. You download the app and run it — no compiling, no setup tools.

1. Go to the [Releases page](https://github.com/iamteedoh/musicTUI/releases/latest).
2. Download the file for your system:
   - **Linux (Intel/AMD, most PCs)**: `musicTUI-linux-amd64.tar.gz`
   - **Linux (ARM — Raspberry Pi 4/5, ARM servers)**: `musicTUI-linux-arm64.tar.gz`
   - **Mac (Apple Silicon / M1-M4)**: `musicTUI-darwin-arm64.tar.gz`
   - **Mac (Intel)**: `musicTUI-darwin-amd64.tar.gz`
   - **Windows**: `musicTUI-windows-amd64.zip`

3. Extract the downloaded file:

   **Linux / Mac** — open a terminal and run:
   ```
   tar xzf musicTUI-*.tar.gz
   ```

   **Windows** — right-click the `.zip` file and select "Extract All."

4. You will have a single file: `musicTUI` (or `musicTUI.exe` on Windows). The audio engine is embedded inside — no extra files needed.

5. (Optional) Move it to a folder in your system PATH so you can run `musicTUI` from anywhere:

   **Linux / Mac**:
   ```
   mkdir -p ~/.local/bin
   mv musicTUI ~/.local/bin/
   ```

   **Windows**: Move the file to a folder like `C:\Users\YourName\bin\` and add that folder to your PATH in System Settings.

### Build from Source

If you prefer to build the app yourself, see [Building from Source (Detailed)](#building-from-source-detailed) at the bottom of this document.

---

## musicGUI on Linux

The desktop player is a separate source build. The default build still produces
musicTUI and requires no desktop libraries. For musicGUI, install a current Go
toolchain (see `go.mod`), stable Rust with Cargo, Make, a C compiler, pkg-config,
ALSA, OpenSSL, GTK 3 and WebKitGTK 4.1 development files. On Arch or Omarchy the
native packages are `base-devel alsa-lib openssl gtk3 webkit2gtk-4.1`. On Debian
or Ubuntu use `build-essential pkg-config libasound2-dev libssl-dev libgtk-3-dev libwebkit2gtk-4.1-dev`.

```bash
make gui             # or go run ./tools/build gui
./dist/musicGUI
make install-gui     # optional per-user binary, launcher and icon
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
a time. Both players accept `--config-dir` for separate profiles. Rebuild the
GUI to update it. The built-in release updater is for the terminal player.

### Desktop listening tools

- The palette button shows the current theme and cycles through all 14 options. Right-click it or press Down while it has focus to choose directly. The hero, visualizer and equalizer use the same palette. Under **Settings → Sidebar sources**, hide unused services or choose **Show all**. Your connections, playlists and downloads stay in place. The activity button toggles local audio meters, energy history and listening time. Fullscreen adds more readings when there is room. The meters send no analytics.
- In **Lyrics**, the controls stay above the scrolling words. Use the arrows to delay or advance by 100 ms. Click the readout to reset. The displayed timing includes a 250 ms desktop lead over the offset shared with musicTUI.
- **DJ Automix** draws up to 50 Plex tracks. Filter by genre, release year, decade or a combination. Set an overlap of 2–12 seconds. Starting a mix replaces the shared queue after confirmation. Fades are active for the current desktop mix.
- **Radio** searches [Radio Browser](https://www.radio-browser.info/) by station or genre and accepts direct public stream URLs. **Podcasts** accepts public RSS feeds and searches the Apple podcast directory. Select a station or show to see its artwork, description and available details. Preview recent episodes before subscribing. The directory and RSS feed can report different totals. My shows lists up to 250 episodes per feed, with live items first. Download individual episodes or enable **Auto** per show to save its latest episode on launch and every 30 minutes while running. Downloads are limited to 512 MiB each. They remain in the profile's private `listening` directory until removed. Keep this directory private because it contains feed URLs.
- **Library** keeps Plex Music, Liked songs, Playlists, Podcasts and Import together. **Streaming** contains Spotify, Radio, YouTube Music, Pandora, SoundCloud, TIDAL and iHeartRadio. Use Spotify to search its catalog.
- Install **FFmpeg** for native radio, podcasts, iHeartRadio and public music streams. For YouTube and SoundCloud, install a current [yt-dlp](https://github.com/yt-dlp/yt-dlp#dependencies) with its JavaScript components and Node.js or Deno. For song and album metadata, install [ytmusicapi](https://ytmusicapi.readthedocs.io/) from your distribution or run `make install-ytmusic` with Python 3 and venv. This optional helper runs in its own environment. Regular YouTube search is the fallback.
- Under **YouTube Music**, search by song or artist, paste a track link, or choose **Import music**. The guide also opens from **Library → Import → Import to musicGUI**. An existing read-only YouTube import connection can list playlists you own.
  - **Already in musicGUI** lists pinned and connected playlists. Open a saved playlist directly or select it in the guide. If access fails, choose **Open playlist**. For a private playlist you own, use **Edit playlist → Privacy → Unlisted → Save** in YouTube Music. Return to musicGUI and choose **Retry**. The existing link still works. [Anyone with the link can view an unlisted playlist](https://support.google.com/youtube/answer/3127309?hl=en).
  - **New playlist** opens your [YouTube Music playlists](https://music.youtube.com/library/playlists) with **Open playlists**. Select the playlist, paste its browser address into musicGUI and choose **Import playlist**. **Share → Copy** is another way to get a public or unlisted link. If you already searched by playlist link, choose **Save playlist** in the results without pasting it again.
  - **Songs** accepts one track link per line. **Takeout CSV** reads a playlist’s `-videos.csv` from [Google Takeout](https://takeout.google.com/) so the original playlist can stay private. Both require `make install-ytmusic` or the equivalent system package and save a local track list without downloading audio or syncing future changes. Import up to 250 songs at once, with a 512 KiB limit on the file.
- **Lyrics** in Now playing automatically looks up YouTube Music and SoundCloud songs on [LRCLIB](https://lrclib.net/) by title, artist, duration and album when available. Matched lyrics follow playback when timestamps exist. Plain text appears if that’s the only match.
- **SoundCloud** accepts searches, public tracks and set links. **iHeartRadio** searches live stations. Select a result to play through **Now playing**, the EQ, visualizers and meters. **End stream** returns to your saved music queue. Press Play to resume.
- If a YouTube Music or SoundCloud song cuts out early, musicGUI tries once to reconnect where playback stopped. If that fails, the queue stays open. Press **Play** to retry or **Next** to skip the song. After the last song, **Play** replays it and **End stream** returns to your saved queue.
- These are unofficial public integrations. Only use streams you have permission to play. Review the [YouTube terms on automated access](https://www.youtube.com/static?template=terms) before use. Availability depends on the service, region and installed tools. Music streaming uses no sign-in, browser cookies or subscription access. Private playlists and protected tracks cannot be streamed. Starting or seeking can take several seconds.
- **Pandora and TIDAL** use their own players inside the Linux window. Their audio stays outside the native EQ, visualizer and Automix. Click **← musicGUI** or press **Ctrl+W** to close the player. Install `gst-plugins-good gst-libav` on Arch or `gstreamer1.0-plugins-good gstreamer1.0-libav` on Debian or Ubuntu. Sign-in, region and playback restrictions vary. [TIDAL lists Linux as unsupported](https://support.tidal.com/hc/en-us/articles/115005872445-System-Requirements). The service players have separate site data in the private `listening/players` directory.

### Desktop shortcuts and visualizers

- Press **/** to search, **j** or **k** to move, **Enter** to play and **.** for track actions.
- Press **Space** to pause, **q** for the queue and **l** for lyrics. Click a timed line to seek.
- Press **v** to expand the visualizer. Choose among 14 scenes by name, press **b** for Mariposa, **l** for synced captions or **f** to hide the controls. **F11** toggles fullscreen and **Esc** goes back.
- Click the response button beside the scene name or press **Shift+V** to cycle through five modes. The GUI remembers your choice across all 14 scenes.
  - **Blend** keeps the full mix moving and adds a warm vocal trace over all 14 scenes.
  - **Vocal focus** makes the vocal trace larger and dims the backing animation. Between phrases the trace fades away while the beat and spectrum keep moving.
  - **Rhythm only** follows low drum hits, snares and cymbals. Liquid and Oscilloscope trace recent drum hits. Sharp consonants can sometimes register as percussion.
  - **Beats only** pulses with the kick drum and ignores the snare and cymbal signals. Strong bass notes can also trigger a pulse. Liquid and Oscilloscope mirror the kick on both traces.
  - **Original** keeps the full-mix animation without vocal highlights. This was previously called **Vocals off**.

  The player estimates vocals and percussion from the mixed track. The warm trace follows short spoken or rapped syllables as well as sustained singing. Soft or off-center vocals can be missed, and some instruments can still resemble a voice. These settings only change the visualizer. Playback and EQ stay the same.
- **Settings → Volume-reactive visualizers** is on by default. Quieter volume softens motion and brightness across all five modes. Mute stops animation until you unmute. Turn the switch off to restore the original response. The GUI remembers your choice.

  Drag **Visual intensity** to preview your current scene at the same listening volume. **0%** holds a still frame, **100%** is the default and **200%** gives the strongest response. Use the reset arrow to return to 100%. The slider changes only the visuals. Turning the switch off keeps your saved intensity for next time.

  On Linux, the GUI follows the player slider and the default output's volume and mute through `pactl` (PulseAudio or PipeWire's PulseAudio service). With only `wpctl` available it checks the WirePlumber output once a second during playback. Without either tool it follows the player slider alone. This feature never adjusts your system volume.
- Choose one of ten EQ presets or Flat, drag any of the ten bands by up to 12 dB, or double-click a band to reset it. Bypass keeps the curve. The terminal's **Settings → Equalizer** cycles presets.
- Press **?** for more shortcuts and **Ctrl+Q** to quit.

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

Plex playback streams original files through the embedded decoder. FLAC, MP3, AAC/ALAC in M4A, Ogg Vorbis and PCM WAV are supported. There is no server-side transcoding. Plex browsing is read-only. Playlist editing and imports apply to Spotify.

## Setting Up Spotify

For Spotify playback, create a Spotify Developer App to authorize access to your music.

### Step 1: Create a Spotify Developer App

1. Open your web browser and go to: **https://developer.spotify.com/dashboard**
2. Log in with your Spotify account.
3. Click **"Create App"**.
4. Fill in the form:
   - **App name**: `musicTUI` (or any name you like)
   - **App description**: `Terminal music player`
   - **Redirect URIs**: Type `http://127.0.0.1:8888/callback` and click **Add**
   - **Which APIs?**: Check **Web API**
5. Click **Save**.
6. On the app page, you will see your **Client ID** — a long string of letters and numbers. Copy it. You will need it in a moment.

> **Important**: You do NOT need the Client Secret. musicTUI uses a secure method (called PKCE) that does not require it.

### Step 2: Add Your Account to the App

While your app is in "Development mode" (the default), you must add your Spotify account as an authorized user.

1. On your app page in the Spotify Dashboard, click the **"User Management"** tab.
2. Click **"Add User"**.
3. Enter the **email address** linked to your Spotify account.
4. Wait a few minutes for it to take effect.

> Without this step, the app can connect but some features (like viewing playlist tracks) may not work.

### The app walks you through this automatically

You don't actually need to read the steps above in detail — on first launch, musicTUI runs a built-in onboarding wizard that walks you through creating the Spotify developer app, adds your account, and asks you to paste the Client ID. Just launch it:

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

- Press **Esc** to skip the wizard — you can re-open it later by pressing **Ctrl+L** on the Home screen.
- Press **Ctrl+L** after setup to re-authenticate if your session expires.

---

## Getting Around the App

### The Screen Layout

The top row holds the navigation tabs. Your library, playlists or search results fill the main area. Wide terminals show the cover, artist, spectrum and live lyrics alongside the list. Playback time, volume and shortcuts stay at the bottom.

### Moving Between Panels

Use **↑** and **↓** to move the highlight. Libraries and playlists show one song per row. The songs stay in place until you cross the first or last visible row. The next page starts with the next song in order. A blank line separates the last song from the shortcut legend. The selected row and shortcut keys use soft tints based on your theme and terminal background.

- Press **←** from a song list to focus the tabs. Use **←** / **→** or **j** / **k** to choose a tab and **Enter** to open it.
- Press **→** from a song list to browse the queue. **←** takes you back. On a narrow screen the queue uses the full width.
- **Tab** and **Shift+Tab** cycle focus. Search uses **Tab** to switch between its input and results. Settings uses the arrows to adjust values.

### Resume listening

Quit with **q** outside a text field or **Ctrl+C**. Open the same profile and press **Space** to continue from the saved time. The player waits for you to start playback. **Enter** plays the selected song, which can be different from the one you were listening to.

musicTUI remembers your Plex filter and selected track, your open Plex or Spotify playlist, your Liked Songs selection, and the playback queue. It matches songs by ID so a reordered library can still open on the right song. A missing Plex song is skipped when rebuilding the queue. If the playing song is gone, choose another.

The local `session.json` file in the configuration directory contains listening history, including the filter text and Spotify queue metadata. It excludes service tokens and Plex media paths. To forget the saved position, close musicTUI and remove that file. Each `--config-dir` has its own history.

---

## Playing Music

### Playback Controls

| Key | What It Does |
|-----|-------------|
| **Space** | Play or pause the current track |
| **n** | Skip to the next track |
| **p** | Go back to the previous track |
| **Enter** | Play the selected track (in Liked Songs, Search results, Playlist, or Queue) |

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

> **Where is the "Liked Songs" playlist?** On spotify.com, Liked Songs is presented as if it were a playlist — but in Spotify's API it isn't one, so it can never appear in the playlists list. Open it from the Liked Songs tab.

- **j** / **k** — Scroll through your tracks
- **Enter** — Play the selected track and keep upcoming songs
- **a** — Add to the queue. **S** saves to a playlist.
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

> **Why do I see fewer playlists than on spotify.com?** Spotify's API does not expose **Spotify-created playlists** — Discover Weekly, Release Radar, Daily Mixes, Blends, and editorial lists like Today's Top Hits — to third-party apps (removed for development-mode apps in November 2024). musicTUI shows every playlist the API provides: the ones you own or follow from other users. **Liked Songs** isn't a playlist in the API either — it has its own **Liked Songs** entry in the navigation tabs.

### Creating a Playlist

1. Navigate to any playlist in the **Playlists** tab.
2. Press **c**.
3. A popup appears with two fields:
   - **Name** — Type the playlist name (required)
   - **Description** — Press **Tab** to switch to this field (optional)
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

Synced lyrics stay on a fixed page as the highlight moves down. The final line stays in place until the next line’s timestamp. When there is room, a few finished lines remain above the new highlight so you can pick it up near the middle of the panel. The word highlight follows embedded timestamps when available. For line-only lyrics, musicTUI estimates the timing from word length and the time between lines.

Press **l** to toggle inline lyrics or choose **Lyrics** in the navigation tabs. Timed lyrics follow the confirmed playback position, including individual words when the file contains word timestamps. If the highlight is late, press **]** to advance it by 100 ms. If it is early, press **[** to delay it by 100 ms. **Backslash** resets both timing controls. Check a few lines before adjusting again.

Use **{** and **}** only for large changes. They delay or advance the highlight by the median spacing between sung lines, which can be several seconds and changes with each song. Tracks without usable intervals take only the millisecond adjustment. The player saves both settings across songs and restarts as `lyrics_line_offset` and `lyrics_offset_ms` in `config.toml`. New profiles start at zero. In the Lyrics panel, use **j** and **k** to scroll plain text.

When Plex has timed lyrics, musicTUI uses them first. If Plex has only plain text, you can read it while the player looks for timestamps. For missing or untimed lyrics, musicTUI sends the title, artist, album and duration to LRCLIB. If the album lookup has no timing, the player also checks other releases with the same title and artist and a duration within two seconds. Set `MUSICTUI_PLEX_LYRICS=local` to keep Plex metadata local and use only lyrics supplied by Plex.

**Plain lyrics** means the available text has no timing. Open the **Lyrics** tab and use **↑** and **↓** to read it. Press **Ctrl+R** to retry a missing or untimed result while the lyrics are visible. See [adding local lyrics to Plex](https://support.plex.tv/articles/215916117-adding-local-lyrics/).

---

## Album Artwork

The listening view uses native album artwork on supported Kitty, Sixel and iTerm2 terminals when there is room. Text-only terminals use a clean song header. The library can still show a larger character rendering of the cover.

The library previews the selected cover while playback is idle. Once a song is loaded, the cover follows the playing song.

- **Pixel-perfect (the real cover image)** — in terminals that support the kitty graphics protocol's Unicode placeholders: [kitty](https://sw.kovidgoyal.net/kitty/) and [Ghostty](https://ghostty.org). Detected automatically. Here's what to expect in Ghostty:

  ![Full-resolution demo artwork in Ghostty](docs/artwork_ghostty.png)

- **Pixel-perfect via sixel** — in terminals that speak sixel graphics: **Windows Terminal 1.22+**, WezTerm, xterm (`-ti vt340`), mintty, foot and **Konsole**. Also detected automatically, so Windows gets the real cover rather than character art.

- **Pixel-perfect in iTerm2** — via iTerm2's own [inline images protocol](https://iterm2.com/documentation-images.html) (`OSC 1337 File=`). iTerm2 answers the kitty graphics query without rendering the placeholders musicTUI uses, and reports no usable cell size for sixel — so it gets its native protocol instead, which sizes images in character cells and needs neither.

- **Character art** — everywhere else (Terminal.app, Warp, tmux, and any terminal that answers neither probe): the cover is drawn with colored block elements, each cell chosen by error minimization for the closest possible match. Character art is inherently limited by the terminal's cell grid.

Detection asks the terminal directly (a kitty graphics query plus the Primary Device Attributes reply, where sixel is attribute `4`) rather than guessing from `$TERM`. Sixel additionally needs the terminal to report its cell size in pixels; if it won't, musicTUI falls back to character art rather than misplacing the image. iTerm2 is the exception: it names itself (`TERM_PROGRAM`, or `LC_TERMINAL` over ssh) and is routed to its native protocol.

Run `musicTUI --caps` inside a terminal to see exactly what it reports and which renderer that selects.

> **Note on Konsole.** Konsole answers the kitty graphics query affirmatively because it implements image *transmission*, but it has no support for the protocol's Unicode placeholders — the part that binds an image to a rectangle of cells. It therefore uses the sixel path, which it does implement fully. iTerm2 answers the same query the same way with the same gap — it uses its native inline-image protocol instead.

Override auto-detection with `MUSICTUI_ARTWORK` when launching:

| Value | Renderer |
| --- | --- |
| `kitty` | Force pixel graphics via kitty Unicode placeholders |
| `sixel` | Force pixel graphics via sixel |
| `iterm2` | Force pixel graphics via iTerm2 inline images |
| `blocks` | Force block-element character art (the universal fallback) |
| `braille` | Braille-over-background character art — finer dots, more texture; some prefer it |

Inside `tmux`, both pixel paths are disabled (the escapes would need passthrough wrapping) and character art is used.

### Debugging artwork

Two tools exist for the "one specific cover never renders" class of problem (seen in Ghostty's kitty tier, where most covers work but the odd one stays blank):

- **`MUSICTUI_ARTWORK_DEBUG=1 musicTUI`** — logs every artwork decision to `<cache>/musicTUI/artwork-debug.log` (set the variable to a file path to log elsewhere; `musicTUI --caps` prints the active destination). The log records which renderer was chosen and why, and for every kitty transmit: the cover's URL, image id, PNG/base64 size, chunk count and placement grid — plus any encode failure that fell back to block art. The app can't show any of this on screen: it *is* the screen.

- **`musicTUI --artwork-probe [FILE|URL]`** — the terminal's side of the story. The app must send kitty graphics escapes with responses suppressed (`q=2` — a reply would land in the input stream as keystrokes), so a terminal that rejects a cover rejects it *silently*. The probe replays the exact same pipeline — same PNG encode, chunking, image id and virtual placement — outside the TUI with responses enabled, and prints the terminal's verdict (`OK`, or the rejection reason like `EFBIG`/`ENODATA`). On success it also prints a real placeholder grid, so you can tell "transmit rejected" apart from "transmit fine but placeholders don't render". With no argument it sends a generated cover-sized test image, which separates "this terminal's kitty pipeline is broken" from "this particular cover is rejected".

The two compose: run the app with `MUSICTUI_ARTWORK_DEBUG=1`, play the track whose cover is missing, copy its URL out of the log, then `musicTUI --artwork-probe <that URL>` in the same terminal.

---

## Audio Visualizer

Press **v** during playback for a borderless listening view with the cover, track details and live lyrics. Press **f** for the animation alone, then **f** again to bring the text back. **m** moves forward through the scenes and **M** moves back. **Esc** returns to the browser. The browser keeps your selected scene until you quit.

**Mariposa** opens first. The song determines the veins in a pair of luminous wings. Bass opens the wings, high frequencies lift the scales and each band shapes a different point along the edge. The colors come from the album cover, with a teal and violet palette for monochrome or missing covers. Press **b** inside the listening view to return to Mariposa.

| Key in listening view | Scene | What to look for |
| --- | --- | --- |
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
| `MUSICTUI_VIZ_SMOOTHING` | `32` | Motion smoothing (0–100). Lower = snappier/twitchier, higher = smoother/floatier. |
| `MUSICTUI_VIZ_GAIN` | `2.0` | Peak height. Higher = taller bars. |
| `MUSICTUI_VIZ_DYNRANGE_DB` | `60` | Contrast. Higher = spikier (low floor); lower = fuller/more body. |
| `MUSICTUI_VIZ_DELAY_MS` | `0` | Sync offset (ms) between the visuals and the audio you hear. **Increase** if the visualizer runs ahead of the beat; **decrease** if it lags behind. |

Example — a taller, snappier visualizer:

```
MUSICTUI_VIZ_GAIN=2.5 MUSICTUI_VIZ_SMOOTHING=12 musicTUI
```

The old 260 ms default compensated for decoder buffering. If you previously set an override, start again at zero. Bluetooth and audio device buffers can still delay what you hear. Increase the delay in small steps up to 2,000 ms if the display leads the sound.

---

## Settings

Select **Settings** from the navigation tabs.

| Setting | What It Does |
|---------|-------------|
| **Theme** | The color palette. **Auto** (the default) reads your terminal's background color and picks a dark, medium, or light palette to match — the row shows what it chose, e.g. `Auto — Nord`. Step through Auto and the 13 built-in themes with **Enter** / **→**, or back with **←**; the new palette applies instantly. |
| **Check for duplicate playlists on startup** | When On, the app checks for duplicate and empty playlists each time you open it. Toggle with **Enter**. |

Settings are saved automatically and persist between sessions.

---

## Media Keys (Linux)

On Linux, if your keyboard has media playback buttons (Play/Pause, Next, Previous, Stop), musicTUI supports them automatically through the MPRIS standard.

| Media Key | What It Does |
|-----------|-------------|
| Play/Pause button | Toggle play/pause |
| Next Track button | Skip to next track |
| Previous Track button | Go to previous track |
| Stop button | Stop playback |

This also works with the `playerctl` command-line tool:
```
playerctl --player=musicTUI play-pause
playerctl --player=musicTUI next
```

> Media keys are only supported on Linux with D-Bus. On macOS and Windows, use the in-app keyboard shortcuts instead.

---

## Configuration File

musicTUI stores its configuration at the OS user config directory:

- **macOS**: `~/Library/Application Support/musicTUI/config.toml`
- **Linux**: `~/.config/musicTUI/config.toml`
- **Windows**: `%APPDATA%\musicTUI\config.toml`

Point `--config-dir` (or `MUSICTUI_CONFIG_DIR`) at another directory to use a
separate profile. Its config, saved credentials and import tokens are all kept
there, so aiming it at an empty directory gives you a clean first run — the
setup wizard — without disturbing your real configuration:

```bash
musicTUI --config-dir /tmp/musictui-test
```

Here is a complete example with all available options:

```toml
# Visual theme. "auto" (the default) matches your terminal's background:
# it picks a dark, medium, or light palette so text stays legible whatever
# colors your terminal uses. Or pin one of the built-in themes —
#   dark:   "nord", "dracula", "catppuccin", "gruvbox", "tokyo_night"
#   medium: "solarized", "everforest", "rose_pine_moon", "monokai_pro"
#   light:  "solarized_light", "catppuccin_latte", "gruvbox_light", "github_light"
# You can also switch themes live from the Settings screen inside the app.
theme = "auto"

# Default playback volume (0-100)
volume = 75

# Check for duplicate/empty playlists on startup
check_duplicates = true

[spotify]
client_id = "your_client_id_here"
```

---

## Keyboard Shortcuts Reference

### Common shortcuts

Hold **Shift** for uppercase letters. While typing, letters go into the text field.

| Key | Action |
|-----|--------|
| **.** | Show actions for the current selection |
| **?** or **F1** | Keyboard help |
| **F2** | Playlists |
| **F3** or **Shift+Q** | Open or close the [queue](#the-queue) |
| **Ctrl+C** | Quit |
| **q** | Quit outside text fields |
| **P** or **Ctrl+P** | Open Plex |
| **v** | Open or close the listening view |
| **m** / **M** | Next or previous visualizer in listening view |
| **1–9**, **0**, **b** | Jump to a numbered scene or Mariposa in listening view |
| **f** | Hide or restore all text and artwork in listening view |
| **[** / **]** | Delay or advance lyrics by 100 ms |
| **{** / **}** | Delay or advance lyrics by about one line |
| **Backslash** | Reset lyric timing |
| **Ctrl+L** | Log in to Spotify / re-open setup wizard |
| **Ctrl+U** | Clear search or Plex input, or install an available update outside text fields |
| **Tab** | Move focus forward |
| **Shift+Tab** | Move focus back |
| **/** | Filter Plex Music or open Spotify Search |
| **Space** | Start queue, pause or resume |
| **n** | Next track |
| **p** | Previous track |
| **+** / **=** | Volume up |
| **-** | Volume down |
| **s** | Shuffle upcoming songs once |
| **r** | Cycle repeat mode |
| **l** | Toggle inline lyrics |
| **Ctrl+R** | Retry missing or untimed lyrics |

### Navigation

| Key | Action |
|-----|--------|
| **j** / **Down** | Move down |
| **k** / **Up** | Move up |
| **Enter** | Select / Play |
| **Esc** / **h** | Go back |
| **Left** / **Right** | Switch tabs or move between the list and the queue |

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

- **Terminal** — remove the quarantine attribute:
  ```
  xattr -d com.apple.quarantine /path/to/musicTUI
  ```
- **Finder** — right-click the `musicTUI` binary → **Open** → **Open** again in the confirmation dialog. macOS remembers this decision.

### "Not connected — press Ctrl+L to log in"
You need to log in. Press **Ctrl+L** and complete the Spotify login in your browser.

### "Not set up — press Ctrl+L to enter your Spotify Client ID"
You haven't configured a Client ID yet. Press **Ctrl+L**, paste your Client ID into the popup, and press **Enter**. See [Setting Up Spotify](#setting-up-spotify) if you don't have one yet.

### "Session expired — press Ctrl+L to re-authenticate"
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

The log captures everything the audio bridge writes to stderr — librespot auth errors, audio device failures, and so on. Share the last ~30 lines if you report an issue.

Common causes:
- **No Spotify Premium** — third-party clients cannot stream audio on Free accounts. This is a Spotify restriction, not a musicTUI bug.
- **No working audio output device** — librespot will fail to initialize if no default output device is available.
- **Permissions (macOS)** — on first launch, macOS may need to grant the binary permission to access audio output.

### Media keys don't work
Media keys only work on Linux with D-Bus. On macOS and Windows, use the in-app keyboard shortcuts.

---

## Building from Source (Detailed)

### Prerequisites

- **Go** 1.22 or newer — [Download Go](https://go.dev/dl/)
- **Rust** 1.70 or newer — [Install Rust](https://rustup.rs/)
- **Linux only**: `libasound2-dev` package (for audio support)
  ```
  sudo apt install libasound2-dev    # Debian/Ubuntu
  sudo dnf install alsa-lib-devel    # Fedora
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
