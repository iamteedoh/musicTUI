package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/lipgloss"
	spotifylib "github.com/zmb3/spotify/v2"
	"golang.org/x/oauth2"

	"github.com/iamteedoh/musicTUI/internal/audio"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/importbackend"
	"github.com/iamteedoh/musicTUI/internal/importcore/importer"
	"github.com/iamteedoh/musicTUI/internal/importcore/oauth"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/mpris"
	"github.com/iamteedoh/musicTUI/internal/plex"
	sp "github.com/iamteedoh/musicTUI/internal/spotify"
	"github.com/iamteedoh/musicTUI/internal/termcap"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
	"github.com/iamteedoh/musicTUI/internal/update"
)

type App struct {
	desktop                                      bool
	mixFade, nextFade                            uint32
	edit                                         queueEdit
	pls                                          plexPlaylists
	actions                                      []components.Hint
	actionIndex                                  int
	noticeText                                   string
	noticeUntil                                  time.Time
	saved                                        bookmark
	checkpoint                                   *[32]byte
	resumePending, plexRestored, spotifyRestored bool
	pendingPlaylist, pendingSong, pendingLiked   string
	pendingShuffle                               pendingShuffleIntent
	previewURL, previewTarget                    string
	previewAt                                    time.Time
	plex                                         plexBrowser
	queuePlex                                    *plex.Client
	queueCursor                                  int
	immersive                                    bool
	sceneOnly                                    bool
	sceneChosen                                  bool
	positionAt                                   time.Time
	audioListening                               bool
	config                                       config.Config
	theme                                        theme.Theme
	// termBg is the terminal's own background color ("#rrggbb") from the
	// startup probe, empty when it didn't answer. Kept so switching the
	// Theme setting back to Auto can re-resolve against the real background
	// without another probe round-trip.
	termBg             string
	width              int
	height             int
	focus              model.FocusMode
	view               model.View
	showLyrics         bool // toggle inline lyrics in center panel (default: true)
	cleanupPromptShown bool // true once the duplicate/empty cleanup prompt has been offered this session
	modal              components.Modal
	onboard            components.Onboard
	help               components.Help
	prevView           model.View // view to return to when ? help is closed
	sidebar            components.Sidebar
	home               components.Home
	library            components.Library
	search             components.Search
	playlist           components.Playlists
	viz                *components.MiniVisualizer
	lyrics             components.Lyrics
	// Pointer (like viz): Artwork holds a mutex and, in hi-res mode, mutates
	// its kitty-graphics bookkeeping during View; state that must survive
	// Bubble Tea's per-frame copies of App.
	artwork            *components.Artwork
	settings           components.Settings
	importv            components.Import
	importsetup        components.ImportSetup
	importClient       *importbackend.Client
	importEvents       <-chan importer.Event // active import event stream; nil when no import is running
	importEventsCancel context.CancelFunc    // cancels the importer goroutine on view exit
	playback           model.PlaybackState
	queue              model.Queue
	status             string

	// viewCache memoizes the expensive lipgloss panel renders (borders/margins)
	// for regions that don't change every frame. Pointer so it persists across
	// View's value receiver (App is copied each frame). See (*App).View.
	cache *viewCache

	// out serializes frames and graphics payloads onto one terminal writer.
	// nil in tests, where the raw-write fallback is used instead.
	out *TermWriter

	// sixelEncoding guards against piling up encode commands: only one cover
	// is ever in flight, and a resize supersedes it rather than queueing.
	sixelEncoding bool

	// Spotify
	auth        *sp.Auth
	client      *sp.Client
	accessToken string

	// Audio
	engine     *audio.Engine
	bridgePath string

	// MPRIS media keys
	mprisServer *mpris.Server
	lastMedia   mediaPress

	// Versioning / self-update
	version         string
	latestVersion   string
	latestRelease   *update.Release
	updateAvailable bool
	updating        bool

	// Stale-session recovery: when librespot reports a track as Unavailable
	// (typically post-sleep-wake or after long idle), we hold the failed
	// track here while we refresh the OAuth token. Once AuthSuccessMsg
	// lands with a fresh token (and the engine has been re-seeded), we
	// re-dispatch PlayTrack for this track once.
	pendingRetryTrack *model.Track

	// authWaitCancel cancels the in-flight browser-login callback wait (and
	// its :8888 HTTP server). Held so we can abort a stuck login (e.g. when
	// the Client ID is wrong and Spotify never redirects back) before it
	// blocks a fresh attempt on the same port. nil when no wait is active.
	authWaitCancel context.CancelFunc

	// musicGUI-parity features (shared studio catalog, native streaming,
	// audio telemetry, 10-band graphic EQ, live theme picker, DJ Automix,
	// right-panel tab state, and mute memory).
	studio              *tuiStudio
	telemetry           *components.Telemetry
	eq                  components.Equalizer
	eqFocused           bool
	themePicker         components.ThemePicker
	mix                 *tuiMix
	rightTab            int // 0=Queue, 1=Lyrics
	lastVolume          int
	marqueeTick         int
	marqueeTitle        string
	soloist             *sp.SoloistController
	soloistPCM          *audio.Engine
	soloistActive       bool
	soloistListening    bool
	soloistPCMListening bool
	soloistGen          uint64
}

func NewApp(cfg config.Config, bridgePath string, version string) App {
	app := newPlayer(cfg, bridgePath, version, termcap.Detect())
	app.startSession("musicTUI")
	// The embedded stage has its own opening scene. An explicit choice
	// still wins, and the first fullscreen visit keeps Mariposa.
	if cfg.VisualizerScene == "" {
		app.viz.SetStyleByName("Eclipse")
	}
	return app
}

func newPlayer(cfg config.Config, bridgePath, version string, caps termcap.Caps) App {
	// One probe answers everything we need from the terminal: kitty graphics,
	// sixel graphics, the pixel size of a cell (which sixel needs in order to
	// land on cell boundaries), and the background color that auto-theming
	// matches a palette against (MUS-32). The probe no-ops on a non-TTY, so
	// tests and piped runs stay side-effect-free.
	th := theme.ForTerminal(cfg.Theme, caps.Bg)
	app := App{
		config:      cfg,
		theme:       th,
		termBg:      caps.Bg,
		version:     version,
		focus:       model.FocusSidebar,
		view:        model.ViewHome,
		sidebar:     components.NewSidebar(),
		home:        components.NewHome(),
		onboard:     components.NewOnboard(),
		help:        components.NewHelp(),
		library:     components.NewLibrary(),
		search:      components.NewSearch(),
		playlist:    components.NewPlaylists(),
		viz:         components.NewMiniVisualizer(),
		cache:       &viewCache{},
		lyrics:      components.NewLyrics(),
		settings:    components.NewSettings(),
		importv:     components.NewImport(),
		importsetup: components.NewImportSetup(),
		showLyrics:  true,
		playback:    model.PlaybackState{Volume: cfg.Volume},
		queue:       model.NewQueue(),
		bridgePath:  bridgePath,
		studio:      newTUIStudio(),
		telemetry:   components.NewTelemetry(),
		eq:          components.NewEqualizer(),
		themePicker: components.NewThemePicker(),
		mix:         newTUIMix(),
		rightTab:    1, // Lyrics by default in right panel, switchable with Queue tab
		lastVolume:  max(1, cfg.Volume),
	}
	app.sidebar.SetHiddenSources(cfg.HiddenSourceList())
	app.studio.setCookiesFrom(config.NormalizeCookiesBrowser(cfg.YTDLPCookiesFrom))
	app.viz.Background = caps.Bg
	app.syncVizConfig()
	art := components.NewArtwork()
	app.artwork = &art
	app.artwork.SetStyle(components.DetectArtworkStyle(caps.Kitty, caps.Sixel))
	app.artwork.SetCellSize(caps.CellW, caps.CellH)
	app.plex.profile = plex.Load()
	app.plex.server = app.plex.profile.Server
	app.pls.selected = app.plex.server != "" && cfg.Spotify.ClientID == ""
	if app.plex.server != "" && cfg.Spotify.ClientID == "" {
		app.openPlex()
	}
	if cfg.Spotify.ClientID != "" {
		app.auth = sp.NewAuth(cfg.Spotify.ClientID)
	} else {
		// First launch with no credentials; walk the user through setup.
		if app.plex.server == "" {
			app.onboard.Start()
		}
	}
	// Set up the embedded import client. Runs fully locally against
	// the user's own Google Cloud + Spotify OAuth apps; no hosted
	// service. Tokens live under the musicTUI config dir.
	importDir, _ := config.ConfigDir()
	if importDir != "" {
		importDir += "/import"
	}
	spotifyID := cfg.SpotifyImportClientID()
	importReady := cfg.Import.GoogleClientID != "" &&
		cfg.Import.GoogleClientSecret != "" &&
		spotifyID != "" &&
		cfg.Import.SpotifyClientSecret != ""
	if importReady {
		importClient, err := importbackend.NewClient(
			importDir,
			oauth.GoogleConfig{
				ClientID:     cfg.Import.GoogleClientID,
				ClientSecret: cfg.Import.GoogleClientSecret,
			},
			oauth.SpotifyConfig{
				ClientID:     spotifyID,
				ClientSecret: cfg.Import.SpotifyClientSecret,
			},
		)
		if err == nil {
			app.importClient = importClient
		}
	}
	if app.importClient == nil {
		app.importv.MarkNotConfigured()
	}
	return app
}

func (a *App) startSession(identity string) {
	// A running peer checkpoints its queue before we read the bookmark.
	a.mprisServer = mpris.New(sessionProfile(), identity)
	a.restoreBrowser()
	if a.mprisServer != nil {
		a.mprisServer.Update(a.mediaState())
	}
}

func (a App) Init() tea.Cmd {
	return a.initialize(true)
}

func (a App) initialize(terminal bool) tea.Cmd {
	var cmds []tea.Cmd
	if terminal {
		cmds = append(cmds, a.tickCmd(), CheckForUpdateCmd(a.version))
	}
	if a.plex.server != "" {
		cmds = append(cmds, func() tea.Msg { return connectSavedPlex{} })
	}

	// Try cached auth on startup
	if a.config.Spotify.ClientID != "" {
		cmds = append(cmds, a.tryCachedAuthCmd())
	}

	// Start MPRIS media key listener
	if a.mprisServer != nil {
		a.mprisServer.ShareSession()
		cmds = append(cmds, listenMprisCmd(a.mprisServer))
	}

	return tea.Batch(cmds...)
}

type sessionRequest struct{ reply chan bool }

func listenMprisCmd(srv *mpris.Server) tea.Cmd {
	if srv == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case reply := <-srv.Requests():
			return sessionRequest{reply}
		case cmd, ok := <-srv.Commands():
			if !ok {
				return nil
			}
			return mprisCommandMsg{Command: cmd}
		}
	}
}

// SetOutput gives the app the same writer Bubble Tea renders through, so
// graphics payloads can be sequenced against frames rather than racing them.
// Call before handing the model to tea.NewProgram.
func (a *App) SetOutput(w *TermWriter) {
	a.out = w
	if w != nil {
		// View always enters the alternate screen on the first frame.
		w.awaitAltScreen = true
	}
}

func (a App) UsesKitty() bool { return a.artwork.UsesKitty() }

// writeRawCmd writes escape sequences directly to the terminal, bypassing
// Bubble Tea's renderer. Fallback for when no TermWriter is set (tests);
// carries the same invisible control data that must not be diffed, cached, or
// truncated the way view content is.
func writeRawCmd(seq string) tea.Cmd {
	return func() tea.Msg {
		_, _ = os.Stdout.WriteString(seq)
		return nil
	}
}

func (a App) tickCmd() tea.Cmd {
	playing := a.activePlaying()
	period := time.Second / 60
	if !playing && time.Since(a.positionAt) > time.Second {
		period = 125 * time.Millisecond
	} else if playing && !a.immersive && a.view != model.ViewHome && a.width < 80 {
		// No live visualizer on screen on narrow browsing views; save CPU while keeping smooth 20fps lyrics/clock.
		period = 50 * time.Millisecond
	}
	return tea.Tick(period, func(t time.Time) tea.Msg {
		return TickMsg{}
	})
}

func (a App) tryCachedAuthCmd() tea.Cmd {
	return func() tea.Msg {
		tok, err := sp.CachedToken()
		if err != nil {
			return StatusMsg("No cached credentials. Press Ctrl+L to authenticate")
		}
		if tok.RefreshToken == "" && !tok.Valid() {
			return StatusMsg("Token expired with no refresh token. Press Ctrl+L to re-authenticate")
		}

		auth := sp.NewAuth(a.config.Spotify.ClientID)
		httpClient := auth.HTTPClient(tok)

		// The httpClient auto-refreshes via oauth2 transport.
		// Make a test call to trigger refresh if needed.
		client := sp.NewClient(spotifylib.New(httpClient), httpClient)
		username, err := client.FetchUsername(context.Background())
		if err != nil {
			// The app-owner-Premium 403 isn't a stale token; keep the cached
			// credentials (re-auth won't fix it) and surface the real cause.
			if errors.Is(err, sp.ErrAppOwnerNotPremium) {
				return AppOwnerNotPremiumMsg{}
			}
			// Token is stale/revoked: clear it and prompt for fresh login
			sp.ClearToken()
			return StatusMsg("Session expired. Press Ctrl+L to re-authenticate")
		}

		// Save the potentially refreshed token and grab access token for librespot
		accessToken := tok.AccessToken
		if transport, ok := httpClient.Transport.(*oauth2.Transport); ok {
			if newTok, err := transport.Source.Token(); err == nil {
				_ = sp.SaveToken(newTok)
				accessToken = newTok.AccessToken
			}
		}

		return AuthSuccessMsg{Client: client, Username: username, AccessToken: accessToken}
	}
}

func (a App) startInteractiveAuthCmd() tea.Cmd {
	return func() tea.Msg {
		// Clear stale credentials so the next startup doesn't try a revoked token
		sp.ClearToken()

		url := a.auth.AuthURL()
		openBrowser(url)

		return AuthURLMsg{URL: url}
	}
}

// openBrowser attempts to open the given URL in the user's default browser.
// Failures are silent: the URL is also surfaced in the UI as a fallback.
// appendImportLog writes a timestamped line to
// ~/.config/musicTUI/import/last-run.log so we can diagnose import
// failures after the fact (TUI alone can only show a few summary
// lines; the full log has everything). Best-effort; if we can't
// write, we silently drop.
func appendImportLog(format string, args ...any) {
	dir, err := config.ConfigDir()
	if err != nil {
		return
	}
	path := filepath.Join(dir, "import", "last-run.log")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	line := time.Now().UTC().Format("2006-01-02T15:04:05Z") + " " +
		fmt.Sprintf(format, args...) + "\n"
	_, _ = f.WriteString(line)
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

// errAuthTimeout is returned when the browser login never redirects back
// within the callback window. The most common cause is a wrong/rejected
// Spotify Client ID (Spotify shows "Invalid client id" on its own page and
// never hits our callback), so the message points at the in-app fix.
var errAuthTimeout = errors.New(`login timed out: if the browser showed "Invalid client id", press Ctrl+O to re-enter your Spotify Client ID`)

func (a App) waitForAuthCallbackCmd(ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		tok, err := a.auth.WaitForCallback(ctx)
		if err != nil {
			switch {
			case errors.Is(err, context.Canceled):
				// Wait was aborted deliberately (e.g. Ctrl+O to re-enter the
				// Client ID, or a fresh login superseding this one). Not an
				// error: stay quiet so we don't clobber the new state.
				return nil
			case errors.Is(err, context.DeadlineExceeded):
				return AuthErrorMsg{Err: errAuthTimeout}
			default:
				return AuthErrorMsg{Err: fmt.Errorf("login failed: %w", err)}
			}
		}

		httpClient := a.auth.HTTPClient(tok)
		client := sp.NewClient(spotifylib.New(httpClient), httpClient)
		username, err := client.FetchUsername(context.Background())
		if err != nil {
			if errors.Is(err, sp.ErrAppOwnerNotPremium) {
				return AppOwnerNotPremiumMsg{}
			}
			return AuthErrorMsg{Err: fmt.Errorf("failed to fetch user: %w", err)}
		}

		return AuthSuccessMsg{Client: client, Username: username, AccessToken: tok.AccessToken}
	}
}

func (a *App) createEngine(token string) {
	a.engine = audio.NewEngine(a.bridgePath, token)
	a.engine.DesktopAnalysis = true
	_ = a.engine.SetEQ(a.config.ActiveEQ())
	_ = a.engine.SetVolume(a.playback.Volume)
	a.viz.SetSpectrum(a.engine.Spectrum)
	a.syncVizVolume()
}

func (a App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m, cmd := a.update(msg)
	// Desktop playback can have a separate foreground stream. Its loop
	// publishes the combined state after handling the whole message.
	if _, tick := msg.(TickMsg); !tick && !a.desktop && a.mprisServer != nil {
		next := m.(App)
		a.mprisServer.Update(next.mediaState())
	}
	return m, cmd
}

func (a App) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		return a.handleMouse(msg.Mouse())
	case tea.MouseWheelMsg:
		return a.handleMouse(msg.Mouse())
	case tea.PasteMsg:
		return a.handleKey(tea.KeyPressMsg{Code: pasteCode, Text: msg.Content})
	case outputVolumeMsg:
		if a.studio != nil && msg.ctx.Err() == nil {
			a.studio.outputVol = msg.percent
			a.viz.SetOutputVolume(msg.percent)
			return a, listenOutputVolumeCmd(a.studio.watchEvents)
		}
		return a, nil
	case mixIndex:
		if a.mix != nil {
			a.mix.settle(msg, a.plex)
		}
		return a, nil
	case soloistEventMsg:
		a.soloistListening = false
		var nextListen tea.Cmd
		if a.soloist != nil {
			a.soloistListening = true
			nextListen = listenSoloistCmd(a.soloist)
		}
		if !a.soloistActive || (msg.Gen != 0 && msg.Gen != a.soloistGen) {
			return a, nextListen
		}
		m, cmd := a.Update(AudioEventMsg{Event: msg.Event})
		if nextListen != nil && cmd != nil {
			return m, tea.Batch(cmd, nextListen)
		}
		if cmd != nil {
			return m, cmd
		}
		return m, nextListen
	case soloistPCMEventMsg:
		a.soloistPCMListening = false
		if msg.Engine == nil || msg.Engine != a.soloistPCM {
			return a, nil
		}
		// Never advance the Spotify queue on PCM completion; only handle
		// asynchronous PCM audio output failures so playback never goes silent.
		switch msg.Event.Kind {
		case "error", "stopped":
			wasPlaying := a.soloistActive
			a.closeSoloist()
			if wasPlaying {
				a.playback.IsPlaying = false
				if msg.Event.Error != "" {
					a.status = "Soloist audio output error: " + msg.Event.Error
				} else {
					a.status = "Soloist audio bridge stopped unexpectedly"
				}
			}
			return a, nil
		default:
			a.soloistPCMListening = true
			return a, listenSoloistPCMCmd(a.soloistPCM)
		}
	case tuiStreamEventMsg:
		cmd := a.handleStreamEvent(msg)
		watchCmd := a.syncOutputWatchTUI()
		return a, tea.Batch(cmd, watchCmd)
	case tuiStreamLyricsMsg:
		a.handleStreamLyrics(msg)
		return a, nil
	case tuiStudioResultMsg:
		return a.handleStudioResult(msg)
	case tuiStudioActionMsg:
		return a.handleStudioActionResult(msg)
	case tuiYTShelfMsg:
		if a.studio != nil {
			a.studio.ytPins = msg.pins
			a.studio.ytLists = msg.lists
		}
		return a, nil
	case tuiYTImportDoneMsg:
		return a.handleYTImportDone(msg)
	case tuiYTAccountMsg:
		return a.handleYTAccountMsg(msg)
	case sessionRequest:
		// Serialize against queue edits on the player loop, never the audio callback.
		if a.checkpoint == nil {
			a.checkpoint = new([32]byte)
		}
		msg.reply <- a.SaveSession() == nil
		return a, listenMprisCmd(a.mprisServer)
	case plexListsResult:
		return a.receivedPlexLists(msg)
	case plexTrackUpdated:
		return a.handlePlexTrackUpdated(msg)
	case plexTrackEnriched:
		return a.handlePlexTrackEnriched(msg)
	case plexSaved:
		if msg.client != a.plex.client {
			return a, nil
		}
		a.pls.saving = false
		if msg.err != nil {
			a.status = msg.err.Error()
			return a, nil
		}
		a.notice("Saved to Plex playlist")
		id := ""
		if a.pls.lists.Mode == components.PlaylistModeTracks {
			a.pls.dirty = true
			id = a.pls.lists.CurrentID
		}
		cmd := a.loadPlexLists(id)
		return a, cmd
	case connectSavedPlex:
		if a.plex.generation != 0 {
			return a, nil
		}
		cmd := a.plex.request(a.plex.profile)
		return a, cmd
	case plexResult:
		return a.plexLoaded(msg)
	case tea.KeyPressMsg:
		if button := terminalMediaKey(msg); button != "" {
			if msg.IsRepeat && button != mpris.CmdVolumeUp && button != mpris.CmdVolumeDown && button != mpris.CmdForward && button != mpris.CmdRewind {
				return a, nil
			}
			return a.handleMedia(directButton(button))
		}
		// Remember the last library even if the listener quits from help,
		// settings or the full-screen lyrics.
		switch a.view {
		case model.ViewPlaylists, model.ViewLibrary, model.ViewPlex:
			a.saved.View = a.view
		}
		return a.handleKey(msg)
	case mprisCommandMsg:
		return a.handleMedia(msg)
	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		if a.artwork.UsesSixel() {
			// A resize moves the artwork panel, so the cover is repainted at new
			// coordinates. In some terminals (Konsole), writing text over sixel
			// pixels does not erase them, so the old copy is orphaned wherever it
			// was and shows through the tracklist. Only an explicit screen erase
			// removes it (MUS-29).
			//
			// The erase must land BEFORE the cover is repainted, or we paint it
			// and wipe it in the same breath; which is why the repaint is
			// sequenced after the clear rather than done here.
			return a, tea.Sequence(tea.ClearScreen, sixelRepaintCmd())
		}
		// A resize makes Bubble Tea repaint every line unconditionally, which
		// the row diff can't observe. Force the cover to be painted again;
		// and re-render the panel itself, because a cursor-positioned draw
		// (iTerm2) bakes in the panel origin: a resize can move the panel
		// without changing its size, and a memo hit would republish the old
		// coordinates. (Sixel takes the branch above, whose repaint message
		// drops the memo for the same reason.)
		a.cache.art = panelMemo{}
		a.cache.artRows = ""
		return a, nil

	case sixelRepaintMsg:
		// The screen has just been erased. Drop the panel memo and the cached
		// rows so the next frame re-renders the artwork and paints the cover.
		a.cache.art = panelMemo{}
		a.cache.artRows = ""
		return a, nil
	case TickMsg:
		playing := a.activePlaying()
		title := a.activeTrackTitle()
		if title != a.marqueeTitle {
			a.marqueeTitle = title
			a.marqueeTick = 0
		} else if playing {
			a.marqueeTick++
		}
		a.viz.Update(playing)
		if a.telemetry != nil {
			a.telemetry.SyncPlayback(playing, a.activeTrackTitle())
			if playing {
				if spec := a.activeSpectrum(); spec != nil {
					d := spec.Read()
					a.telemetry.Sample(&d)
				}
			}
		}
		if cmd := a.previewCover(); cmd != nil {
			return a, tea.Batch(a.tickCmd(), cmd)
		}
		if a.out == nil {
			if oob := a.artwork.TakeOOB(); oob != "" {
				return a, tea.Batch(a.tickCmd(), writeRawCmd(oob))
			}
		} else {
			// A frame identical to the last one is never written, so on a
			// static screen a queued image would wait forever. After 100ms of
			// no drawing, the blanks are certainly already on screen.
			a.out.FlushStale(100 * time.Millisecond)
		}
		// Encoding a cover costs tens of milliseconds, so it happens in a
		// command rather than in View. One at a time: a resize drag supersedes
		// the pending geometry faster than we could ever encode it.
		if !a.sixelEncoding {
			if w, ok := a.artwork.PendingSixel(); ok {
				a.sixelEncoding = true
				return a, tea.Batch(a.tickCmd(), EncodeSixelCmd(w))
			}
		}
		return a, a.tickCmd()

	case SixelEncodedMsg:
		a.sixelEncoding = false
		if a.artwork.SetSixelPayload(msg.URL, msg.Cols, msg.Rows, msg.Payload) {
			// The panel renders to the same blank cells either way, so its memo
			// still hits and renderSixel would never run to publish the draw.
			// Drop the memo, and the cached rows with it, so the newly encoded
			// cover is actually painted.
			a.cache.art = panelMemo{}
			a.cache.artRows = ""
		}
		return a, nil

	// Auth
	case AuthURLMsg:
		a.status = "Login URL opened; complete auth in browser"
		a.home.AuthURL = msg.URL
		a.home.AppOwnerNotPremium = false
		// Cancel any previous callback wait so its :8888 server is released
		// before we bind a new one (rapid re-auth, or Ctrl+O recovery).
		if a.authWaitCancel != nil {
			a.authWaitCancel()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		a.authWaitCancel = cancel
		return a, a.waitForAuthCallbackCmd(ctx)
	case AuthSuccessMsg:
		a.client = msg.Client
		a.home.Username = msg.Username
		a.home.AuthURL = ""
		a.home.AppOwnerNotPremium = false
		if a.authWaitCancel != nil {
			a.authWaitCancel()
			a.authWaitCancel = nil
		}
		a.accessToken = msg.AccessToken
		a.status = "" // Auth info shown in home view and title bar

		// Create audio engine (lazy: bridge subprocess starts on first play).
		// On re-auth, keep the existing engine but push the refreshed token
		// so the next play uses tokens with the current scope set.
		if a.bridgePath != "" {
			if a.engine == nil {
				a.createEngine(msg.AccessToken)
			} else {
				a.engine.SetToken(msg.AccessToken)
			}
		}

		// If a track failed with Unavailable and we kicked off a token
		// refresh, retry the track now that the engine has the fresh
		// token. Fire-and-forget: if this retry also fails, the normal
		// error path takes over (pendingRetryTrack stays nil this time).
		if a.pendingRetryTrack != nil {
			retry := *a.pendingRetryTrack
			a.pendingRetryTrack = nil
			a.status = "Retrying playback..."
			return a, tea.Batch(
				FetchPlaylistsCmd(msg.Client, 0),
				func() tea.Msg { return PlayTrackMsg{Track: retry} },
			)
		}
		restore := a.restoreSpotify()
		return a, tea.Batch(FetchPlaylistsCmd(msg.Client, 0), restore)
	case AuthErrorMsg:
		// Stale-session retry failed: clear the pending track so we
		// don't loop, and surface a clean status message.
		a.pendingRetryTrack = nil
		if a.authWaitCancel != nil {
			a.authWaitCancel()
			a.authWaitCancel = nil
		}
		// The login is over (failed/timed out), so stop showing the
		// "waiting in browser" URL block. errAuthTimeout is already
		// self-contained and actionable, so show it verbatim; prefix
		// other auth errors.
		a.home.AuthURL = ""
		if errors.Is(msg.Err, errAuthTimeout) {
			a.status = msg.Err.Error()
		} else {
			a.status = "Auth error: " + msg.Err.Error()
		}
		return a, nil
	case AppOwnerNotPremiumMsg:
		// Login worked but Spotify is blocking every API call because the
		// Developer app's owner lacks Premium. Re-auth won't help, so render
		// actionable recovery steps in the Home view instead of a raw error.
		a.pendingRetryTrack = nil
		a.client = nil
		a.home.Username = ""
		a.home.AuthURL = ""
		a.home.AppOwnerNotPremium = true
		a.status = "Spotify blocked the app: its owner needs Premium (see Home for how to fix)"
		return a, nil

	// Import (v0.3.0: embedded, runs locally)
	case ServicesStatusMsg:
		a.importv.YouTubeConnected = msg.Status.YouTube
		a.importv.SpotifyConnected = msg.Status.Spotify
		if msg.Status.YouTube && msg.Status.Spotify {
			a.importv.Stage = components.ImportStageLoadingLibrary
			return a, LoadLibraryCmd(a.importClient)
		}
		// Auto-trigger OAuth for the next service that needs it.
		next := a.importv.NextServiceToConnect()
		if next != "" && a.importv.AuthBrowserOpenedFor != next {
			a.importv.AuthBrowserOpenedFor = next
			a.importv.Stage = components.ImportStageAwaitingAuth
			return a, AuthServiceCmd(a.importClient, next)
		}
		a.importv.Stage = components.ImportStageAwaitingAuth
		return a, nil
	case ServicesStatusErrorMsg:
		a.importv.Stage = components.ImportStageError
		a.importv.Err = msg.Err
		return a, nil
	case ServiceAuthedMsg:
		// Just landed one OAuth flow; re-check status so the next
		// service auto-triggers (or library load kicks off).
		a.importv.AuthBrowserOpenedFor = ""
		return a, CheckServicesCmd(a.importClient)
	case ServiceAuthErrorMsg:
		a.importv.Stage = components.ImportStageError
		a.importv.Err = fmt.Errorf("%s auth: %w", msg.Service, msg.Err)
		a.importv.AuthBrowserOpenedFor = ""
		return a, nil
	case ImportLibraryLoadedMsg:
		a.importv.Stage = components.ImportStageLibraryLoaded
		a.importv.Playlists = msg.Library.Playlists
		a.importv.LikedCount = msg.Library.LikedCount
		return a, nil
	case ImportLibraryErrorMsg:
		a.importv.Stage = components.ImportStageError
		a.importv.Err = msg.Err
		return a, nil
	case StartImportMsg:
		a.importv.Stage = components.ImportStageImporting
		a.importEvents = msg.Events
		a.importEventsCancel = msg.Cancel
		return a, ListenImportEventCmd(msg.Events)
	case ImportEventMsg:
		ev := msg.Event
		switch ev.Type {
		case importer.EventJobStarted:
			// nothing user-visible: the importing view is already showing
		case importer.EventPlaylistSkipped:
			a.importv.ProgressOverallTotal++
		case importer.EventPlaylistStarted:
			a.importv.ProgressCurrentPlaylist = ev.PlaylistName
			a.importv.ProgressDone = 0
			a.importv.ProgressTotal = ev.PlaylistTotal
			a.importv.ProgressOverall++
			if a.importv.ProgressOverall > a.importv.ProgressOverallTotal {
				a.importv.ProgressOverallTotal = a.importv.ProgressOverall
			}
		case importer.EventTrackMatched:
			a.importv.ProgressDone = ev.TrackIndex
			a.importv.ProgressTotal = ev.PlaylistTotal
			a.importv.Matched++
		case importer.EventTrackUnmatched:
			a.importv.ProgressDone = ev.TrackIndex
			a.importv.ProgressTotal = ev.PlaylistTotal
			if strings.HasPrefix(ev.TrackReason, "search failed") {
				a.importv.Errors++
				if a.importv.ErrorReasons == nil {
					a.importv.ErrorReasons = map[string]int{}
				}
				// Strip the "search failed: " prefix for display, leaving
				// just the underlying error (e.g. the Spotify 429 body).
				reason := strings.TrimPrefix(ev.TrackReason, "search failed: ")
				a.importv.ErrorReasons[reason]++
				appendImportLog("search failed for %s by %s: %s",
					ev.TrackTitle, ev.TrackArtist, reason)
			} else {
				a.importv.Unmatched++
			}
		case importer.EventPlaylistDone:
			a.importv.JobURL = ev.PlaylistURL
		case importer.EventJobDone:
			a.importv.Stage = components.ImportStageDone
			a.importv.ProgressOverallTotal = ev.PlaylistCount
			if a.importEventsCancel != nil {
				a.importEventsCancel()
				a.importEventsCancel = nil
			}
			a.importEvents = nil
			if a.client != nil {
				a.playlist.Items = nil
				return a, FetchPlaylistsCmd(a.client, 0)
			}
			return a, nil
		case importer.EventError:
			// The importer emits EventError for both fatal and
			// non-fatal failures (bad create, bad add, bad whoami,
			// etc.). A fatal one closes the event stream right
			// after; a non-fatal one keeps going. We record the
			// message regardless so the Done screen shows it, and
			// stash it on Err so ImportStreamClosedMsg can surface
			// the actual reason if the job does terminate.
			if a.importv.ErrorReasons == nil {
				a.importv.ErrorReasons = map[string]int{}
			}
			a.importv.ErrorReasons[ev.Message]++
			a.importv.Errors++
			a.importv.Err = fmt.Errorf("%s", ev.Message)
			appendImportLog("error: %s", ev.Message)
		}
		return a, ListenImportEventCmd(a.importEvents)
	case ImportStreamClosedMsg:
		if a.importv.Stage == components.ImportStageImporting {
			a.importv.Stage = components.ImportStageError
			// Preserve the last EventError we saw (set by the case
			// above): that's the real reason the worker bailed. If
			// we never received one, fall back to a generic message.
			if a.importv.Err == nil {
				a.importv.Err = fmt.Errorf("import event stream closed unexpectedly")
			}
		}
		return a, nil

	// Self-update
	case UpdateCheckResultMsg:
		if msg.Release != nil {
			a.updateAvailable = true
			a.latestVersion = msg.Release.TagName
			a.latestRelease = msg.Release
			a.home.UpdateAvailable = msg.Release.TagName
		}
		return a, nil
	case UpdateStartedMsg:
		a.updating = true
		a.status = "Downloading update..."
		return a, nil
	case UpdateAppliedMsg:
		a.updating = false
		a.status = fmt.Sprintf("Updated to %s; please restart musicTUI to finish.", msg.NewVersion)
		return a, nil
	case UpdateFailedMsg:
		a.updating = false
		a.status = "Update failed: " + msg.Err.Error()
		return a, nil

	// Data loaded
	case LibraryLoadedMsg:
		a.library.AppendTracks(msg.Tracks, msg.Total, msg.Offset)
		a.attachMetadata(msg.Tracks)
		if a.pendingLiked != "" {
			if i := trackIndex(a.library.Tracks, a.pendingLiked); i >= 0 {
				a.library.Selected = i
			} else if len(msg.Tracks) > 0 && uint32(len(a.library.Tracks)) < msg.Total && a.client != nil {
				a.library.Loading = true
				return a, FetchLibraryCmd(a.client, a.library.NextOffset())
			}
			a.pendingLiked = ""
		}
		return a, nil
	case PlaylistsLoadedMsg:
		// A fresh fetch always starts at offset 0. Reset the list on the first
		// page so a re-fetch (e.g. the playlist reload after a stale-token
		// re-auth, which happens when a track finishes and the next one comes
		// back Unavailable) REPLACES the list instead of appending a second
		// copy of every playlist. The old append-only behavior doubled the
		// in-memory list, which then tripped the "duplicate playlists" prompt
		// mid-playback and looked like the playlists had been duplicated
		// (MUS-13). Later pages (offset > 0) still append, for pagination.
		if msg.Offset == 0 {
			a.playlist.Items = nil
		}
		a.playlist.Items = append(a.playlist.Items, msg.Playlists...)
		a.playlist.Total = msg.Total
		// Auto-paginate: fetch next page if more playlists exist
		if uint32(len(a.playlist.Items)) < msg.Total {
			return a, FetchPlaylistsCmd(a.client, len(a.playlist.Items))
		}
		// Sort alphabetically once all pages are loaded
		sort.Slice(a.playlist.Items, func(i, j int) bool {
			return strings.ToLower(a.playlist.Items[i].Name) < strings.ToLower(a.playlist.Items[j].Name)
		})
		a.playlist.Loading = false
		// Advertise the restore key only when a backup actually exists.
		a.playlist.RestoreAvailable = sp.HasBackups()
		if cmd := a.restorePlaylist(); cmd != nil {
			return a, cmd
		}

		// Opt-in cleanup prompts. Disabled by default because these
		// actions unfollow playlists (Spotify's API has no true delete),
		// and unfollowing a playlist you own removes it from /me/playlists
		// with no public API to list it back. Explicit warning in the
		// prompt copy.
		// Only offer the cleanup prompts once per session, on the first full
		// load: never on the background re-fetches that follow a re-auth.
		// Popping a confirmation modal in the middle of playback (which is
		// what happened in MUS-13) is jarring and unexpected.
		if a.config.CheckDuplicates && !a.cleanupPromptShown {
			a.cleanupPromptShown = true
			if groups := a.findDuplicatePlaylists(); len(groups) > 0 {
				var names []string
				for _, g := range groups {
					names = append(names, fmt.Sprintf("\"%s\" (%d copies)", g[0].Name, len(g)))
				}
				dupMsg := "Duplicate playlists found:\n\n"
				for _, n := range names {
					dupMsg += "  " + n + "\n"
				}
				dupMsg += "\nMerge into one playlist each?\n" +
					"Extras will be unfollowed (not deleted). A backup is saved first; " +
					"press R afterwards to restore, or use Spotify's 90-day recovery page."
				a.modal.ShowConfirm("Merge Duplicate Playlists", dupMsg, components.ActionConsolidateDuplicates, "")
				return a, nil
			}
			if empty := a.findEmptyPlaylists(); len(empty) > 0 {
				emptyMsg := fmt.Sprintf("%d empty playlist(s) found:\n\n", len(empty))
				for _, pl := range empty {
					emptyMsg += fmt.Sprintf("  \"%s\"\n", pl.Name)
				}
				emptyMsg += "\nRemove them from your library?\n" +
					"These will be unfollowed (not deleted). A backup is saved first; " +
					"press R afterwards to restore, or use Spotify's 90-day recovery page."
				a.modal.ShowConfirm("Remove Empty Playlists", emptyMsg, components.ActionDeleteEmptyPlaylists, "")
			}
		}
		return a, nil
	case PlaylistTracksLoadedMsg:
		if a.playlist.CurrentID != msg.PlaylistID || a.playlist.Mode != components.PlaylistModeTracks {
			return a, nil
		}
		a.attachMetadata(msg.Tracks)
		a.playlist.Tracks = append(a.playlist.Tracks, msg.Tracks...)
		a.playlist.TracksTotal = msg.Total
		// Auto-paginate: fetch next page if more tracks exist
		if len(msg.Tracks) > 0 && uint32(len(a.playlist.Tracks)) < msg.Total {
			return a, FetchPlaylistTracksCmd(a.client, msg.PlaylistID, len(a.playlist.Tracks))
		}
		a.playlist.TracksLoading = false
		if a.pendingShuffle.matches(false, msg.PlaylistID) {
			a.pendingShuffle = pendingShuffleIntent{}
			if len(a.playlist.Tracks) > 0 {
				return a.shufflePlay(a.playlist.Tracks)
			}
			a.notice("Playlist has no tracks to shuffle")
			return a, nil
		}
		if a.pendingSong != "" {
			a.playlist.TrackSelected = max(0, trackIndex(a.playlist.Tracks, a.pendingSong))
			a.pendingSong = ""
		}
		return a, nil
	case SearchLoadedMsg:
		if msg.Append {
			a.search.AppendResults(msg.Results, msg.Total, msg.Offset)
		} else {
			a.search.SetResults(msg.Results)
			a.search.Total = msg.Total
		}
		a.focus = model.FocusContent
		return a, nil
	case ArtistAlbumsLoadedMsg:
		results := model.SearchResults{Albums: msg.Albums}
		title := fmt.Sprintf("Albums by %s", msg.Artist.Name)
		a.search.PushResults(results, title)
		a.focus = model.FocusContent
		a.status = ""
		return a, nil
	case AlbumTracksLoadedMsg:
		title := fmt.Sprintf("Tracks from %s", msg.Album.Name)
		// Attach album info to each track (SimpleTrack doesn't include it)
		albumRef := &model.AlbumRef{
			ID:       msg.Album.ID,
			Name:     msg.Album.Name,
			ImageURL: msg.Album.ImageURL,
		}
		for i := range msg.Tracks {
			if msg.Tracks[i].Album == nil {
				msg.Tracks[i].Album = albumRef
			}
		}
		if msg.Offset == 0 {
			results := model.SearchResults{Tracks: msg.Tracks}
			a.search.PushResults(results, title)
		} else {
			a.search.AppendResults(model.SearchResults{Tracks: msg.Tracks}, msg.Total, msg.Offset)
		}
		a.focus = model.FocusContent
		a.status = ""
		// Auto-fetch more if there are remaining tracks
		if uint32(len(msg.Tracks))+msg.Offset < msg.Total && a.client != nil {
			nextOffset := int(msg.Offset) + len(msg.Tracks)
			return a, FetchAlbumTracksCmd(a.client, msg.Album, nextOffset)
		}
		return a, nil
	case LyricsLoadedMsg:
		// Drop stale results: with Fetch's silent retry a slow response for
		// the previous track can land after the user has skipped ahead.
		if msg.TrackID != a.lyrics.TrackID || msg.source != a.lyricSource(msg.TrackID) {
			return a, nil
		}
		if a.lyrics.Synced && (msg.Result == nil || !msg.Result.Synced) {
			return a, nil // an earlier retry already supplied timed lyrics
		}
		a.lyrics.SetLyrics(msg.Result, msg.TrackID)
		if a.lyrics.Synced && a.cache != nil {
			copy(a.cache.recent[1:], a.cache.recent[:])
			a.cache.recent[0] = a.lyrics
		}
		return a, msg.syncLookup
	case LyricsErrorMsg:
		if a.lyrics.Synced || msg.TrackID != a.lyrics.TrackID || msg.source != a.lyricSource(msg.TrackID) {
			return a, nil
		}
		// Panel-only: a lyrics failure never touches a.status; playback is
		// unaffected and the banner carries its own retry/dismiss hints.
		a.lyrics.SetError(msg.Message)
		return a, nil
	case ArtworkLoadedMsg:
		if msg.Result.Err != "" {
			a.artwork.SetError(msg.Result.URL, msg.Result.Err)
		} else if msg.Result.Img != nil && a.artwork.SetResult(msg.Result) {
			a.viz.SetCover(a.artwork)
		}
		return a, nil
	// Playlist mutations
	case PlaylistCreatedMsg:
		a.playlist.Items = append(a.playlist.Items, msg.Playlist)
		a.playlist.Total++
		sort.Slice(a.playlist.Items, func(i, j int) bool {
			return strings.ToLower(a.playlist.Items[i].Name) < strings.ToLower(a.playlist.Items[j].Name)
		})
		a.status = "Created playlist: " + msg.Playlist.Name
		return a, nil
	case PlaylistUpdatedMsg:
		for i, pl := range a.playlist.Items {
			if pl.ID == msg.PlaylistID {
				a.playlist.Items[i].Name = msg.NewName
				a.playlist.Items[i].Description = msg.NewDesc
				break
			}
		}
		sort.Slice(a.playlist.Items, func(i, j int) bool {
			return strings.ToLower(a.playlist.Items[i].Name) < strings.ToLower(a.playlist.Items[j].Name)
		})
		if a.playlist.CurrentID == msg.PlaylistID {
			a.playlist.CurrentName = msg.NewName
		}
		a.status = "Updated playlist: " + msg.NewName
		return a, nil
	case PlaylistDeletedMsg:
		for i, pl := range a.playlist.Items {
			if pl.ID == msg.PlaylistID {
				a.playlist.Items = append(a.playlist.Items[:i], a.playlist.Items[i+1:]...)
				a.playlist.Total--
				if a.playlist.Selected >= len(a.playlist.Items) && a.playlist.Selected > 0 {
					a.playlist.Selected--
				}
				break
			}
		}
		if a.playlist.CurrentID == msg.PlaylistID {
			a.playlist.Back()
		}
		a.status = "Playlist removed"
		return a, nil
	case TrackAddedToPlaylistMsg:
		for i, pl := range a.playlist.Items {
			if pl.ID == msg.PlaylistID {
				a.playlist.Items[i].TrackCount++
				break
			}
		}
		a.status = "Track added to playlist"
		return a, nil
	case TrackRemovedFromPlaylistMsg:
		for i, t := range a.playlist.Tracks {
			if t.URI == msg.TrackURI {
				a.playlist.Tracks = append(a.playlist.Tracks[:i], a.playlist.Tracks[i+1:]...)
				if a.playlist.TracksTotal > 0 {
					a.playlist.TracksTotal--
				}
				if a.playlist.TrackSelected >= len(a.playlist.Tracks) && a.playlist.TrackSelected > 0 {
					a.playlist.TrackSelected--
				}
				break
			}
		}
		a.status = "Track removed from playlist"
		return a, nil
	case TrackMovedMsg:
		// Remove from source playlist's local tracks
		for i, t := range a.playlist.Tracks {
			if t.URI == msg.TrackURI {
				a.playlist.Tracks = append(a.playlist.Tracks[:i], a.playlist.Tracks[i+1:]...)
				if a.playlist.TracksTotal > 0 {
					a.playlist.TracksTotal--
				}
				if a.playlist.TrackSelected >= len(a.playlist.Tracks) && a.playlist.TrackSelected > 0 {
					a.playlist.TrackSelected--
				}
				break
			}
		}
		// Update track counts
		for i, pl := range a.playlist.Items {
			if pl.ID == msg.FromPlaylistID && a.playlist.Items[i].TrackCount > 0 {
				a.playlist.Items[i].TrackCount--
			}
			if pl.ID == msg.ToPlaylistID {
				a.playlist.Items[i].TrackCount++
			}
		}
		a.status = "Track moved to playlist"
		return a, nil
	case DuplicatesConsolidatedMsg:
		a.playlist.Items = nil
		a.playlist.Total = 0
		a.playlist.Loading = true
		a.status = fmt.Sprintf("Consolidated %d group(s), removed %d playlist(s); press R to restore", msg.MergedCount, msg.DeletedCount)
		if a.client != nil {
			return a, FetchPlaylistsCmd(a.client, 0)
		}
		return a, nil
	case EmptyPlaylistsDeletedMsg:
		a.playlist.Items = nil
		a.playlist.Total = 0
		a.playlist.Loading = true
		a.status = fmt.Sprintf("Deleted %d empty playlist(s); press R to restore", msg.DeletedCount)
		if a.client != nil {
			return a, FetchPlaylistsCmd(a.client, 0)
		}
		return a, nil
	case PlaylistsRestoredMsg:
		a.playlist.Items = nil
		a.playlist.Total = 0
		a.playlist.Loading = true
		a.status = fmt.Sprintf("Restored %d playlist(s) (%d re-followed, %d recreated, %d failed)",
			msg.Refollowed+msg.Recreated, msg.Refollowed, msg.Recreated, msg.Failed)
		if a.client != nil {
			return a, FetchPlaylistsCmd(a.client, 0)
		}
		return a, nil

	case DataErrorMsg:
		a.status = "Error: " + msg.Err.Error()
		a.library.Loading = false
		a.playlist.Loading = false
		if a.playlist.TracksLoading {
			a.playlist.TracksLoading = false
			a.playlist.Error = msg.Err.Error()
		}
		a.search.Loading = false
		return a, nil
	case StatusMsg:
		a.status = string(msg)
		// If a stale-session retry was pending but auth came back as a
		// plain status (no AuthSuccessMsg), drop the retry so we don't
		// hang waiting for a success that'll never arrive.
		a.pendingRetryTrack = nil
		return a, nil

	// Playback
	case PlayTrackMsg:
		if a.studio != nil && !a.desktop {
			a.studio.stopBroadcast(&a)
		}
		if a.focus != model.FocusRight || a.queueCursor >= a.queue.Len() {
			a.queueCursor = max(0, a.queue.Index)
		}
		a.followPlayingTrack(msg.Track)
		if msg.Track.PlexPart != "" && a.engine == nil && a.bridgePath != "" {
			a.createEngine(a.accessToken)
		}
		if msg.Track.PlexPart != "" {
			a.pendingRetryTrack = nil
			a.stopSoloistPlayback()
		}
		canSoloist := msg.Track.PlexPart == "" && a.useSoloist()
		if a.engine != nil || canSoloist {
			a.viz.Reset()
			a.viz.Update(false)
			a.positionAt = time.Time{}
			var start uint32
			if a.resumePending && a.playback.Track != nil && msg.Track.ID == a.playback.Track.ID {
				start = uint32(a.playback.Position.Milliseconds())
			}
			a.resumePending = false
			a.playback.Track = &msg.Track
			a.playback.IsPlaying = false
			a.playback.Position = time.Duration(start) * time.Millisecond
			a.library.PlayingTrackID = msg.Track.ID
			a.playlist.PlayingTrackID = msg.Track.ID
			a.status = "Loading track..."

			// Fetch lyrics for the new track. Clear any banner from the
			// previous track: the dismiss shortcut checks Error, and a stale
			// banner would own esc while the new fetch is still loading.
			lyricCmd := a.prepareLyrics(msg.Track)

			// Load album artwork + info
			albumName, artURL := "", ""
			if msg.Track.Album != nil {
				albumName, artURL = msg.Track.Album.Name, msg.Track.Album.ImageURL
			}
			a.previewURL = artURL
			fetchArt := !a.desktop && a.artwork.LoadURL(artURL)
			a.viz.SetTrack(msg.Track.ID)
			a.viz.SetCover(a.artwork)
			a.artwork.SetAlbumInfo(albumName, msg.Track.ArtistNames())
			var artCmd tea.Cmd
			var soloistCmd tea.Cmd
			var err error
			if msg.Track.PlexPart != "" {
				artCmd, err = a.playPlex(msg.Track, fetchArt, start)
				a.nextFade = 0
			} else {
				if fetchArt {
					artCmd = FetchArtworkCmd(a.artwork, artURL)
				}
				if canSoloist {
					soloistCmd, err = a.playSpotifySoloist(msg.Track, start)
				} else {
					a.stopSoloistPlayback()
					err = a.engine.PlayTrackAt(msg.Track.ID, start)
				}
			}
			if err != nil {
				a.lyrics.Loading = false
				a.status = "Play error: " + err.Error()
				return a, nil
			}
			cmds := []tea.Cmd{lyricCmd}
			if artCmd != nil {
				cmds = append(cmds, artCmd)
			}
			if soloistCmd != nil {
				cmds = append(cmds, soloistCmd)
			}
			if a.engine != nil && !a.audioListening {
				a.audioListening = true
				cmds = append(cmds, ListenForAudioEvents(a.engine))
			}
			return a, tea.Batch(cmds...)
		} else {
			a.status = "No audio engine available"
		}
		return a, nil

	case AudioEventMsg:
		a.audioListening = false
		if a.playback.Track == nil || a.resumePending {
			if a.engine != nil {
				a.audioListening = true
				return a, ListenForAudioEvents(a.engine)
			}
			return a, nil
		}
		if msg.Event.Kind == "playing" {
			a.viz.Update(true)
		}
		if msg.Event.Kind == "playing" || msg.Event.Kind == "position" || msg.Event.Kind == "paused" {
			a.positionAt = time.Now()
		}
		switch msg.Event.Kind {
		case "playing":
			a.playback.IsPlaying = true
			a.playback.Position = time.Duration(msg.Event.PositionMs) * time.Millisecond
			a.status = "" // clear "Loading track..."
			a.syncVizVolume()
		case "paused":
			a.playback.IsPlaying = false
			a.playback.Position = time.Duration(msg.Event.PositionMs) * time.Millisecond
		case "position":
			a.playback.Position = time.Duration(msg.Event.PositionMs) * time.Millisecond
			if !a.desktop {
				if fade := a.transition(); fade > 0 {
					a.nextFade = fade
					a.stepQueue(a.queue.Next)
					playing, more := a.playAt(a.queue.Index)
					next := playing.(App)
					if next.engine != nil && !next.audioListening {
						next.audioListening = true
						return next, tea.Batch(more, ListenForAudioEvents(next.engine))
					}
					return next, more
				}
			}
		case "end_of_track":
			if a.playback.Track != nil {
				a.playback.Position = a.playback.Track.Duration
			}
			a.playback.IsPlaying = false
			// Advance synchronously so a queued key cannot clear a new track
			// and then have an old play instruction bring it back.
			if next := a.stepQueue(a.queue.Next); next != nil && (a.engine != nil || a.useSoloist()) {
				return a.playAt(a.queue.Index)
			}
		case "stopped":
			a.playback.IsPlaying = false
			// If the bridge exited before we ever reached "playing" it likely
			// crashed (librespot auth error, audio device failure, etc.).
			// Point the user at the log so they can see what went wrong.
			if strings.HasPrefix(a.status, "Loading track") {
				a.status = "Playback stopped before starting; see " + audio.LogPath()
			}
		case "error":
			a.playback.IsPlaying = false
			// "Bad credentials" from librespot means the cached OAuth token
			// no longer satisfies the streaming service (commonly because the
			// scopes it was issued with are now insufficient). Purge the
			// token so the user can re-authenticate with a fresh set.
			errMsg := msg.Event.Error
			if strings.Contains(errMsg, "Bad credentials") {
				sp.ClearToken()
				a.client = nil
				a.home.Username = ""
				a.status = "Session needs refreshing; press Ctrl+L to re-authenticate"
				return a, nil
			}
			// "Unavailable: spotify:track:..." typically means the librespot
			// session is stale (post-sleep, long idle). We transparently
			// refresh the OAuth token and retry the track once so the user
			// doesn't have to quit and relaunch.
			if strings.HasPrefix(errMsg, "Unavailable") && a.pendingRetryTrack == nil && a.playback.Track != nil && a.config.Spotify.ClientID != "" {
				retry := *a.playback.Track
				a.pendingRetryTrack = &retry
				a.status = "Session expired; refreshing and retrying..."
				return a, a.tryCachedAuthCmd()
			}
			if strings.Contains(strings.ToLower(errMsg), "aes key") || strings.Contains(strings.ToLower(errMsg), "audio key") {
				a.status = "Spotify refused audio key under librespot. Switch to Soloist backend in Settings or run musicTUI --soloist-install"
				return a, nil
			}
			a.status = "Playback error: " + errMsg + "  (see " + audio.LogPath() + ")"
		case "loading":
			a.status = "Loading track..."
		}
		// One subscription per engine. Its event channel survives bridge restarts.
		watchCmd := a.syncOutputWatchTUI()
		if a.engine != nil {
			a.audioListening = true
			return a, tea.Batch(ListenForAudioEvents(a.engine), watchCmd)
		}
		return a, watchCmd
	}
	return a, nil
}

func (a App) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// Onboarding wizard takes over input while active
	key := keyName(msg)
	if a.onboard.Active && a.onboard.Step == 0 && (key == "p" || key == "P" || key == "ctrl+p") {
		a.openPlex()
		return a, nil
	}
	if a.onboard.Active {
		return a.handleOnboardKey(msg)
	}
	// Import setup wizard takes over while active (similar full-screen
	// takeover as Onboard).
	if a.importsetup.Active {
		return a.handleImportSetupKey(msg)
	}
	// Modal captures all input when active
	if key == "ctrl+c" {
		return a, tea.Quit
	}
	if a.themePicker.Active {
		return a.handleThemePickerKey(msg)
	}
	if a.modal.Active {
		return a.handleModalKey(msg)
	}
	if a.eqFocused && (a.focus != model.FocusContent || !a.eqVisible()) {
		a.eqFocused = false
	}
	if a.eqFocused {
		switch key {
		case "left", "right", "h", "l", "up", "down", "k", "j", "shift+up", "shift+down", "K", "J", "0", "backspace", "esc", "E":
			return a.handleEQKey(msg)
		}
	}
	if !a.immersive && isStudioView(a.view) && a.focus == model.FocusContent && a.studio != nil && (a.studio.typing || a.studio.ytGuide.active) {
		return a.handleStudioKey(msg)
	}

	if a.actions == nil && !a.immersive && a.view == model.ViewPlex && a.focus == model.FocusContent &&
		(a.plex.stage != plexBrowse || a.plex.filtering || key == "/" || a.plex.cancel != nil) {
		return a.handlePlexKey(msg)
	}
	if a.actions != nil {
		return a.actionKey(msg)
	}
	if a.edit.clear {
		return a.handleRightKey(msg)
	}
	// Presets, bypass and reset belong to a visible EQ even after a
	// restart or Esc. Only the band-editing keys require fader focus.
	switch key {
	case "p", "P", "b", "R":
		if a.eqVisible() {
			return a.handleEQKey(msg)
		}
	}
	if a.view == model.ViewHelp && !a.immersive && key != "q" {
		return a.handleContentKey(msg)
	}
	if a.isSearchInputFocused() && key != "ctrl+l" && key != "ctrl+o" && key != "f2" && key != "f3" && key != "tab" && key != "shift+tab" && key != "backtab" {
		return a.handleSearchKey(msg)
	}
	if !a.immersive {
		switch key {
		case "Q", "f3":
			a.toggleQueue()
			return a, nil
		case "f2":
			if a.view == model.ViewPlex {
				a.pls.selected = true
			}
			if a.view == model.ViewLibrary || a.view == model.ViewSearch {
				a.pls.selected = false
			}
			a.openPlaylists()
			return a, a.onViewEnter()
		case ".":
			a.actions = a.contextActions()
			a.actionIndex = 0
			if len(a.actions) > 0 {
				return a, nil
			}
			a.actions = nil
		case "?", "f1":
			a.prevView = a.view
			a.view = model.ViewHelp
			a.help.Reset()
			return a, nil
		}
		if a.focus == model.FocusRight {
			if key == "e" {
				if t, ok := a.editablePlexTrack(); ok {
					return a.openPlexTrackEdit(t)
				}
			}
			switch key {
			case "Q", "up", "down", "left", "right", "esc", "h", "k", "j", "K", "J", "shift+up", "shift+down", "pgdown", "pgup", "home", "end", "c", "d", "delete", "x", "u", "S", "enter":
				return a.handleRightKey(msg)
			}
		}
		if tracks, i := a.selection(); i >= 0 && i < len(tracks) {
			if key == "e" && tracks[i].PlexPart != "" {
				return a.openPlexTrackEdit(tracks[i])
			}
			switch key {
			case "enter", "a", "A", "L", "N", "S", "Z":
				return a.trackAction(key, tracks, i)
			}
		}
		if key == "e" && a.focus == model.FocusContent && a.view == model.ViewHome {
			if t, ok := a.editablePlexTrack(); ok {
				return a.openPlexTrackEdit(t)
			}
		}
	}
	if !a.isSearchInputFocused() {
		switch key {
		case "ctrl+p", "P":
			a.cache.artRows = ""
			a.immersive = false
			a.openPlex()
			return a, nil
		case "ctrl+t":
			a.themePicker.Open(a.config.Theme)
			return a, nil
		case "V":
			label := a.viz.CycleResponse()
			a.config.VisualizerResponse = string(a.viz.Response())
			_ = config.Save(a.config)
			a.notice("Visualizer · " + label)
			return a, nil
		case "v":
			a.immersive = !a.immersive
			if a.immersive && !a.sceneChosen {
				a.viz.Mariposa()
				a.sceneChosen = true
			}
			a.sceneOnly = false
			a.cache.artRows = ""
			if a.artwork.UsesSixel() {
				return a, tea.ClearScreen
			}
			return a, nil
		case "[", "]", "{", "}", "\\":
			a.adjustLyricTiming(key, a.activeLyrics().Synced)
			return a, nil
		}
		if a.immersive {
			switch key {
			case "1", "2", "3", "4", "5", "6", "7", "8", "9", "0":
				a.viz.SelectScene(strings.Index("1234567890", key))
				a.config.VisualizerScene = a.viz.Style()
				_ = config.Save(a.config)
				return a, nil
			case "f":
				a.sceneOnly = !a.sceneOnly
				a.cache.artRows = ""
				if a.artwork.UsesSixel() {
					return a, tea.ClearScreen
				}
				return a, nil
			case "b", "z":
				if key == "z" {
					a.viz.SetStyleByName("Eclipse")
				} else {
					a.viz.Mariposa()
				}
				a.config.VisualizerScene = a.viz.Style()
				_ = config.Save(a.config)
				return a, nil
			case "M":
				a.viz.PrevStyle()
				a.config.VisualizerScene = a.viz.Style()
				_ = config.Save(a.config)
				return a, nil
			case "m":
				a.viz.NextStyle()
				a.config.VisualizerScene = a.viz.Style()
				_ = config.Save(a.config)
				return a, nil
			case "esc":
				a.immersive = false
				a.cache.artRows = ""
				if a.artwork.UsesSixel() {
					return a, tea.ClearScreen
				}
				return a, nil
			case "left", "right":
				delta := int64(10000)
				if key == "left" {
					delta = -10000
				}
				return a, a.seekBy(delta)
			case "q", "ctrl+c", " ", "+", "=", "-", "n", "p", "s", "r", "l", "ctrl+r", "(", ")", "<", ">", "alt+left", "alt+right", "shift+left", "shift+right", "ctrl+left", "ctrl+right":
			default:
				return a, nil
			}
		}
	}
	// Missing, untimed, and synced results can all be reloaded with Ctrl+R.
	// Only an actual error banner owns Esc, so browsing never needs a second keypress.
	if !a.isSearchInputFocused() && a.lyricsVisible() {
		l := a.activeLyricsPtr()
		if key == "ctrl+r" && !l.Loading {
			if a.isStreaming() {
				return a, fetchStreamLyricsCmd(a.studio.live)
			}
			if a.playback.Track != nil {
				a.lyrics.Loading = true
				a.lyrics.Error = ""
				a.lyrics.TrackID = a.playback.Track.ID
				return a, a.fetchLyricsCmd(*a.playback.Track)
			}
		}
		if key == "esc" && l.Error != "" {
			l.SetError("")
			return a, nil
		}
	}

	// Global keys
	switch keyName(msg) {
	case "ctrl+c":
		return a, tea.Quit
	case "ctrl+u":
		if a.updateAvailable && !a.updating && a.latestRelease != nil {
			a.updating = true
			a.status = "Downloading " + a.latestVersion + "..."
			return a, ApplyUpdateCmd(a.latestRelease)
		}
		return a, nil
	case "ctrl+l":
		if a.auth == nil {
			// Re-open the onboarding wizard for users who escaped it.
			a.onboard.Start()
			return a, nil
		}
		a.status = "Opening browser for Spotify login..."
		return a, a.startInteractiveAuthCmd()
	case "ctrl+o":
		// In-app recovery for a wrong/rejected Spotify Client ID (MUS-12):
		// abort any stuck login wait (freeing :8888) and reopen the setup
		// wizard on the Client ID step, pre-filled, so the user can paste a
		// correct one. Finishing the wizard saves it, rebuilds auth, and
		// re-fires login via the existing onboarding path.
		if a.authWaitCancel != nil {
			a.authWaitCancel()
			a.authWaitCancel = nil
		}
		a.home.AuthURL = ""
		a.status = ""
		a.onboard.StartAtClientID(a.config.Spotify.ClientID)
		// The wizard opens straight on the paste step, so send the user to
		// where the Client ID lives at the same time.
		openBrowser("https://developer.spotify.com/dashboard")
		return a, nil
	case "q":
		if a.view != model.ViewSearch || !a.isSearchInputFocused() {
			return a, tea.Quit
		}
	case "tab":
		a.eqFocused = false
		// In search with results: Tab toggles input/results focus
		if a.view == model.ViewSearch && a.search.Results != nil && a.focus == model.FocusContent {
			a.search.ResultsFocused = !a.search.ResultsFocused
			return a, nil
		}
		// Cycle: Sidebar → Content → Right → Sidebar
		switch a.focus {
		case model.FocusSidebar:
			a.focus = model.FocusContent
		case model.FocusContent:
			a.toggleQueue()
		case model.FocusRight:
			a.focus = model.FocusSidebar
		}
		return a, nil
	case "shift+tab", "backtab":
		a.eqFocused = false
		// Reverse cycle: Sidebar ← Content ← Right
		switch a.focus {
		case model.FocusSidebar:
			a.toggleQueue()
		case model.FocusContent:
			a.focus = model.FocusSidebar
		case model.FocusRight:
			a.focus = model.FocusContent
		}
		return a, nil
	case "/":
		if !a.isSearchInputFocused() {
			if isStudioView(a.view) {
				a.focus = model.FocusContent
				a.studio.typing = true
				return a, nil
			}
			if a.client == nil && a.plex.stage == plexBrowse {
				a.openPlex()
				a.plex.filtering = true
				return a, nil
			}
			a.view = model.ViewSearch
			a.focus = model.FocusContent
			a.search.ResultsFocused = false
			// Update sidebar selection to match
			a.sidebar.SelectView(model.ViewSearch)
			return a, nil
		}
	case "E":
		if !a.isSearchInputFocused() && !a.immersive {
			return a.toggleEQ()
		}
	case "T":
		if !a.isSearchInputFocused() && !a.immersive {
			a.config.HideTelemetry = !a.config.HideTelemetry
			_ = config.Save(a.config)
			if a.config.TelemetryEnabled() {
				a.notice("Audio telemetry enabled")
			} else {
				a.notice("Audio telemetry hidden")
			}
			return a, nil
		}
	case "W":
		if !a.isSearchInputFocused() && !a.immersive {
			a.config.HideSidePanel = !a.config.HideSidePanel
			_ = config.Save(a.config)
			if a.config.HideSidePanel {
				a.notice("Side panel hidden · W to show")
			} else {
				a.notice("Side panel visible")
			}
			return a, nil
		}
	case "F":
		if !a.isSearchInputFocused() && !a.immersive {
			a.config.HideSidebar = !a.config.HideSidebar
			if a.config.HideSidebar && a.focus == model.FocusSidebar {
				a.focus = model.FocusContent
			}
			_ = config.Save(a.config)
			if a.config.HideSidebar {
				a.notice("Focus layout · F to show sidebar")
			} else {
				a.notice("Sidebar visible")
			}
			return a, nil
		}
	}
	// Arrow keys for panel switching (unless typing in search). Focused
	// Settings, Equalizer, and DJ Automix panels keep ←/→ for adjusting values.
	panelOwnsArrows := a.focus == model.FocusContent && (a.view == model.ViewSettings || a.view == model.ViewEqualizer || a.view == model.ViewMix)
	settingsOwnsKeys := panelOwnsArrows
	if !a.isSearchInputFocused() && !panelOwnsArrows {
		if a.focus == model.FocusSidebar {
			if a.width >= 112 {
				// Wide vertical sidebar: → enters the selected view (just like Enter),
				// making ←/→ strictly spatial: Sidebar ↔ Main View ↔ Queue.
				if key == "right" {
					return a.activateView(a.sidebar.CurrentView())
				}
				if key == "left" {
					return a, nil
				}
			} else if key == "left" || key == "right" {
				// Compact horizontal top tab bar: ←/→ switches tabs.
				if key == "left" {
					a.sidebar.Up()
				} else {
					a.sidebar.Down()
				}
				if v := a.sidebar.CurrentView(); v != model.ViewVisualizer {
					a.view = v
					return a, a.onViewEnter()
				}
				return a, nil
			}
		}
		switch keyName(msg) {
		case "left":
			switch a.focus {
			case model.FocusContent:
				if a.width >= 112 && a.config.HideSidebar {
					a.config.HideSidebar = false
					_ = config.Save(a.config)
				}
				a.focus = model.FocusSidebar
				a.sidebar.SelectView(a.view)
				return a, nil
			case model.FocusRight:
				a.focus = model.FocusContent
				return a, nil
			}
		case "right":
			switch a.focus {
			case model.FocusContent:
				a.toggleQueue()
				return a, nil
			}
		}
	}

	// Playback keys (unless typing in search). The Import screen is
	// excluded: it owns letters that collide with playback bindings,
	// notably r (reconnect service vs cycle repeat), and this switch
	// returns early, so the Import error screen's "r: reconnect" hint
	// silently cycled repeat mode instead of reconnecting.
	if !a.isSearchInputFocused() && (a.immersive || a.view != model.ViewImport || a.focus == model.FocusRight || key != "r") {
		studioOwnsP := isStudioView(a.view) && a.focus == model.FocusContent && !a.immersive && key == "p"
		eqOwnsR := a.view == model.ViewEqualizer && a.focus == model.FocusContent && key == "r"
		if !studioOwnsP && !eqOwnsR {
			switch keyName(msg) {
			case " ":
				return a.transportButton(mpris.CmdPlayPause)
			case "+", "=", "-":
				step := 5
				if key == "-" {
					step = -5
				}
				a.setVolumeAll(a.playback.Volume + step)
				return a, nil
			case "m":
				// Mute outside immersive visualizer (unless Playlists track move or Plex setup uses 'm').
				inPlaylistMove := a.view == model.ViewPlaylists && a.focus == model.FocusContent && !a.pls.selected && a.playlist.Mode == components.PlaylistModeTracks
				inPlexSetup := a.view == model.ViewPlex && a.plex.stage != plexBrowse
				if !a.immersive && !inPlaylistMove && !inPlexSetup {
					a.toggleMute()
					return a, nil
				}
			case "(", ")", "alt+left", "alt+right":
				delta := int64(1000)
				if key == "(" || key == "alt+left" {
					delta = -1000
				}
				return a, a.seekBy(delta)
			case "<", ">", "shift+left", "shift+right":
				delta := int64(10000)
				if key == "<" || key == "shift+left" {
					delta = -10000
				}
				return a, a.seekBy(delta)
			case "ctrl+left", "ctrl+right":
				delta := int64(30000)
				if key == "ctrl+left" {
					delta = -30000
				}
				return a, a.seekBy(delta)
			case "x":
				if a.isStreaming() && a.focus != model.FocusRight && a.view != model.ViewPlaylists && a.view != model.ViewMix {
					a.studio.stopBroadcast(&a)
					a.notice("Returned to saved music queue")
					return a, nil
				}
			case "n":
				return a.transportButton(mpris.CmdNext)
			case "p":
				return a.transportButton(mpris.CmdPrevious)
			case "s":
				if a.isStreaming() && !a.desktop && a.studio.live.list.music() {
					a.streamShuffle()
					return a, nil
				}
				a.toggleShuffle()
				return a, nil
			case "r":
				if a.isStreaming() && !a.desktop && a.studio.live.list.music() {
					a.streamCycleRepeat()
					return a, nil
				}
				a.setRepeat(a.queue.Repeat.Next())
				a.notice("Repeat " + strings.ToLower(a.queue.Repeat.String()))
				return a, nil
			case "b", "B":
				// Cycle visualizer scenes right from Now Playing (matching musicGUI's b/B).
				if !a.immersive && a.view == model.ViewHome && a.focus == model.FocusContent {
					if key == "b" {
						a.viz.NextStyle()
					} else {
						a.viz.PrevStyle()
					}
					a.sceneChosen = true
					a.config.VisualizerScene = a.viz.Style()
					_ = config.Save(a.config)
					a.notice("Visualizer · " + a.viz.Style())
					return a, nil
				}
			case "l":
				// Focused Settings/Mix/EQ panels use l (vim-right) to adjust values;
				// everywhere else it toggles lyrics (and switches right aside to Lyrics).
				if settingsOwnsKeys && !a.immersive {
					break
				}
				a.showLyrics = !a.showLyrics
				if a.showLyrics {
					a.rightTab = 1
					a.noticeText = ""
				} else {
					a.notice("Lyrics hidden  ·  l to show")
				}
				return a, nil
			}
		}
	}

	// Some views take over the entire center panel and should receive
	// keys regardless of whether the sidebar is focused; otherwise
	// reaching them via the sidebar (where focus stays on Sidebar)
	// leaves Esc and j/k unrouted.
	switch a.view {
	case model.ViewHelp:
		return a.handleContentKey(msg)
	case model.ViewImport:
		if a.focus == model.FocusContent || key == "r" || key == "esc" {
			return a.handleContentKey(msg)
		}
	}

	switch a.focus {
	case model.FocusSidebar:
		return a.handleNavKey(msg)
	case model.FocusRight:
		return a.handleRightKey(msg)
	default:
		return a.handleContentKey(msg)
	}
}

func (a App) handleOnboardKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	s := keyName(msg)

	switch s {
	case "ctrl+c":
		return a, tea.Quit
	case "esc":
		a.onboard.Close()
		return a, nil
	case "left":
		a.onboard.Prev()
		return a, nil
	case "h":
		// Vim-style back, but only where there's no text field to type into;
		// on the paste-Client-ID step 'h' is a character, not a navigation key.
		if !a.onboard.OnFinalStep() {
			a.onboard.Prev()
			return a, nil
		}
	}

	if a.onboard.OnFinalStep() {
		switch s {
		case "enter":
			clientID := a.onboard.ClientID()
			if clientID == "" {
				a.onboard.Error = "Client ID can't be empty"
				return a, nil
			}
			oldPlaybackID := a.config.Spotify.ClientID
			a.config.Spotify.ClientID = clientID
			if err := config.Save(a.config); err != nil {
				a.onboard.Error = "Failed to save config: " + err.Error()
				return a, nil
			}
			// The import's "reuse playback app" path borrows this client
			// id. If the id changed, the stored import token was issued
			// under the OLD app and can only fail with invalid_client on
			// refresh: drop it and rebuild the import client against the
			// new app. (The import wizard guards its own saves the same
			// way; this is the other place the effective id can change.)
			if oldPlaybackID != clientID && a.config.Import.SpotifyClientID == "" && a.importClient != nil {
				if dir, _ := config.ConfigDir(); dir != "" {
					dir += "/import"
					_ = os.Remove(filepath.Join(dir, "spotify.json"))
					if c, err := importbackend.NewClient(
						dir,
						oauth.GoogleConfig{ClientID: a.config.Import.GoogleClientID, ClientSecret: a.config.Import.GoogleClientSecret},
						oauth.SpotifyConfig{ClientID: clientID, ClientSecret: a.config.Import.SpotifyClientSecret},
					); err == nil {
						a.importClient = c
					}
				}
			}
			a.auth = sp.NewAuth(clientID)
			a.onboard.Close()
			a.status = "Opening browser for Spotify login..."
			return a, a.startInteractiveAuthCmd()
		case "backspace":
			a.onboard.Backspace()
			return a, nil
		default:
			if len(s) == 1 && s[0] >= 32 && s[0] < 127 {
				a.onboard.InputChar(rune(s[0]))
				return a, nil
			}
			for _, r := range typedRunes(msg) {
				a.onboard.InputChar(r)
			}
			return a, nil
		}
	}

	// Non-final steps: advance on enter / right, open browser on 'o', quick default Spotify on 'D' (step 0).
	switch s {
	case "d", "D":
		if a.onboard.Step == 0 {
			a.config.Spotify.ClientID = sp.DefaultClientID
			if err := config.Save(a.config); err != nil {
				a.onboard.Error = "Failed to save config: " + err.Error()
				return a, nil
			}
			a.auth = sp.NewAuth(sp.DefaultClientID)
			a.onboard.Close()
			a.status = "Opening browser for quick Spotify sign-in (shared Client ID)..."
			return a, a.startInteractiveAuthCmd()
		}
		return a, nil
	case "enter", "right", "l":
		a.onboard.Next()
		if a.onboard.OnFinalStep() {
			// Landing on the paste-Client-ID step; take the user straight
			// to where the Client ID lives so they don't have to hunt.
			openBrowser("https://developer.spotify.com/dashboard")
		}
		return a, nil
	case "o", "O":
		if a.onboard.Step == 1 {
			openBrowser("https://developer.spotify.com/dashboard")
		}
		return a, nil
	}
	return a, nil
}

func (a App) handleImportSetupKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	s := keyName(msg)

	switch s {
	case "ctrl+c":
		return a, tea.Quit
	case "esc":
		a.importsetup.Close()
		return a, nil
	case "ctrl+u":
		// Clear the field under the cursor; essential for replacing a
		// masked secret you can't read.
		a.importsetup.ClearField()
		return a, nil
	case "left", "h":
		if !a.importsetup.IsInputStep() {
			a.importsetup.Prev()
			return a, nil
		}
	}

	// Final "Done" step: Enter saves + closes.
	if a.importsetup.IsFinalStep() && s == "enter" {
		gID, gSecret, sClientID, sSecret := a.importsetup.Trimmed()
		if !a.importsetup.Complete() {
			a.importsetup.Error = "All required fields must be filled; go back and fill them in."
			return a, nil
		}
		// Detect app-switch so we can invalidate the stored Spotify
		// token (tied to the old client_id, useless once the app
		// changes). Comparing effective client_ids: what we were
		// using vs what we will now use.
		oldSpotifyID := a.config.SpotifyImportClientID()
		a.config.Import.GoogleClientID = gID
		a.config.Import.GoogleClientSecret = gSecret
		a.config.Import.SpotifyClientID = sClientID // empty when reusing playback app
		a.config.Import.SpotifyClientSecret = sSecret
		newSpotifyID := a.config.SpotifyImportClientID()

		if err := config.Save(a.config); err != nil {
			a.importsetup.Error = "Failed to save config: " + err.Error()
			return a, nil
		}
		dir, _ := config.ConfigDir()
		if dir != "" {
			dir += "/import"
		}
		// If the Spotify app changed, drop the old token file so
		// AuthSpotify re-runs against the new app next time.
		if oldSpotifyID != newSpotifyID {
			_ = os.Remove(filepath.Join(dir, "spotify.json"))
		}
		client, err := importbackend.NewClient(
			dir,
			oauth.GoogleConfig{ClientID: gID, ClientSecret: gSecret},
			oauth.SpotifyConfig{ClientID: newSpotifyID, ClientSecret: sSecret},
		)
		if err != nil {
			a.importsetup.Error = "Couldn't initialise import client: " + err.Error()
			return a, nil
		}
		a.importClient = client
		a.importv = components.NewImport()
		a.importsetup.Close()
		return a, nil
	}

	// Choice step (Spotify app strategy): j/k to move, Enter to confirm.
	if a.importsetup.IsChoiceStep() {
		switch s {
		case "j", "down":
			a.importsetup.CycleChoice(+1)
			return a, nil
		case "k", "up":
			a.importsetup.CycleChoice(-1)
			return a, nil
		case "enter", "right", "l":
			a.importsetup.Error = ""
			a.importsetup.Next()
			return a, nil
		}
		return a, nil
	}

	// Input steps: type into the active field.
	if a.importsetup.IsInputStep() {
		switch s {
		case "tab":
			a.importsetup.SwitchField()
			return a, nil
		case "enter":
			// Validate this step's fields before advancing.
			if a.importsetup.Step == 5 {
				if g, gs, _, _ := a.importsetup.Trimmed(); g == "" || gs == "" {
					a.importsetup.Error = "Both Client ID and Client Secret are required."
					return a, nil
				}
			} else if a.importsetup.Step == 8 {
				_, _, sID, ss := a.importsetup.Trimmed()
				if ss == "" {
					a.importsetup.Error = "Spotify Client Secret is required."
					return a, nil
				}
				if a.importsetup.SpotifyUseDedicated && sID == "" {
					a.importsetup.Error = "Spotify Client ID is required for the dedicated app."
					return a, nil
				}
			}
			a.importsetup.Error = ""
			a.importsetup.Next()
			return a, nil
		case "backspace":
			a.importsetup.Backspace()
			return a, nil
		default:
			rs := typedRunes(msg)
			if len(rs) > 1 {
				a.importsetup.Paste(string(rs))
				return a, nil
			}
			if len(s) == 1 && s[0] >= 32 && s[0] < 127 {
				a.importsetup.InputChar(rune(s[0]))
				return a, nil
			}
			for _, r := range rs {
				a.importsetup.InputChar(r)
			}
			return a, nil
		}
	}

	// Non-input, non-choice, non-final steps: navigation + browser-open.
	switch s {
	case "enter", "right", "l":
		a.importsetup.Error = ""
		a.importsetup.Next()
		return a, nil
	case "o", "O":
		if url := a.importsetup.URLForStep(); url != "" {
			openBrowser(url)
		}
		return a, nil
	}
	return a, nil
}

func (a App) handleModalKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if keyName(msg) == "enter" && a.modal.Action == components.ActionSavePlex {
		return a.submitPlexSave()
	}
	if keyName(msg) == "enter" && a.modal.Action == components.ActionEditPlexTrack {
		return a.submitPlexTrackEdit()
	}
	if a.modal.Action == components.ActionEditPlexTrack && keyName(msg) == "esc" {
		a.plex.editOrig = nil
	}
	if a.modal.Action == components.ActionReplaceQueue && (keyName(msg) == "n" || keyName(msg) == "N" || keyName(msg) == "esc") {
		a.edit.replace = nil
	}
	switch a.modal.Kind {
	case components.ModalConfirm:
		switch keyName(msg) {
		case "y", "Y":
			switch a.modal.Action {
			case components.ActionReplaceQueue:
				a.modal.Close()
				tracks := a.edit.replace
				a.edit.replace = nil
				return a.replaceQueue(tracks, a.edit.replaceAt)
			case components.ActionDeletePlaylist:
				id := a.modal.TargetID
				a.modal.Close()
				if a.client != nil {
					return a, DeletePlaylistCmd(a.client, id)
				}
			case components.ActionRemoveTrack:
				id := a.modal.TargetID
				uri := a.modal.TrackURI
				a.modal.Close()
				if a.client != nil {
					return a, RemoveTrackFromPlaylistCmd(a.client, id, uri)
				}
			case components.ActionConsolidateDuplicates:
				groups := a.findDuplicatePlaylists()
				a.modal.Close()
				a.status = "Consolidating duplicate playlists..."
				if a.client != nil && len(groups) > 0 {
					return a, ConsolidateDuplicatesCmd(a.client, groups)
				}
			case components.ActionDeleteEmptyPlaylists:
				empty := a.findEmptyPlaylists()
				a.modal.Close()
				a.status = "Deleting empty playlists..."
				if a.client != nil && len(empty) > 0 {
					return a, DeleteEmptyPlaylistsCmd(a.client, empty)
				}
			case components.ActionRestorePlaylists:
				a.modal.Close()
				a.status = "Restoring playlists from backup..."
				if a.client != nil {
					return a, RestorePlaylistsCmd(a.client)
				}
			}
			a.modal.Close()
		case "n", "N", "esc":
			a.modal.Close()
		}

	case components.ModalInput:
		s := keyName(msg)
		switch s {
		case "enter":
			name := strings.TrimSpace(a.modal.Input1)
			if name != "" && a.client != nil {
				desc := a.modal.Input2
				action := a.modal.Action
				targetID := a.modal.TargetID
				a.modal.Close()
				switch action {
				case components.ActionCreatePlaylist:
					return a, CreatePlaylistCmd(a.client, name, desc)
				case components.ActionEditPlaylist:
					return a, UpdatePlaylistCmd(a.client, targetID, name, desc)
				}
			}
		case "esc":
			a.modal.Close()
		case "tab", "down":
			a.modal.StepField(1)
		case "shift+tab", "backtab", "up":
			a.modal.StepField(-1)
		case "left":
			a.modal.MoveCursor(-1)
		case "right":
			a.modal.MoveCursor(1)
		case "ctrl+u":
			a.modal.ClearField()
		case "backspace":
			a.modal.Backspace()
		default:
			if len(s) == 1 && s[0] >= 32 && s[0] < 127 {
				a.modal.InputChar(rune(s[0]))
			} else {
				for _, r := range typedRunes(msg) {
					a.modal.InputChar(r)
				}
			}
		}

	case components.ModalPicker:
		switch keyName(msg) {
		case "j", "down":
			a.modal.Down()
		case "k", "up":
			a.modal.Up()
		case "enter":
			if a.modal.PickerSelected < len(a.modal.PickerItems) && a.client != nil {
				pl := a.modal.PickerItems[a.modal.PickerSelected]
				uri := a.modal.TrackURI
				action := a.modal.Action
				fromID := a.modal.TargetID
				a.modal.Close()
				if action == components.ActionMoveTrack {
					return a, MoveTrackCmd(a.client, fromID, pl.ID, uri)
				}
				return a, AddTrackToPlaylistCmd(a.client, pl.ID, uri)
			}
		case "esc":
			a.modal.Close()
		}
	}
	return a, nil
}

// findDuplicatePlaylists returns groups of playlists that share the same name.
func (a App) findDuplicatePlaylists() [][]model.Playlist {
	byName := make(map[string][]model.Playlist)
	for _, pl := range a.playlist.Items {
		key := strings.ToLower(strings.TrimSpace(pl.Name))
		byName[key] = append(byName[key], pl)
	}
	var groups [][]model.Playlist
	for _, group := range byName {
		if len(group) >= 2 {
			groups = append(groups, group)
		}
	}
	return groups
}

func (a App) findEmptyPlaylists() []model.Playlist {
	var empty []model.Playlist
	for _, pl := range a.playlist.Items {
		if pl.TrackCount == 0 {
			empty = append(empty, pl)
		}
	}
	return empty
}

func (a App) isSearchInputFocused() bool {
	return a.view == model.ViewSearch && a.focus == model.FocusContent && !a.search.ResultsFocused
}

func (a App) lyricsVisible() bool {
	if a.resumePending {
		return false
	}
	if a.immersive {
		return a.showLyrics && !a.sceneOnly
	}
	if a.view == model.ViewPlex && a.plex.stage != plexBrowse {
		return false
	}
	if a.view == model.ViewHelp {
		return false
	}
	if a.view == model.ViewLyrics {
		return a.focus != model.FocusRight
	}
	if a.width < 80 && (a.focus == model.FocusRight || (a.height > 0 && a.height < 15)) {
		return false
	}
	return a.showLyrics && a.playback.Track != nil
}

func (a App) handleNavKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyName(msg) {
	case "j", "down":
		a.sidebar.Down()
		v := a.sidebar.CurrentView()
		if v != model.ViewVisualizer {
			a.view = v
			return a, a.onViewEnter()
		}
		return a, nil
	case "k", "up":
		a.sidebar.Up()
		v := a.sidebar.CurrentView()
		if v != model.ViewVisualizer {
			a.view = v
			return a, a.onViewEnter()
		}
		return a, nil
	case "enter", "l":
		return a.activateView(a.sidebar.CurrentView())
	case "d", "x", "c", "e":
		// Forward playlist management keys when on the Playlists nav item
		if a.view == model.ViewPlaylists && !a.pls.selected && a.client != nil && a.playlist.Mode == components.PlaylistModeList {
			return a.managePlaylist(msg)
		}
	}
	return a, nil
}

func (a App) managePlaylist(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyName(msg) {
	case "d", "x":
		if a.playlist.Selected < len(a.playlist.Items) {
			pl := a.playlist.Items[a.playlist.Selected]
			// Always confirm: an empty playlist that's yours can still
			// only be "unfollowed" via the Spotify API, and the API has
			// no way to list it back afterwards. No instant-delete.
			msg := fmt.Sprintf(
				"Remove \"%s\" (%d tracks) from your library?\n\n"+
					"This unfollows the playlist. You'll still own it on Spotify, but it will\n"+
					"disappear from musicTUI and cannot be restored automatically.",
				pl.Name, pl.TrackCount,
			)
			a.modal.ShowConfirm("Remove from Library", msg,
				components.ActionDeletePlaylist, pl.ID)
		}
	case "c":
		a.modal.ShowInput("Create Playlist", "Name", "", "Description (optional)", "", components.ActionCreatePlaylist, "")
	case "e":
		if a.playlist.Selected < len(a.playlist.Items) {
			pl := a.playlist.Items[a.playlist.Selected]
			a.modal.ShowInput("Edit Playlist", "Name", pl.Name, "Description", pl.Description, components.ActionEditPlaylist, pl.ID)
		}
	}
	return a, nil
}

// onViewEnter triggers data fetching when navigating to a view.
func (a App) onViewEnter() tea.Cmd {
	switch a.view {
	case model.ViewMix:
		return a.ensureMixIndex()
	case model.ViewLibrary:
		if a.client != nil && a.library.NeedsFetch() {
			a.library.Loading = true
			return FetchLibraryCmd(a.client, 0)
		}
	case model.ViewPlaylists:
		if a.pls.selected || a.client == nil {
			return nil
		}
		if a.playlist.NeedsFetch() {
			a.playlist.Loading = true
			return FetchPlaylistsCmd(a.client, 0)
		}
	default:
		if isStudioView(a.view) {
			return a.enterStudioView(a.view)
		}
	}
	return nil
}

func (a App) handleContentKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if isStudioView(a.view) {
		return a.handleStudioKey(msg)
	}
	switch a.view {
	case model.ViewMix:
		return a.handleMixKey(msg)
	case model.ViewEqualizer:
		return a.handleEQKey(msg)
	case model.ViewQueue:
		return a.handleRightKey(msg)
	case model.ViewPlex:
		return a.handlePlexKey(msg)
	case model.ViewSearch:
		return a.handleSearchKey(msg)
	case model.ViewLibrary:
		return a.handleLibraryKey(msg)
	case model.ViewPlaylists:
		return a.handlePlaylistKey(msg)
	case model.ViewLyrics:
		pos, _ := a.activeLyricTimes()
		switch keyName(msg) {
		case "j", "down":
			a.activeLyricsPtr().MoveCursor(1, pos)
		case "k", "up":
			a.activeLyricsPtr().MoveCursor(-1, pos)
		case "enter":
			if ms, ok := a.activeLyrics().SelectedLineTimeMs(); ok {
				return a, a.seekTo(ms)
			}
		case "esc", "h":
			a.focus = model.FocusSidebar
		}
	case model.ViewImport:
		switch keyName(msg) {
		case "enter":
			// Enter on the sidebar moves focus to content; Enter on
			// content runs the import state machine.
			if a.focus == model.FocusSidebar {
				a.focus = model.FocusContent
				return a, nil
			}
			return a.handleImportEnter()
		case "r":
			if a.importv.Stage == components.ImportStageError && a.importClient != nil {
				advice := components.ImportErrorAdviceFor(a.importv.Err)
				if advice.Service != "" {
					a.importv.Stage = components.ImportStageAwaitingAuth
					a.importv.AuthBrowserOpenedFor = advice.Service
					a.importv.Err = nil
					if advice.Service == "youtube" {
						a.importv.YouTubeConnected = false
					}
					if advice.Service == "spotify" {
						a.importv.SpotifyConnected = false
					}
					return a, ReauthServiceCmd(a.importClient, advice.Service)
				}
			}
			// Retry the OAuth flow for whichever service still needs auth.
			if a.importv.Stage == components.ImportStageAwaitingAuth && a.importClient != nil {
				if next := a.importv.NextServiceToConnect(); next != "" {
					a.importv.AuthBrowserOpenedFor = next
					return a, AuthServiceCmd(a.importClient, next)
				}
			}
		case "esc", "h":
			// Cancel any active SSE stream when leaving the view so the
			// goroutine cleans up: events can resume on re-entry via
			// the cached session + GET /jobs/{id} fallback.
			if a.importEventsCancel != nil {
				a.importEventsCancel()
				a.importEventsCancel = nil
				a.importEvents = nil
			}
			a.focus = model.FocusSidebar
		case "j", "down", "k", "up":
			// No in-view list to scroll through; delegate to the
			// sidebar so the user can still move to other views. This
			// is important because handleKey special-routes ViewImport
			// to handleContentKey even when focus is on the sidebar.
			return a.handleNavKey(msg)
		case "c":
			// Re-open the setup wizard. Useful for switching Spotify
			// strategy (shared → dedicated) after hitting rate limits,
			// or re-pasting a rotated client secret.
			a.importsetup.Start(
				a.config.Import.GoogleClientID,
				a.config.Import.GoogleClientSecret,
				a.config.Import.SpotifyClientID,
				a.config.Import.SpotifyClientSecret,
			)
			return a, nil
		}
	case model.ViewHelp:
		switch keyName(msg) {
		case "j", "down":
			a.help.ScrollDown()
		case "k", "up":
			a.help.ScrollUp()
		case "pgdown":
			a.help.ScrollPos += max(1, a.height-10)
		case "pgup":
			a.help.ScrollPos = max(0, a.help.ScrollPos-max(1, a.height-10))
		case "esc", "h", "?", "f1":
			// Return to whatever view we came from; fall back to Home.
			target := a.prevView
			if target == model.ViewHelp {
				target = model.ViewHome
			}
			a.view = target
			for i, item := range a.sidebar.Items {
				if item.View == target {
					a.sidebar.Selected = i
					break
				}
			}
		}
	case model.ViewSettings:
		switch keyName(msg) {
		case "j", "down":
			a.settings.Down()
		case "k", "up":
			a.settings.Up()
		// Enter opens/runs interactive rows (EQ, Plex, Spotify, Theme picker) or steps forward;
		// ←/→/l cycle values directly without leaving Settings.
		case "enter":
			switch a.settings.SelectedKey() {
			case "equalizer":
				return a.activateView(model.ViewEqualizer)
			case "plex_connect":
				a.openPlex()
				return a, nil
			case "spotify_connect":
				if a.auth == nil {
					a.onboard.Start()
					return a, nil
				}
				return a, a.startInteractiveAuthCmd()
			case "visual_intensity":
				a.config.VisualIntensity = 100
				a.viz.SetVisualIntensity(100)
				_ = config.Save(a.config)
				a.notice("Visual intensity reset to 100%")
				return a, nil
			case "lyrics_offset":
				a.adjustLyricTiming("\\", true)
				a.notice("Lyrics timing reset to 0 ms")
				return a, nil
			default:
				a.changeSetting(1)
			}
		case "l", "right":
			a.changeSetting(1)
		case "left":
			a.changeSetting(-1)
		case "esc", "h":
			a.focus = model.FocusSidebar
		}
	default:
		switch keyName(msg) {
		case "esc", "h":
			a.focus = model.FocusSidebar
		}
	}
	return a, nil
}

// changeSetting applies a value change to the selected settings row and
// persists it: booleans flip, multi-choice settings step by delta.
func (a *App) changeSetting(delta int) {
	key := a.settings.SelectedKey()
	switch key {
	case "theme":
		a.cycleTheme(delta)
	case "equalizer":
		a.config.CycleEQ(delta)
		a.applyEQAll()
	case "equalizer_bypass":
		a.config.Bypass = !a.config.Bypass
		a.applyEQAll()
	case "check_duplicates":
		a.config.CheckDuplicates = !a.config.CheckDuplicates
		_ = config.Save(a.config)
	case "auto_enrich_plex":
		a.config.NoAutoEnrichPlex = !a.config.NoAutoEnrichPlex
		if err := config.Save(a.config); err != nil {
			a.notice("Auto-enrich changed for this session, but could not save config")
		}
	case "visualizer_scene":
		if delta >= 0 {
			a.viz.NextStyle()
		} else {
			a.viz.PrevStyle()
		}
		a.sceneChosen = true
		a.config.VisualizerScene = a.viz.Style()
		_ = config.Save(a.config)
	case "visualizer_response":
		a.viz.CycleResponse()
		a.config.VisualizerResponse = string(a.viz.Response())
		_ = config.Save(a.config)
	case "volume_reactive":
		a.config.NoVolumeReactive = !a.config.NoVolumeReactive
		a.viz.SetVolumeReactive(a.config.VolumeReactiveEnabled())
		_ = config.Save(a.config)
	case "visual_intensity":
		next := min(200, max(0, a.config.VisualIntensityPct()+delta*10))
		a.config.VisualIntensity = next
		a.viz.SetVisualIntensity(next)
		_ = config.Save(a.config)
	case "telemetry":
		a.config.HideTelemetry = !a.config.HideTelemetry
		_ = config.Save(a.config)
	case "side_panel":
		a.config.HideSidePanel = !a.config.HideSidePanel
		_ = config.Save(a.config)
	case "sidebar":
		a.config.HideSidebar = !a.config.HideSidebar
		if a.config.HideSidebar && a.focus == model.FocusSidebar {
			a.focus = model.FocusContent
		}
		_ = config.Save(a.config)
	case "spotify_backend":
		if strings.EqualFold(strings.TrimSpace(a.config.Spotify.Backend), "soloist") {
			a.config.Spotify.Backend = "librespot"
			a.notice("Spotify backend · librespot (built-in)")
		} else {
			a.config.Spotify.Backend = "soloist"
			a.notice("Spotify backend · Soloist (run musicTUI --soloist-status for setup)")
		}
		_ = config.Save(a.config)
	case "yt_dlp_cookies":
		choices := config.CookiesBrowserChoices
		cur := config.NormalizeCookiesBrowser(a.config.YTDLPCookiesFrom)
		idx := 0
		for i, c := range choices {
			if c == cur {
				idx = i
				break
			}
		}
		step := 1
		if delta < 0 {
			step = -1
		}
		next := choices[(idx+step+len(choices))%len(choices)]
		a.config.YTDLPCookiesFrom = next
		a.studio.setCookiesFrom(next)
		_ = config.Save(a.config)
		if next == "" {
			a.notice("Browser cookies disabled (anonymous public streams only)")
		} else {
			a.notice("Browser cookies · " + next + " (opt-in; see README for trade-offs)")
		}
	case "lyrics_offset":
		if delta >= 0 {
			a.adjustLyricTiming("]", true)
		} else {
			a.adjustLyricTiming("[", true)
		}
	case "show_all_sources":
		a.config.ShowAllSources()
		a.sidebar.SetHiddenSources(nil)
		_ = config.Save(a.config)
		a.notice("All sidebar sources restored")
	default:
		if src, ok := strings.CutPrefix(key, "source:"); ok {
			a.config.ToggleSource(src)
			a.sidebar.SetHiddenSources(a.config.HiddenSourceList())
			_ = config.Save(a.config)
		}
	}
}

// cycleTheme steps the Theme setting through theme.Options() (Auto, then
// every built-in dark → medium → light), persists the choice, and re-resolves
// the active theme immediately. The View fingerprint keys off the theme, so
// every memoized panel repaints on the next frame; the switch is live, no
// restart. Auto re-resolves against the background captured at startup.
func (a *App) cycleTheme(delta int) {
	opts := theme.Options()
	cur := a.config.Theme
	if cur == "" {
		cur = theme.Auto
	}
	idx := 0 // unknown names (config typos) restart the cycle at Auto
	for i, k := range opts {
		if k == cur {
			idx = i
			break
		}
	}
	idx = ((idx+delta)%len(opts) + len(opts)) % len(opts)
	a.setTheme(opts[idx])
}

func (a *App) setTheme(key string) {
	a.config.Theme = key
	_ = config.Save(a.config)
	a.theme = theme.ForTerminal(a.config.Theme, a.termBg)
	a.syncVizTheme()
}

func (a App) handleLibraryKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyName(msg) {
	case "j", "down":
		a.library.Down()
		if a.library.NeedsMore() && a.client != nil {
			a.library.Loading = true
			return a, FetchLibraryCmd(a.client, a.library.NextOffset())
		}
	case "k", "up":
		a.library.Up()
	case "esc", "h":
		a.focus = model.FocusSidebar
	}
	return a, nil
}

func (a App) handleSearchKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if a.search.ResultsFocused {
		key := keyName(msg)
		switch key {
		case "j", "down":
			a.search.Down()
			// Auto-fetch more results when near the bottom
			if a.search.NeedsMore() && a.client != nil {
				a.search.Loading = true
				return a, SearchMoreCmd(a.client, a.search.Query, a.search.NextOffset())
			}
		case "k", "up":
			a.search.Up()
		case "enter":
			kind, item := a.search.SelectedItem()
			switch kind {
			case "artist":
				if art, ok := item.(model.Artist); ok && a.client != nil {
					a.status = "Albums by " + art.Name
					return a, FetchArtistAlbumsCmd(a.client, art, 0)
				}
			case "album":
				if alb, ok := item.(model.Album); ok && a.client != nil {
					a.status = "Tracks from " + alb.Name
					return a, FetchAlbumTracksCmd(a.client, alb, 0)
				}
			case "playlist":
				if pl, ok := item.(model.Playlist); ok && a.client != nil {
					a.openPlaylists()
					a.pls.selected = false
					a.playlist.Mode = components.PlaylistModeTracks
					a.playlist.CurrentID, a.playlist.CurrentName = pl.ID, pl.Name
					a.playlist.Tracks = nil
					a.playlist.TrackSelected = 0
					a.playlist.TracksLoading = true
					a.playlist.Error = ""
					return a, FetchPlaylistTracksCmd(a.client, pl.ID, 0)
				}
			}
		case "esc":
			// Try to go back in search history before exiting
			if a.search.PopResults() {
				a.status = ""
				return a, nil
			}
			a.focus = model.FocusSidebar
		}
		return a, nil
	}

	// Input mode
	switch keyName(msg) {
	case "ctrl+u":
		a.search.Clear()
	case "backspace":
		a.search.Backspace()
	case "enter":
		if a.client == nil {
			a.status = "Ctrl+L connects Spotify · Esc returns"
			return a, nil
		}
		if a.search.Submit() {
			return a, SearchCmd(a.client, a.search.Query)
		}
	case "esc":
		if a.search.Query == "" {
			a.focus = model.FocusSidebar
		} else {
			a.search.Clear()
		}
	default:
		// Any printable character (including space)
		s := keyName(msg)
		if len(s) == 1 && s[0] >= 32 && s[0] < 127 {
			a.search.InputChar(rune(s[0]))
		} else {
			for _, r := range typedRunes(msg) {
				a.search.InputChar(r)
			}
		}
	}
	return a, nil
}

func (a App) handlePlaylistKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if keyName(msg) == "t" {
		a.pls.selected = !a.pls.selected
		a.status = ""
		return a, a.onViewEnter()
	}
	if a.pls.selected {
		return a.plexPlaylistKey(keyName(msg))
	}
	if a.client == nil {
		if keyName(msg) == "esc" || keyName(msg) == "h" {
			a.focus = model.FocusSidebar
		}
		return a, nil
	}
	if a.playlist.Mode == components.PlaylistModeList {
		switch keyName(msg) {
		case "c", "e", "d", "x":
			return a.managePlaylist(msg)
		}
	}
	switch keyName(msg) {
	case "j", "down":
		a.playlist.Down()
	case "k", "up":
		a.playlist.Up()
	case "enter":
		if !a.pendingShuffle.plex {
			a.pendingShuffle = pendingShuffleIntent{}
		}
		if id, ok := a.playlist.Select(); ok && a.client != nil {
			return a, FetchPlaylistTracksCmd(a.client, id, 0)
		}
	case "Z":
		if a.playlist.Mode == components.PlaylistModeList {
			if id, ok := a.playlist.Select(); ok && a.client != nil {
				a.pendingShuffle = pendingShuffleIntent{active: true, plex: false, playlistID: id}
				return a, FetchPlaylistTracksCmd(a.client, id, 0)
			}
		}
	case "d", "x":
		if a.playlist.Mode == components.PlaylistModeTracks {
			if t := a.playlist.SelectedTrack(); t != nil {
				a.modal.ShowConfirm("Remove Track",
					fmt.Sprintf("Remove \"%s\" from this playlist? (y/n)", t.Name),
					components.ActionRemoveTrack, a.playlist.CurrentID)
				a.modal.TrackURI = t.URI
			}
		}
	case "m":
		if a.playlist.Mode == components.PlaylistModeTracks {
			if t := a.playlist.SelectedTrack(); t != nil && len(a.playlist.Items) > 0 {
				a.modal.ShowPicker("Move to Playlist", a.playlist.Items, t.URI)
				a.modal.Action = components.ActionMoveTrack
				a.modal.TargetID = a.playlist.CurrentID // source playlist
			}
		}
	case "R":
		// Restore playlists removed by a previous merge/cleanup, using the
		// most recent on-disk backup.
		bf, path, err := sp.LoadLatestBackup()
		if err != nil {
			a.status = "No playlist backup found to restore from"
			return a, nil
		}
		msg := fmt.Sprintf(
			"Restore %d playlist(s) from backup?\n\n"+
				"Backup taken: %s\nReason: %s\nFile: %s\n\n"+
				"Each playlist is re-followed by its original ID, or recreated\n"+
				"from the backup if it no longer exists on Spotify.",
			len(bf.Playlists), bf.CreatedAt, bf.Reason, path)
		a.modal.ShowConfirm("Restore Playlists", msg, components.ActionRestorePlaylists, "")
	case "esc", "h":
		a.pendingSong = ""
		if !a.pendingShuffle.plex {
			a.pendingShuffle = pendingShuffleIntent{}
		}
		if !a.playlist.Back() {
			a.focus = model.FocusSidebar
		}
	}
	return a, nil
}

// handleImportEnter drives the Import view's state machine on Enter
// presses. v0.3.0 flow: everything runs locally via the embedded
// importbackend client. Idle → EnsuringSession (just a status
// check) → AwaitingAuth (per-service loopback OAuth, sequential)
// → LoadingLibrary → LibraryLoaded → Importing → Done/Error.
func (a App) handleImportEnter() (tea.Model, tea.Cmd) {
	// If the user hits Enter on the "not configured" screen, launch
	// the import setup wizard rather than dropping into an error.
	if a.importv.Stage == components.ImportStageNotConfigured ||
		a.importClient == nil {
		a.importsetup.Start(
			a.config.Import.GoogleClientID,
			a.config.Import.GoogleClientSecret,
			a.config.Import.SpotifyClientID,
			a.config.Import.SpotifyClientSecret,
		)
		return a, nil
	}
	switch a.importv.Stage {
	case components.ImportStageIdle:
		a.importv.Stage = components.ImportStageEnsuringSession
		return a, CheckServicesCmd(a.importClient)
	case components.ImportStageError:
		if a.importEventsCancel != nil {
			a.importEventsCancel()
			a.importEventsCancel = nil
			a.importEvents = nil
		}
		a.importv.Reset()
		return a, nil
	case components.ImportStageLibraryLoaded:
		return a, StartImportCmd(a.importClient, false /* include_liked */)
	case components.ImportStageDone:
		a.importv.ProgressOverall = 0
		a.importv.ProgressOverallTotal = 0
		a.importv.ProgressDone = 0
		a.importv.ProgressTotal = 0
		a.importv.Matched = 0
		a.importv.Unmatched = 0
		a.importv.Errors = 0
		a.importv.JobURL = ""
		a.importv.Stage = components.ImportStageLoadingLibrary
		return a, LoadLibraryCmd(a.importClient)
	}
	return a, nil
}

// panelMemo caches one panel's rendered string, keyed by a cheap content/geometry
// signature. The key encodes everything that affects the render, so a hit can
// never return stale output: a change to any input changes the key.
type panelMemo struct{ key, val string }

func (m *panelMemo) get(key string, build func() string) string {
	if m.key == key && m.val != "" {
		return m.val
	}
	v := build()
	m.key, m.val = key, v
	return v
}

// viewCache holds the memo slots for the panels that are static (or near-static)
// during playback. The visualizer panel is deliberately NOT cached; it renders
// live every frame.
type viewCache struct {
	// Keep recent successful cues in memory only. Some Plex servers
	// return empty lyrics on a second request for the same track.
	recent      [8]components.Lyrics
	lyricSource *plex.Client

	welcome, home, nav, rail        panelMemo
	progress, equalizer, title, art panelMemo

	// artRows is the last frame's content of the screen rows the sixel cover
	// occupies. Bubble Tea rewrites a whole line when any column on it changes,
	// which erases the pixels: so when these rows differ, the image must be
	// painted again.
	artRows string
}

func (a *App) adjustLyricTiming(key string, synced bool) {
	if !synced && key != "\\" {
		return
	}
	switch key {
	case "[":
		a.config.LyricOffset = max(-30000, a.config.LyricOffset-100)
	case "]":
		a.config.LyricOffset = min(30000, a.config.LyricOffset+100)
	case "{":
		a.config.LyricLines = max(-3, a.config.LyricLines-1)
	case "}":
		a.config.LyricLines = min(3, a.config.LyricLines+1)
	default:
		a.config.LyricOffset = 0
		a.config.LyricLines = 0
	}
	if err := config.Save(a.config); err != nil {
		a.status = "Could not save lyric timing"
	}
}

func (a *App) prepareLyrics(t model.Track) tea.Cmd {
	if a.cache.lyricSource != a.lyricSource(t.ID) {
		clear(a.cache.recent[:])
		a.cache.lyricSource = a.lyricSource(t.ID)
	}
	for _, recent := range a.cache.recent {
		if recent.Synced && recent.TrackID == t.ID {
			a.lyrics = recent
			return nil
		}
	}
	a.lyrics = components.Lyrics{TrackID: t.ID, Loading: true}
	return a.fetchLyricsCmd(t)
}

func (a App) View() tea.View {
	v := tea.NewView(a.frame())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.KeyboardEnhancements.ReportEventTypes = true
	return v
}

func (a App) frame() string {
	if a.width == 0 || a.height == 0 {
		return ""
	}

	if a.width < 42 || a.height < 14 {
		return lipgloss.NewStyle().MaxWidth(a.width).MaxHeight(a.height).Render("musicTUI · Resize to 42 × 14")
	}
	if a.onboard.Active {
		if a.onboard.Step == 0 {
			key := fmt.Sprintf("%s/%d/%d", a.theme.Name, a.width, a.height)
			return a.cache.welcome.get(key, func() string {
				return a.onboard.View(a.theme, a.width, a.height)
			})
		}
		return a.onboard.View(a.theme, a.width, a.height)
	}
	if a.importsetup.Active {
		return a.importsetup.View(a.theme, a.width, a.height)
	}

	if a.immersive {
		return a.spectrumView()
	}
	return a.browserView()
}

// repaintSixelIfClobbered re-queues the cover whenever Bubble Tea is about to
// rewrite a line the image sits on.
//
// A cursor-positioned image lives outside Bubble Tea's cell buffer. A
// diff can erase the pixels on a changed row even if the image's blank
// placeholder cells compare equal. Conservatively protect the whole row
// so that a partial rewrite cannot slice the cover in half (MUS-29).
//
// Queuing here rather than from Update is deliberate: View runs immediately
// before the renderer writes this frame, so TermWriter paints the image onto
// cells the terminal has just blanked.
func (a App) repaintSixelIfClobbered(frame string) {
	if a.out == nil {
		return
	}
	if a.modal.Active || a.themePicker.Active {
		// A modal covers the artwork; painting over it would be wrong. Forget
		// the rows so that dismissing it (which restores their previous
		// content byte for byte) still counts as a change and repaints.
		a.cache.artRows = ""
		return
	}
	seq, row, rows := a.artwork.SixelDraw()
	if seq == "" || rows <= 0 {
		return
	}
	lines := strings.Split(frame, "\n")
	lo, hi := row-1, row-1+rows
	if lo < 0 || hi > len(lines) {
		return // layout disagrees with the placement; don't paint blind
	}
	covered := strings.Join(lines[lo:hi], "\n")
	if covered == a.cache.artRows {
		return // those rows are unchanged, so the pixels are still intact
	}
	a.cache.artRows = covered
	// Atomic: this frame blanks the very cells the payload paints, so the two
	// must render as one or the cover blinks on every lyric (MUS-30).
	a.out.QueueAtomic(seq)
}

func (a *App) applyEQ() {
	if a.engine != nil {
		if err := a.engine.SetEQ(a.config.ActiveEQ()); err != nil {
			a.status = "Could not reach audio engine"
		}
	}
	if err := config.Save(a.config); err != nil {
		a.status = "Could not save equalizer"
	}
}
