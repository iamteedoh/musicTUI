# musicTUI Smoke Test Checklist

Use this checklist before closing reliability, onboarding, UI, playback, import, or release-readiness work. Run from a macOS terminal unless a step says otherwise.

## Automated Checks

From the repository root:

```bash
go test ./...
cd bridge
cargo test
```

If the Go build cache is blocked by a restricted environment, run:

```bash
GOCACHE=/tmp/musicTUI-go-build-cache go test ./...
```

## Build Check

```bash
make build
./dist/musicTUI
```

Expected:

* `dist/musicTUI` exists.
* The app opens in the terminal alt screen.
* If no Spotify client ID is configured, the onboarding wizard opens.
* If a client ID is configured, the app opens to Home and attempts cached auth.

## First-Run Onboarding

To test without touching your real config, use a temporary HOME:

```bash
tmp_home="$(mktemp -d)"
HOME="$tmp_home" ./dist/musicTUI
```

Expected:

* The Spotify setup wizard appears.
* Arrow keys or Enter advance steps.
* `O` on the dashboard step opens the Spotify dashboard or leaves the URL visible if browser launch fails.
* Final step rejects an empty Client ID.
* Esc skips the wizard and Home says setup is still needed.

## Existing Config Startup

Use your normal terminal environment:

```bash
./dist/musicTUI
```

Expected:

* The app starts without panics.
* Home shows either connected Spotify status or a clear re-auth/setup prompt.
* `Ctrl+L` opens the Spotify auth flow.
* `?` opens help and `?` or Esc returns to the previous view.

## Navigation and Layout

Inside the app:

* Use `j`/`k` to move through sidebar navigation.
* Use Tab and Shift+Tab to cycle Sidebar, Content, and Right panels.
* Resize the terminal narrower and wider.

Expected:

* Focus border changes are visible.
* Panel borders do not visibly break.
* Text truncates rather than spilling into adjacent panels.
* Status messages are capped to the center panel width.

## Spotify Library, Search, and Playlists

With a configured Spotify account:

* Open Library. Confirm saved tracks load and pagination continues near the bottom.
* Press `/`, search for a known artist or track, and press Enter.
* Drill into an artist, then an album, then tracks.
* Open a playlist from the sidebar and confirm tracks load.

Expected:

* Loading and error states are readable.
* Enter on a track starts queue playback.
* `a` opens the add-to-playlist picker where supported.
* Removing or moving playlist tracks asks for confirmation where destructive.

## Terminal artwork and progress

Run the following in the terminal you want to check. The probes work without an account.

```bash
./dist/musicTUI --caps
./dist/musicTUI --artwork-probe
MUSICTUI_ARTWORK=mosaic ./dist/musicTUI --artwork-probe
MUSICTUI_ARTWORK=blocks ./dist/musicTUI --artwork-probe
MUSICTUI_ARTWORK=braille ./dist/musicTUI --artwork-probe
```

* Check that the sun is round, the mountains are visible and the prompt returns below the picture. Watch for stray escape sequences or missing glyphs.
* In Alacritty, expect `braille (2×4 dot grid)` from `--caps`. Compare a dark photograph, a light cover and a design with fine colored lines. The dots should be regular across the image, with no empty glyph boxes. Repeat with `NO_COLOR=1` and check the shapes are still visible.
* Compare a portrait and a cover with thin lettering using `./dist/musicTUI --artwork-probe FILE` and the same command with `MUSICTUI_ARTWORK=blocks`. Check that strokes stay separate and flat areas have no bright seams. Try an odd cell size such as 7×17 pixels. A wide plain border may narrow in Braille or mosaic mode. A mark near any edge should stay visible.
* Run `MUSICTUI_ARTWORK=braille ./dist/musicTUI` and select a track with separated artist and album lettering on a plain cover. Use the player for this check because the probe has no track metadata. Check that matched words are legible, that their colors follow the original print and that nearby logos remain visible. Zoom in and back out. Switch to a different track and check that no lettering carries over. With `MUSICTUI_ARTWORK=blocks`, expect just the pixel drawing.
* In foot, check native Sixel and repeat with `MUSICTUI_ARTWORK=braille ./dist/musicTUI`. Inside tmux or screen, expect the dot grid automatically. Try `MUSICTUI_ARTWORK=mosaic` for the previous mix of block shapes and dots.
* Play a song with a cover. Check Now Playing, `v` for fullscreen and `f` twice to hide and restore the header. Resize, change the font size and open and dismiss the theme picker. Check for stale pictures, flicker and overwritten lyrics.
* Try a track without a cover. The record illustration should replace the last image. The next cover should replace the record.
* Watch the playhead between whole-second changes. In foot or Ghostty with truecolor and a named color theme, the solid round marker should glide along a connected line. With `MUSICTUI_ARTWORK=blocks`, the filled bar should have a constant-width marker. Check for gaps, flashes and backward jumps.
* Pause with Space and check that the marker stops. Click near each end of the bar while paused, then resume. Repeat in fullscreen and at 42 × 14. The seek message should leave the bar visible.
* Play a song several pages down, note its screen row, then browse to another page and quit with `q`. Reopen the same profile at the same window size. Press Space. Check the saved time, highlighted song and screen row. Down should select the next row. Pause and resume while browsing elsewhere and check that the highlight stays where you put it.
* Repeat with a scoped Plex filter, a shuffled queue, a playlist and Liked Songs. Try a narrow terminal with lyrics hidden. Press Space while a playlist is still loading. The highlight should follow when the song arrives unless you have moved the cursor or changed views.

## Plex track credits and covers

Use a disposable Plex library and a separate `--config-dir`. Saving edits can change Plex metadata. The automated fixture tests run without a Plex account.

* Press **e** on a song with an inline `ft.` credit. Check that Artist and Featured artist are separate, including at 80 × 24. Tab through the fields and try a long guest name on a smaller terminal. **Esc** should discard changes.
* Save a guest credit and reopen the editor. The Plex track artist should contain one `feat.`, the main artist should stay separate from the guest in both editors, and the album artist should stay unchanged.
* Start with an incorrect match. Toggle **Ctrl+R** or the desktop **Rematch** checkbox and save. An accepted match should respect the guest and any freshly typed fields. An unconfirmed match must preserve the previous album, year, track number and cover.
* Try an album with no cover, including one with all text fields filled in. Check the new cover while playing, after changing songs and after a restart. Verify the artwork in drawn mode with `MUSICTUI_ARTWORK=blocks`. For shared albums and filtered folders, verify that sibling tracks and Plex posters are unchanged.
* Reopen an older per-track album correction with no cached cover and a different shared parent poster. Leave the song visible for one second. Expect the record illustration followed by the matched artwork if available. Confirm it survives a restart and never changes the parent's poster. With automatic lookup off, expect no catalog request.
* Disable automatic lookup and save another edit. The manual credit should still save. Re-enable it and try an unavailable art source. The text edit should succeed.

## Playback, Artwork, Lyrics, and Visualizer

With Spotify Premium and a working audio output device:

* Start a track from Library, Search, or Playlist.
* Press Space, `n`, `p`, `+`, `-`, `s`, `r`, and `l`.

Expected:

* Playback starts, pauses, resumes, and advances.
* Queue highlights the current track.
* Artwork loads or shows the record illustration.
* Lyrics load when available and can be toggled.
* The mini visualizer moves while audio is playing.
* Playback errors point to the bridge log without exposing secrets.

Bridge log locations:

* macOS: `~/Library/Caches/musicTUI/bridge.log`
* Linux: `~/.cache/musicTUI/bridge.log`
* Windows: `%LOCALAPPDATA%\musicTUI\bridge.log`

## Import Setup and Import Flow

From the Import screen:

* With no import credentials, press Enter.
* Step through the setup wizard.
* Confirm secret fields are masked.
* Cancel with Esc and re-open setup.

Expected:

* The wizard explains Google and Spotify requirements.
* Secret values are not echoed in plain text.
* Browser-open steps still show enough instruction if browser launch fails.
* Errors mention missing credential categories, not credential values.
* Provider errors show recovery guidance. For example, a Google
  `invalid_grant` should explain that the saved YouTube login can no
  longer be refreshed and offer `r` to reconnect YouTube.

Only run a real import with test playlists or a Spotify account where new playlists are safe to create.

## Update Prompt

If Home reports an update:

* Press `Ctrl+U`.

Expected:

* The app reports download/apply progress.
* Failure states are clear and do not corrupt the current binary.

## Reporting Bugs

Create a MUS Jira ticket for confirmed runtime bugs. Include:

* Branch/commit tested.
* OS and terminal.
* Exact command used to launch.
* Reproduction steps.
* Expected and actual behavior.
* Last relevant bridge log lines if playback is involved.

Do not paste tokens, client secrets, passwords, usernames, private keys, or NAS credentials into Jira, Confluence, logs, screenshots, or commit messages. Reference vault items when credentials are relevant.
